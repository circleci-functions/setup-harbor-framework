// Command setup-harbor-framework installs a pinned Harbor, the agent
// evaluation framework, and puts it on PATH for later steps in the job.
//
// It installs a pinned uv, checked against a SHA-256 compiled into this
// binary, and has uv make a Python environment from a hashed lock that ships
// with this binary too, so every package Harbor runs on is checked, not only
// Harbor.
//
// Supported platforms: linux and darwin, on amd64 and arm64.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/circleci-functions/toolkit/functionyaml"
	"github.com/circleci-functions/toolkit/pathlink"
	"github.com/circleci-functions/toolkit/sdk"

	"github.com/circleci-functions/setup-harbor-framework/harbor"
	"github.com/circleci-functions/setup-harbor-framework/lock"
	"github.com/circleci-functions/setup-harbor-framework/uv"
)

type cli struct {
	Version          string `help:"Exact Harbor version to install, such as \"0.26.0\". Empty installs ${harbor_version}, the newest this release has a lock for. Others need requirements-file." example:"0.26.0"`
	Extras           string `help:"Comma-separated Harbor extras to install with it, such as the e2b, modal or daytona sandbox backends. Must be a combination this release has a lock for (${harbor_locks}), unless requirements-file is set." example:"e2b"`
	RequirementsFile string `name:"requirements-file" help:"Path to a hashed requirements file (from uv pip compile --universal --generate-hashes) to install instead of the lock this release ships, for a version or extras it doesn't know. It must pin harbor==<version>, and version, when set, must match it. Compile any extras into it rather than setting extras."`
	Python           string `help:"Python version for Harbor's environment. uv downloads it, so the image's own Python doesn't matter. Harbor needs 3.12 or newer." default:"3.12" example:"3.13"`
	Cache            bool   `help:"Restore Harbor's environment from the job cache, or save it there right after installing it. Set to false to turn caching off." default:"true"`

	BinDir     string `name:"bin-dir" help:"Link harbor into this directory instead of discovering one on PATH." hidden:""`
	InstallDir string `name:"install-dir" help:"Directory for uv, Python and Harbor's environments." hidden:""`
	CacheNonce string `name:"cache-nonce" help:"Partition the cache, so a test run cannot restore an earlier run's environment." hidden:""`
	UV         string `name:"uv" help:"Use this uv binary instead of downloading the pinned one." hidden:""`
	UVURL      string `name:"uv-url" help:"Download uv's release archives from this base URL instead of GitHub." hidden:""`
}

func (c *cli) Run(ctx context.Context, client *sdk.Client) error {
	if runtime.GOOS == "windows" {
		return errors.New("setup-harbor-framework does not support Windows: run Harbor on a Linux or macOS executor")
	}
	if err := harbor.CheckPython(c.Python); err != nil {
		return err
	}
	lk, err := c.lock()
	if err != nil {
		return err
	}

	layout := harbor.Layout{Root: c.installDir()}
	env := layout.EnvDir(lk, c.Python)
	key := cacheKey(lk, c.Python, layout.Root, c.CacheNonce)
	if c.Cache {
		_, err := client.RestoreCache(ctx, []string{key})
		sdk.LogCacheErr("restore", err)
	}

	if harbor.Ready(ctx, env, lk.Version) {
		fmt.Fprintf(os.Stderr, "setup-harbor-framework: Harbor %s is already installed\n", lk.Version)
	} else {
		if err := c.install(ctx, layout, lk); err != nil {
			return err
		}
		if c.Cache {
			// Saved now rather than at the end of the job, so the entry is
			// exactly the locked environment, not whatever later steps
			// installed into it. Only after a fresh install: a restored one is
			// already in the cache under this key.
			err := client.SaveCache(ctx, key, existing(layout.PythonDir(), env))
			sdk.LogCacheErr("save", err)
		}
	}

	linked, err := link(env, lk.Version, c.BinDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "setup-harbor-framework: harbor %s resolves from %s\n", lk.Version, linked)
	return nil
}

// lock picks what to install: the user's file when requirements-file is set,
// and the shipped lock for version and extras otherwise.
func (c *cli) lock() (lock.Lock, error) {
	extras, err := lock.ParseExtras(c.Extras)
	if err != nil {
		return lock.Lock{}, fmt.Errorf("extras: %w", err)
	}
	if c.RequirementsFile == "" {
		return lock.Find(c.Version, extras)
	}
	data, err := os.ReadFile(c.RequirementsFile)
	if err != nil {
		return lock.Lock{}, fmt.Errorf("read requirements-file: %w", err)
	}
	return lock.FromFile(data, c.Version, extras)
}

func (c *cli) install(ctx context.Context, layout harbor.Layout, lk lock.Lock) error {
	uvBin := c.UV
	if uvBin == "" {
		var err error
		uvBin, err = uv.Install(ctx, uv.Options{
			BaseURL:  orDefault(c.UVURL, uv.DefaultBaseURL),
			Platform: uv.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH},
			Dir:      layout.UVDir(),
		})
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "setup-harbor-framework: installing Harbor %s on Python %s\n", lock.Name(lk.Version, lk.Extras), c.Python)
	env, err := harbor.Install(ctx, harbor.Options{UV: uvBin, Layout: layout, Lock: lk, Python: c.Python, Stderr: os.Stderr})
	if err != nil {
		return err
	}
	if !harbor.Ready(ctx, env, lk.Version) {
		got, err := harbor.Version(ctx, filepath.Join(harbor.BinDir(env), "harbor"))
		return fmt.Errorf("installed Harbor does not report %s: %q %v", lk.Version, got, err)
	}
	return nil
}

// link makes harbor resolvable by name in later steps, and checks PATH then
// finds this environment's copy rather than one already there.
func link(env, version, binDir string) (string, error) {
	res, err := pathlink.Ensure(pathlink.Options{
		Names:     []string{"harbor"},
		FromDir:   harbor.BinDir(env),
		Dir:       binDir,
		Preferred: pathlink.UserBinDirs(),
		Verify: func(bin string) error {
			// Stdout only: Python's warnings go to stderr.
			out, err := pathlink.Command(bin, "--version").Output()
			if err != nil {
				return fmt.Errorf("run harbor --version: %w", err)
			}
			if got := strings.TrimSpace(string(out)); got != version {
				return fmt.Errorf("linked harbor is not %s: %s", version, got)
			}
			return nil
		},
	})
	if err != nil {
		return "", fmt.Errorf("put harbor on PATH: %w", err)
	}
	return res.Dir, nil
}

// cacheKey names the cache entry for an environment. The root's path is in it
// because the environment refers to itself and its Python by absolute path, so
// it only works restored to where it was made.
func cacheKey(lk lock.Lock, python, root, nonce string) string {
	where := sha256.Sum256([]byte(root))
	parts := []string{"setup-harbor-framework-v1", sdk.OSArch(), lk.Hash()[:16], "py" + python, hex.EncodeToString(where[:])[:12]}
	if nonce != "" {
		parts = append(parts, nonce)
	}
	return strings.Join(parts, "-")
}

// installDir is where everything is kept: under the user cache directory
// unless --install-dir says otherwise.
func (c *cli) installDir() string {
	if c.InstallDir != "" {
		return c.InstallDir
	}
	if d := os.Getenv("XDG_CACHE_HOME"); d != "" {
		return filepath.Join(d, "setup-harbor-framework")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".cache", "setup-harbor-framework")
	}
	return filepath.Join(os.TempDir(), "setup-harbor-framework")
}

// existing returns the paths that exist, since a save of one that doesn't
// fails the whole save.
func existing(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func main() {
	sdk.Run(run)
}

func run(ctx context.Context, client *sdk.Client) error {
	var flags cli
	kCtx := kong.Parse(&flags,
		kong.Name("setup-harbor-framework"),
		kong.Description("Install a pinned Harbor, the agent evaluation framework, and put it on PATH for later steps. Every package is checked against a hash compiled into this function."),
		kong.UsageOnError(),
		kong.Vars{
			"harbor_version": lock.DefaultVersion,
			"harbor_locks":   strings.Join(lock.Available(), ", "),
		},
		functionyaml.Embed(),
	)
	kCtx.BindTo(ctx, (*context.Context)(nil))
	kCtx.Bind(client)
	return kCtx.Run()
}

// Package harbor makes Harbor's Python environment with uv, from a hashed
// lock, and reports what it installed.
package harbor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/circleci-functions/setup-harbor-framework/lock"
)

// MinPython is the oldest Python Harbor supports.
const MinPython = 12

var pythonVersion = regexp.MustCompile(`^3\.(\d+)(\.\d+)?$`)

// CheckPython rejects a Python version Harbor can't run on, before anything
// is downloaded.
func CheckPython(v string) error {
	m := pythonVersion.FindStringSubmatch(v)
	if m == nil {
		return fmt.Errorf("python must be a version such as \"3.12\", not %q", v)
	}
	var minor int
	_, _ = fmt.Sscan(m[1], &minor)
	if minor < MinPython {
		return fmt.Errorf("python %s is too old: Harbor needs 3.%d or newer", v, MinPython)
	}
	return nil
}

// Layout is where an install keeps its files, all under Root so one cache
// entry can hold them: the Python uv downloads, and one environment per lock
// and Python version.
type Layout struct{ Root string }

// PythonDir holds the Pythons uv installs. The environments link to them, so
// it is cached with them.
func (l Layout) PythonDir() string { return filepath.Join(l.Root, "python") }

// UVCacheDir is uv's download cache. It is not saved: an environment restored
// from the job cache needs no downloads.
func (l Layout) UVCacheDir() string { return filepath.Join(l.Root, "uv-cache") }

// UVDir holds the uv binary.
func (l Layout) UVDir() string { return filepath.Join(l.Root, "uv") }

// EnvDir is the environment for lk and python. A user's own file is named by
// its hash, so two different files never share one.
func (l Layout) EnvDir(lk lock.Lock, python string) string {
	name := lk.Name()
	if lk.Custom {
		name = "custom-" + lk.Hash()[:12]
	}
	return filepath.Join(l.Root, "envs", name+"-py"+python)
}

// BinDir is where an environment's executables are.
func BinDir(env string) string { return filepath.Join(env, "bin") }

// Options configures an Install.
type Options struct {
	UV     string
	Layout Layout
	Lock   lock.Lock
	Python string
	// Stderr receives uv's output.
	Stderr io.Writer
}

// Install makes the environment for opts.Lock afresh and returns its path.
func Install(ctx context.Context, opts Options) (string, error) {
	env := opts.Layout.EnvDir(opts.Lock, opts.Python)
	if err := os.RemoveAll(env); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(env), 0o750); err != nil {
		return "", err
	}
	reqs := env + ".requirements.txt"
	if err := os.WriteFile(reqs, opts.Lock.Data, 0o600); err != nil {
		return "", err
	}
	defer os.Remove(reqs)

	steps := [][]string{
		// only-managed: the image's own Python never decides which Python
		// Harbor runs on, so every executor gets the same one.
		{"venv", "--python", opts.Python, "--python-preference", "only-managed", "--no-project", "--quiet", env},
		// The lock lists every package, so --no-deps installs exactly it, and
		// --require-hashes refuses anything whose hash it doesn't carry.
		// Bytecode is compiled now, so the first harbor run neither pays for
		// it nor prints the warnings some packages raise while compiling.
		{"pip", "install", "--python", filepath.Join(BinDir(env), "python"), "--require-hashes", "--no-deps", "--compile-bytecode", "--quiet", "-r", reqs},
	}
	for _, args := range steps {
		cmd := exec.CommandContext(ctx, opts.UV, args...) //nolint:gosec // uv and paths setup-harbor-framework chose
		cmd.Env = uvEnv(opts.Layout)
		cmd.Stdout = opts.Stderr
		cmd.Stderr = opts.Stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("uv %s: %w", args[0]+" "+args[1], err)
		}
	}
	return env, nil
}

// uvEnv is the environment uv runs in: everything it writes stays under the
// layout's root, and no uv.toml or pyproject.toml in the checkout changes
// what it installs.
func uvEnv(l Layout) []string {
	env := os.Environ()
	return append(env,
		"UV_PYTHON_INSTALL_DIR="+l.PythonDir(),
		"UV_CACHE_DIR="+l.UVCacheDir(),
		"UV_NO_CONFIG=1",
		"UV_PYTHON_DOWNLOADS=automatic",
	)
}

// Version runs harbor --version and returns what it prints to stdout. Stderr
// is left out: Python writes warnings there, such as a package's
// SyntaxWarning the first time it is compiled.
func Version(ctx context.Context, bin string) (string, error) {
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, "--version") //nolint:gosec // a path setup-harbor-framework chose
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("run %s --version: %w: %s", bin, err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// Ready reports whether env holds a working Harbor of version, so an install
// can be skipped, as it is after a cache restore.
func Ready(ctx context.Context, env, version string) bool {
	got, err := Version(ctx, filepath.Join(BinDir(env), "harbor"))
	return err == nil && got == version
}

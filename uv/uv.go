// Package uv installs a pinned, checksum-verified uv release, which
// setup-harbor-framework uses to make Harbor's Python environment.
package uv

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/circleci-functions/toolkit/archive"
)

// Version is the uv release installed. checksums.txt holds its archives.
const Version = "0.13.14"

// DefaultBaseURL serves uv's GitHub release assets.
const DefaultBaseURL = "https://github.com/astral-sh/uv/releases/download"

// maxArchiveSize bounds a download, well above any uv archive so far.
const maxArchiveSize = 128 << 20

// builtin holds the SHA-256 of each archive for Version, in sha256sum form.
// See internal/cmd/update-uv.
//
//go:embed checksums.txt
var builtin string

// Platform is an os/arch pair, as runtime.GOOS and runtime.GOARCH name them.
type Platform struct{ OS, Arch string }

func (p Platform) String() string { return p.OS + "/" + p.Arch }

// targets maps each supported platform to uv's target triple. Linux uses the
// static musl build, so it runs on any distribution, glibc or not.
var targets = map[Platform]string{
	{"linux", "amd64"}:  "x86_64-unknown-linux-musl",
	{"linux", "arm64"}:  "aarch64-unknown-linux-musl",
	{"darwin", "amd64"}: "x86_64-apple-darwin",
	{"darwin", "arm64"}: "aarch64-apple-darwin",
}

// Platforms returns every supported platform, sorted.
func Platforms() []Platform {
	out := make([]Platform, 0, len(targets))
	for p := range targets {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Platform) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// CheckPlatform returns an error naming the supported platforms when p is not
// one of them.
func CheckPlatform(p Platform) error {
	if _, ok := targets[p]; ok {
		return nil
	}
	names := make([]string, 0, len(targets))
	for _, q := range Platforms() {
		names = append(names, q.String())
	}
	return fmt.Errorf("setup-harbor-framework does not support %s; supported: %s", p, strings.Join(names, ", "))
}

// ArchiveName is uv's release archive for p, such as
// uv-x86_64-unknown-linux-musl.tar.gz.
func ArchiveName(p Platform) string {
	return "uv-" + targets[p] + ".tar.gz"
}

// Sums is a parsed checksums file: archive name to lowercase hex SHA-256.
type Sums map[string]string

// ParseSums parses "<hex sha256>  <file name>" lines, as sha256sum writes
// them. Blank lines and lines starting with # are skipped.
func ParseSums(data string) (Sums, error) {
	sums := Sums{}
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 || len(f[0]) != 64 {
			return nil, fmt.Errorf("line %d: want \"<sha256>  <file>\", got %q", i+1, line)
		}
		sums[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
	}
	return sums, nil
}

// Builtin returns the checksums compiled into setup-harbor-framework.
func Builtin() Sums {
	sums, err := ParseSums(builtin)
	if err != nil {
		panic("checksums.txt: " + err.Error())
	}
	return sums
}

// Options configures an Install.
type Options struct {
	// BaseURL is where release archives are downloaded from; DefaultBaseURL
	// in production.
	BaseURL  string
	Platform Platform
	// Dir is where uv is placed, under a directory named for Version. It must
	// persist for the rest of the step.
	Dir string
}

// Install returns the path of a uv binary for Version, downloading and
// checking it first unless Dir already holds one that reports Version.
func Install(ctx context.Context, opts Options) (string, error) {
	if err := CheckPlatform(opts.Platform); err != nil {
		return "", err
	}
	dir := filepath.Join(opts.Dir, Version)
	bin := filepath.Join(dir, "uv")
	if reports(ctx, bin) {
		return bin, nil
	}

	name := ArchiveName(opts.Platform)
	want, ok := Builtin()[name]
	if !ok {
		return "", fmt.Errorf("no checksum for %s in setup-harbor-framework", name)
	}
	data, err := get(ctx, opts.BaseURL+"/"+Version+"/"+name)
	if err != nil {
		return "", err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("checksum mismatch for %s: expected %s, got %x; the download is not the release setup-harbor-framework trusts", name, want, got)
	}

	r, err := fromTarGz(data, strings.TrimSuffix(name, ".tar.gz")+"/uv")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	if err := archive.WriteFile(bin, io.LimitReader(r, maxArchiveSize), 0o755); err != nil {
		return "", fmt.Errorf("write %s: %w", bin, err)
	}
	if !reports(ctx, bin) {
		return "", fmt.Errorf("%s does not report uv %s", bin, Version)
	}
	return bin, nil
}

// reports says whether bin runs and reports uv Version.
func reports(ctx context.Context, bin string) bool {
	out, err := exec.CommandContext(ctx, bin, "--version").Output() //nolint:gosec // a path setup-harbor-framework chose
	return err == nil && strings.HasPrefix(string(out), "uv "+Version+" ")
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if len(data) > maxArchiveSize {
		return nil, fmt.Errorf("download %s: larger than %d bytes", url, maxArchiveSize)
	}
	return data, nil
}

var errNoBinary = errors.New("no uv binary in the archive")

// fromTarGz returns a reader for the one entry named name, so the archive's
// other paths never reach the filesystem.
func fromTarGz(data []byte, name string) (io.Reader, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open archive: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errNoBinary
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if h.Typeflag == tar.TypeReg && strings.TrimPrefix(h.Name, "./") == name {
			return tr, nil
		}
	}
}

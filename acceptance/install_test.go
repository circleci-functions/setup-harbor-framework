//go:build acceptance

package acceptance_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

// TestAcceptance_InstallAndRestore installs a real Harbor with the real uv,
// runs it, then restores it from the cache, as a fresh executor would, instead
// of installing it again.
func TestAcceptance_InstallAndRestore(t *testing.T) {
	s, run := sandbox(t)
	version := acceptanceVersion()
	args := []string{"--version", version, "--install-dir", s.InstallDir, "--bin-dir", s.BinDir, "--cache-nonce", s.CacheKeyNonce}

	out, err := run(t, args...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Contains(out, "installing Harbor "+version))
	assertHarborRuns(t, filepath.Join(s.BinDir, "harbor"), version)

	t.Run("RestoredOnAFreshExecutor", func(t *testing.T) {
		if !s.LiveCache() {
			// uv links Python's minor version to its patch release, and the
			// in-memory stand-in copies a symlink as a file, so it can't hold
			// this environment. CircleCI's cache keeps symlinks.
			t.Skip("needs CircleCI's cache, which keeps symlinks; run with TOOLKIT_CACHE_MODE=live in a job")
		}
		assert.NilError(t, os.RemoveAll(s.InstallDir))
		assert.NilError(t, os.Remove(filepath.Join(s.BinDir, "harbor")))

		out, err := run(t, args...)
		assert.NilError(t, err, out)
		assert.Check(t, is.Contains(out, "Harbor "+version+" is already installed"))
		assertHarborRuns(t, filepath.Join(s.BinDir, "harbor"), version)
	})
}

// TestAcceptance_Extras installs an older Harbor with a sandbox backend's
// extra, and checks the backend's package imports in Harbor's environment.
func TestAcceptance_Extras(t *testing.T) {
	s, run := sandbox(t)
	const version = "0.26.0"
	out, err := run(t, "--version", version, "--extras", "e2b", "--install-dir", s.InstallDir, "--bin-dir", s.BinDir, "--cache=false")
	assert.NilError(t, err, out)

	python := filepath.Join(s.InstallDir, "envs", version+"+e2b-py3.12", "bin", "python")
	got, err := exec.Command(python, "-c", "import e2b; print('ok')").CombinedOutput() //nolint:gosec // a path this test chose
	assert.NilError(t, err, string(got))
	assert.Check(t, is.Equal(strings.TrimSpace(string(got)), "ok"))
}

// TestAcceptance_RefusesATamperedLock checks a requirements file whose hash
// doesn't match what PyPI serves fails the install.
func TestAcceptance_RefusesATamperedLock(t *testing.T) {
	s, run := sandbox(t)
	reqs := filepath.Join(t.TempDir(), "harbor.txt")
	assert.NilError(t, os.WriteFile(reqs, []byte("harbor==0.26.0 \\\n    --hash=sha256:"+strings.Repeat("0", 64)+"\n"), 0o600))

	out, err := run(t, "--requirements-file", reqs, "--install-dir", s.InstallDir, "--bin-dir", s.BinDir, "--cache=false")
	assert.Assert(t, err != nil, "a wrong hash installed: %s", out)
	assert.Check(t, is.Contains(out, "uv pip install"))
}

// assertHarborRuns checks bin runs and reports version.
func assertHarborRuns(t *testing.T, bin, version string) {
	t.Helper()
	got, err := exec.Command(bin, "--version").CombinedOutput() //nolint:gosec // a path this test chose
	assert.NilError(t, err, string(got))
	assert.Check(t, is.Equal(strings.TrimSpace(string(got)), version))
}

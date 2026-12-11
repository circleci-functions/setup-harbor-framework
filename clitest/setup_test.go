package clitest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

// args are the flags every test passes: the fake uv, and directories inside
// the sandbox.
func args(t *testing.T, binDir, installDir, nonce string, extra ...string) []string {
	t.Helper()
	return append([]string{"--uv", fakeUV(t), "--bin-dir", binDir, "--install-dir", installDir, "--cache-nonce", nonce}, extra...)
}

// uvCalls returns what the fake uv was asked to do.
func uvCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log) //nolint:gosec // a path this test chose
	if os.IsNotExist(err) {
		return nil
	}
	assert.NilError(t, err)
	return strings.Fields(strings.ReplaceAll(string(data), "\n", " "))
}

// TestCLI_InstallsAndLinks checks the default install: the newest shipped
// Harbor, linked into the bin directory, where it reports its version.
func TestCLI_InstallsAndLinks(t *testing.T) {
	s, run := sandbox(t)
	log := filepath.Join(t.TempDir(), "uv.log")

	out, err := run(t, map[string]string{"FAKE_UV_LOG": log}, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce)...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Contains(out, "installing Harbor 0.28.0 on Python 3.12"))

	target, err := os.Readlink(filepath.Join(s.BinDir, "harbor"))
	assert.NilError(t, err, "harbor was not linked into the bin dir")
	assert.Check(t, is.Equal(target, filepath.Join(s.InstallDir, "envs", "0.28.0-py3.12", "bin", "harbor")))
	assert.DeepEqual(t, uvCalls(t, log), []string{"venv", "pip", "0.28.0"})
}

// TestCLI_VersionAndExtras picks the lock for a pinned version with extras.
func TestCLI_VersionAndExtras(t *testing.T) {
	s, run := sandbox(t)
	out, err := run(t, nil, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, "--version", "0.26.0", "--extras", "E2B")...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Contains(out, "installing Harbor 0.26.0+e2b"))
	_, err = os.Stat(filepath.Join(s.InstallDir, "envs", "0.26.0+e2b-py3.12", "bin", "harbor"))
	assert.NilError(t, err)
}

// TestCLI_CacheRoundTrip checks a fresh install saves the environment right
// away, and a later job restores it and installs nothing.
func TestCLI_CacheRoundTrip(t *testing.T) {
	s, run := sandbox(t)
	log := filepath.Join(t.TempDir(), "uv.log")
	env := map[string]string{"FAKE_UV_LOG": log}
	a := args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, "--version", "0.26.0")

	out, err := run(t, env, a...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Len(s.Cache.SavedKeys(), 1), "want the environment saved during the step")
	assert.Check(t, is.Len(s.Cache.PendingCacheSaves(), 0), "nothing should wait for the end of the job")

	// A new job: nothing on disk, and the links gone.
	assert.NilError(t, os.RemoveAll(s.InstallDir))
	assert.NilError(t, os.Remove(filepath.Join(s.BinDir, "harbor")))
	assert.NilError(t, os.Remove(log))

	out, err = run(t, env, a...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Contains(out, "Harbor 0.26.0 is already installed"))
	assert.Check(t, is.Len(uvCalls(t, log), 0), "a restored environment should need no install")
	assert.Check(t, is.Len(s.Cache.SavedKeys(), 1), "a restored environment should not be saved again")
	_, err = os.Lstat(filepath.Join(s.BinDir, "harbor"))
	assert.NilError(t, err, "harbor was not linked after the restore")
}

// TestCLI_CacheDisabled_RegistersNothing checks cache: false touches no cache.
func TestCLI_CacheDisabled_RegistersNothing(t *testing.T) {
	s, run := sandbox(t)
	out, err := run(t, nil, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, "--cache=false")...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Len(s.Cache.SavedKeys(), 0))
	assert.Check(t, is.Len(s.Cache.PendingCacheSaves(), 0))
}

// TestCLI_RequirementsFile installs a version no lock ships, from the user's
// file.
func TestCLI_RequirementsFile(t *testing.T) {
	s, run := sandbox(t)
	reqs := filepath.Join(t.TempDir(), "harbor.txt")
	assert.NilError(t, os.WriteFile(reqs, []byte("harbor==0.29.0 \\\n    --hash=sha256:"+strings.Repeat("a", 64)+"\n"), 0o600))

	out, err := run(t, nil, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, "--version", "0.29.0", "--requirements-file", reqs)...)
	assert.NilError(t, err, out)
	assert.Check(t, is.Contains(out, "harbor 0.29.0 resolves from"))
}

// TestCLI_RefusesBeforeInstalling checks bad input fails with a message and
// without running uv.
func TestCLI_RefusesBeforeInstalling(t *testing.T) {
	for name, tc := range map[string]struct {
		flags []string
		want  string
	}{
		"unknown version": {[]string{"--version", "0.25.0"}, "no lock for Harbor 0.25.0"},
		"range":           {[]string{"--version", ">=0.26"}, "exact Harbor version"},
		"old python":      {[]string{"--python", "3.11"}, "Harbor needs 3.12 or newer"},
		"unknown extras":  {[]string{"--extras", "modal"}, "with extras modal"},
		"missing file":    {[]string{"--requirements-file", "/nonexistent/harbor.txt"}, "read requirements-file"},
	} {
		t.Run(name, func(t *testing.T) {
			s, run := sandbox(t)
			log := filepath.Join(t.TempDir(), "uv.log")
			out, err := run(t, map[string]string{"FAKE_UV_LOG": log}, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, tc.flags...)...)
			assert.Assert(t, err != nil, "want a failure, got: %s", out)
			assert.Check(t, is.Contains(out, tc.want))
			assert.Check(t, is.Len(uvCalls(t, log), 0))
		})
	}
}

func TestCLI_UnknownFlag(t *testing.T) {
	s, run := sandbox(t)
	out, err := run(t, nil, args(t, s.BinDir, s.InstallDir, s.CacheKeyNonce, "--harbor-version", "0.26.0")...)
	assert.Assert(t, err != nil)
	assert.Check(t, is.Contains(out, "unknown flag --harbor-version"))
}

//go:build acceptance

package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/circleci-functions/toolkit/sdk/sdktest"
	"github.com/circleci-functions/toolkit/testing/runner"
)

// TestAcceptance_LinksOntoTheRealPath is the one test that lets the function
// choose where harbor goes, rather than telling it with --bin-dir. That choice
// depends on the executor, and a sandboxed suite never reaches it.
//
// It changes the machine it runs on, so it runs only where that is disposable:
// a CircleCI job, or a container the caller vouches for with
// $SETUP_HARBOR_FRAMEWORK_DISPOSABLE.
func TestAcceptance_LinksOntoTheRealPath(t *testing.T) {
	if os.Getenv("SETUP_HARBOR_FRAMEWORK_DISPOSABLE") == "" {
		sdktest.SkipUnlessInJob(t)
	}
	s := sdktest.NewSandbox(t, sdktest.WithLiveCache())
	version := acceptanceVersion()

	// The job's own environment, which is what a step gets: $HOME decides
	// which directory is picked. $BASH_ENV is redirected because CI writes to
	// the job's own.
	r := runner.New(t, binaryPath,
		runner.WithUnsafeOSEnvVars(),
		runner.WithUnsafeAdditionalEnvVars(map[string]string{"BASH_ENV": filepath.Join(t.TempDir(), "bash_env")}))
	_, err := r.Run("--version", version, "--install-dir", s.InstallDir, "--cache-nonce", s.CacheKeyNonce)
	out := r.StdoutString() + r.StderrString()
	assert.NilError(t, err, "got: %s", out)

	linked := reportedLinkDir(t, out)
	t.Logf("setup-harbor-framework linked harbor into %s", linked)
	// The install dir goes away with the sandbox, so the link must too, or a
	// dangling harbor follows this test into the rest of the job.
	t.Cleanup(func() { _ = os.Remove(filepath.Join(linked, "harbor")) })

	got, err := sdktest.LaterStep(t, "harbor", "--version")
	assert.NilError(t, err, "a later step could not resolve harbor: %s", got)
	assert.Assert(t, strings.TrimSpace(got) == version, "a later step resolved harbor %q, want %s", strings.TrimSpace(got), version)
}

// reportedLinkDir reads back the directory the function says it chose.
func reportedLinkDir(t *testing.T, out string) string {
	t.Helper()
	const marker = "resolves from "
	for line := range strings.SplitSeq(out, "\n") {
		if _, dir, found := strings.Cut(line, marker); found {
			return strings.TrimSpace(dir)
		}
	}
	t.Fatalf("setup-harbor-framework did not report where it linked harbor:\n%s", out)
	return ""
}

//go:build acceptance

// Package acceptance_test exercises setup-harbor-framework against real
// infrastructure: the real uv release, real PyPI downloads, and a real CircleCI
// task-agent when running inside a job. Tagged out of `task test` because it
// needs network. The CLI contract itself is covered hermetically by clitest/.
package acceptance_test

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/circleci-functions/toolkit/sdk/sdktest"
	"github.com/circleci-functions/toolkit/testing/compiler"
	"github.com/circleci-functions/toolkit/testing/runner"

	"github.com/circleci-functions/setup-harbor-framework/lock"
)

// binaryPathEnvVar names a prebuilt setup-harbor-framework to test, for an
// executor with no Go toolchain to compile one with. The smoke jobs set it, and
// pair it with a cross-compiled copy of this suite. A relative path is resolved
// here, since the suite runs the binary from a working directory of its own.
const binaryPathEnvVar = "SETUP_HARBOR_FRAMEWORK_BINARY"

var binaryPath string

func TestMain(m *testing.M) {
	status, err := runTests(m)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	os.Exit(status)
}

func runTests(m *testing.M) (int, error) {
	if bin := os.Getenv(binaryPathEnvVar); bin != "" {
		abs, err := filepath.Abs(bin)
		if err != nil {
			return 0, fmt.Errorf("%s=%q: %w", binaryPathEnvVar, bin, err)
		}
		if _, err := os.Stat(abs); err != nil {
			return 0, fmt.Errorf("%s=%q: %w", binaryPathEnvVar, bin, err)
		}
		binaryPath = abs
		return m.Run(), nil
	}

	p := compiler.NewParallel(1)
	defer p.Cleanup()
	p.Add(compiler.Work{
		Result: &binaryPath,
		Name:   "setup-harbor-framework",
		Target: "..",
		Source: ".",
	})
	if err := p.Run(context.Background()); err != nil {
		return 0, err
	}
	return m.Run(), nil
}

// acceptanceVersion is the Harbor version the suite installs: by default the
// one a step without a version gets.
func acceptanceVersion() string {
	return cmp.Or(os.Getenv("SETUP_HARBOR_FRAMEWORK_ACCEPTANCE_VERSION"), lock.DefaultVersion)
}

// sandbox returns a sandbox plus a run function bound to its env.
//
// The cache is CircleCI's own when the caller asks for it with
// TOOLKIT_CACHE_MODE=live, which the CI job does, and in-memory otherwise, so
// the same suite runs on a laptop.
func sandbox(t *testing.T) (*sdktest.Sandbox, func(*testing.T, ...string) (string, error)) {
	t.Helper()
	s := sdktest.NewSandbox(t, sdktest.WithLiveCache())
	return s, func(t *testing.T, args ...string) (string, error) {
		t.Helper()
		r := runner.New(t, binaryPath, runner.WithSandboxEnv(s.Env()))
		_, err := r.Run(args...)
		return r.StdoutString() + r.StderrString(), err
	}
}

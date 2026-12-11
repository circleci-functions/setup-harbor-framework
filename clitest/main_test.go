// Package clitest_test exercises the setup-harbor-framework CLI contract end
// to end against fakes: a fake uv (testdata/fake-uv) and a fake CircleCI
// plugin server (sdktest's sandbox). Hermetic and no network, so it runs under
// `task test` on every commit. Real uv, PyPI and a task-agent are covered by
// acceptance/.
package clitest_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/circleci-functions/toolkit/sdk/sdktest"
	"github.com/circleci-functions/toolkit/testing/compiler"
	"github.com/circleci-functions/toolkit/testing/runner"
)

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
	if runtime.GOOS == "windows" {
		// The fake uv is a shell script, and the function refuses Windows.
		return 0, nil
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

// fakeUV is the path of testdata/fake-uv.
func fakeUV(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", "fake-uv"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// runFunc runs the compiled binary with extraEnv applied on top of the
// sandbox's environment.
type runFunc func(t *testing.T, extraEnv map[string]string, args ...string) (string, error)

// sandbox returns a sandbox plus a run function bound to its env, so no test
// writes to the developer's home directory or reaches a cache it didn't set up.
func sandbox(t *testing.T) (*sdktest.Sandbox, runFunc) {
	t.Helper()
	s := sdktest.NewSandbox(t)
	return s, func(t *testing.T, extraEnv map[string]string, args ...string) (string, error) {
		t.Helper()
		env := s.Env()
		maps.Copy(env, extraEnv)
		r := runner.New(t, binaryPath, runner.WithSandboxEnv(env))
		_, err := r.Run(args...)
		return r.StdoutString() + r.StderrString(), err
	}
}

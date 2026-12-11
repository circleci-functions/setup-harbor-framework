package harbor

import (
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/circleci-functions/setup-harbor-framework/lock"
)

func TestCheckPython(t *testing.T) {
	for _, ok := range []string{"3.12", "3.13", "3.12.8", "3.20"} {
		assert.Check(t, CheckPython(ok), "%s", ok)
	}
	assert.ErrorContains(t, CheckPython("3.11"), "Harbor needs 3.12 or newer")
	assert.ErrorContains(t, CheckPython("3"), "not \"3\"")
	assert.ErrorContains(t, CheckPython("python3.12"), "not \"python3.12\"")
}

func TestEnvDir(t *testing.T) {
	l := Layout{Root: "/r"}
	shipped := lock.Lock{Version: "0.26.0", Extras: []string{"e2b"}, Data: []byte("a")}
	assert.Equal(t, l.EnvDir(shipped, "3.12"), filepath.Join("/r", "envs", "0.26.0+e2b-py3.12"))

	// Two different files pinning the same Harbor get different environments.
	a := lock.Lock{Version: "0.29.0", Data: []byte("a"), Custom: true}
	b := lock.Lock{Version: "0.29.0", Data: []byte("b"), Custom: true}
	assert.Assert(t, l.EnvDir(a, "3.12") != l.EnvDir(b, "3.12"))
}

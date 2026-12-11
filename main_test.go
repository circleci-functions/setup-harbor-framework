package main

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/circleci-functions/setup-harbor-framework/lock"
)

// TestCacheKey checks each thing that changes what gets restored changes the
// key: the lock's contents, the Python, where it lives, and a test's nonce.
func TestCacheKey(t *testing.T) {
	a := lock.Lock{Version: "0.26.0", Data: []byte("a")}
	b := lock.Lock{Version: "0.26.0", Data: []byte("b")}
	base := cacheKey(a, "3.12", "/home/circleci/.cache/setup-harbor-framework", "")

	for name, other := range map[string]string{
		"lock contents": cacheKey(b, "3.12", "/home/circleci/.cache/setup-harbor-framework", ""),
		"python":        cacheKey(a, "3.13", "/home/circleci/.cache/setup-harbor-framework", ""),
		"root":          cacheKey(a, "3.12", "/root/.cache/setup-harbor-framework", ""),
		"nonce":         cacheKey(a, "3.12", "/home/circleci/.cache/setup-harbor-framework", "n1"),
	} {
		assert.Check(t, base != other, "changing the %s kept the key %s", name, base)
	}
	assert.Equal(t, base, cacheKey(a, "3.12", "/home/circleci/.cache/setup-harbor-framework", ""))
}

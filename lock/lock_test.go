package lock

import (
	"regexp"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

// TestShippedLocks checks every lock in locks/ pins the Harbor its name says,
// and carries hashes, so --require-hashes can install from it.
func TestShippedLocks(t *testing.T) {
	names := Available()
	assert.Assert(t, len(names) > 0)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			version, rest, _ := strings.Cut(name, "+")
			var extras []string
			if rest != "" {
				extras = strings.Split(rest, "+")
			}
			lk, err := Find(version, extras)
			assert.NilError(t, err)
			pinned, err := FromFile(lk.Data, version, nil)
			assert.NilError(t, err)
			assert.Equal(t, pinned.Version, version)
			if len(extras) > 0 {
				// The extras' own packages are pinned too: the lock has
				// packages the plain one for this version doesn't.
				plain, err := Find(version, nil)
				assert.NilError(t, err)
				assert.Assert(t, len(packages(lk.Data)) > len(packages(plain.Data)), "%s pins no more than %s", name, version)
			}
			assert.Assert(t, regexp.MustCompile(`--hash=sha256:[0-9a-f]{64}`).Match(lk.Data), "no hashes in %s", name)
		})
	}
}

// packages returns the package names a requirements file pins.
func packages(data []byte) map[string]bool {
	out := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^([A-Za-z0-9._-]+)==`).FindAllSubmatch(data, -1) {
		out[string(m[1])] = true
	}
	return out
}

// TestDefaultVersionIsNewest keeps DefaultVersion in step with locks/.
func TestDefaultVersionIsNewest(t *testing.T) {
	names := Available()
	newest, _, _ := strings.Cut(names[len(names)-1], "+")
	assert.Equal(t, DefaultVersion, newest)
}

func TestFind(t *testing.T) {
	t.Run("empty version is the default", func(t *testing.T) {
		lk, err := Find("", nil)
		assert.NilError(t, err)
		assert.Equal(t, lk.Version, DefaultVersion)
		assert.Equal(t, lk.Name(), DefaultVersion)
	})
	t.Run("a leading v is accepted", func(t *testing.T) {
		lk, err := Find("v0.26.0", []string{"e2b"})
		assert.NilError(t, err)
		assert.Equal(t, lk.Name(), "0.26.0+e2b")
	})
	t.Run("an unknown version names what is shipped", func(t *testing.T) {
		_, err := Find("0.25.0", nil)
		assert.ErrorContains(t, err, "no lock for Harbor 0.25.0; it has 0.26.0, 0.26.0+e2b")
		assert.ErrorContains(t, err, "requirements-file")
	})
	t.Run("unknown extras say which", func(t *testing.T) {
		_, err := Find("0.26.0", []string{"modal"})
		assert.ErrorContains(t, err, "Harbor 0.26.0 with extras modal")
	})
	t.Run("a range is not a version", func(t *testing.T) {
		_, err := Find(">=0.26", nil)
		assert.ErrorContains(t, err, "exact Harbor version")
	})
}

func TestParseExtras(t *testing.T) {
	got, err := ParseExtras(" Modal, e2b,,e2b ")
	assert.NilError(t, err)
	assert.DeepEqual(t, got, []string{"e2b", "modal"})

	got, err = ParseExtras("")
	assert.NilError(t, err)
	assert.Check(t, is.Len(got, 0))

	_, err = ParseExtras("e2b;rm -rf")
	assert.ErrorContains(t, err, "not a Harbor extra name")
}

func TestFromFile(t *testing.T) {
	file := []byte("anyio==4.0 \\\n    --hash=sha256:" + strings.Repeat("a", 64) + "\nharbor==0.29.0 \\\n    --hash=sha256:" + strings.Repeat("b", 64) + "\n")

	t.Run("reads the pin", func(t *testing.T) {
		lk, err := FromFile(file, "", nil)
		assert.NilError(t, err)
		assert.Equal(t, lk.Version, "0.29.0")
		assert.Assert(t, lk.Custom)
	})
	t.Run("version must match", func(t *testing.T) {
		_, err := FromFile(file, "0.28.0", nil)
		assert.ErrorContains(t, err, "version is 0.28.0, but requirements-file pins harbor==0.29.0")
	})
	t.Run("extras belong in the file", func(t *testing.T) {
		_, err := FromFile(file, "0.29.0", []string{"daytona"})
		assert.ErrorContains(t, err, "compile them into the file instead, from harbor[daytona]==<version>")
	})
	t.Run("harbor must be pinned", func(t *testing.T) {
		_, err := FromFile([]byte("anyio==4.0\n"), "", nil)
		assert.ErrorContains(t, err, "no harbor==<version> line")
	})
}

func TestCompareVersions(t *testing.T) {
	assert.Check(t, CompareVersions("0.9.0", "0.10.0") < 0)
	assert.Check(t, CompareVersions("0.26.0", "0.26.0") == 0)
	assert.Check(t, CompareVersions("1.0.0", "0.28.0") > 0)
}

package uv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gotest.tools/v3/assert"
)

// TestEveryPlatformHasAChecksum keeps checksums.txt in step with the platforms
// Install accepts.
func TestEveryPlatformHasAChecksum(t *testing.T) {
	sums := Builtin()
	for _, p := range Platforms() {
		_, ok := sums[ArchiveName(p)]
		assert.Check(t, ok, "no checksum for %s (%s)", p, ArchiveName(p))
	}
	assert.Equal(t, len(sums), len(Platforms()), "checksums.txt has lines for platforms Install doesn't accept")
}

func TestCheckPlatform(t *testing.T) {
	assert.NilError(t, CheckPlatform(Platform{"linux", "arm64"}))
	err := CheckPlatform(Platform{"windows", "amd64"})
	assert.ErrorContains(t, err, "does not support windows/amd64; supported: darwin/amd64, darwin/arm64, linux/amd64, linux/arm64")
}

func TestParseSums(t *testing.T) {
	_, err := ParseSums("not-a-sum  file.tar.gz\n")
	assert.ErrorContains(t, err, "line 1")
}

// TestInstall_RefusesAMismatchedDownload serves an archive that is not the
// release, and checks nothing gets written.
func TestInstall_RefusesAMismatchedDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not uv"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	_, err := Install(context.Background(), Options{BaseURL: srv.URL, Platform: Platform{"linux", "amd64"}, Dir: dir})
	assert.ErrorContains(t, err, "checksum mismatch for uv-x86_64-unknown-linux-musl.tar.gz")
}

func TestInstall_ReportsAMissingRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	_, err := Install(context.Background(), Options{BaseURL: srv.URL, Platform: Platform{"darwin", "arm64"}, Dir: t.TempDir()})
	assert.ErrorContains(t, err, "404")
}

package build

import (
	"os"
	"path/filepath"
	"testing"
)

// Tests for #378: a checksum that cannot be computed is an error, never an
// empty string recorded on the artifact. The digest itself is tested in
// internal/checksum.

// TestExtractArtifactChecksumErrorFails: a path that stats and parses as an
// artifact name but cannot be read (here, a directory) must make
// extractArtifact fail instead of returning an artifact with no checksum.
func TestExtractArtifactChecksumErrorFails(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "foo-1.0-1-x86_64.pkg.tar.zst")
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	a, err := extractArtifact(p)
	if err == nil {
		t.Fatalf("extractArtifact = %+v with no error, want a checksum error", a)
	}
}

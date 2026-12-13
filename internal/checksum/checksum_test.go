package checksum

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestFileKnownContent pins the digest format: lowercase hex SHA-256.
func TestFileKnownContent(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "abc.bin")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := File(p)
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Fatalf("File = %q, want %q", got, want)
	}
}

// TestFileMissing: an error that wraps os.ErrNotExist, never an empty
// digest with no error (#378).
func TestFileMissing(t *testing.T) {
	t.Parallel()
	got, err := File(filepath.Join(t.TempDir(), "missing.pkg.tar.zst"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("File = %q, %v; want an error wrapping ErrNotExist", got, err)
	}
	if got != "" {
		t.Fatalf("File = %q on error, want empty", got)
	}
}

// TestFileDirectory: a path that opens but cannot be read is an error.
func TestFileDirectory(t *testing.T) {
	t.Parallel()
	if got, err := File(t.TempDir()); err == nil {
		t.Fatalf("File on a directory = %q with no error", got)
	}
}

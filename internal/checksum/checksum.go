// Package checksum computes the SHA-256 that identifies a package file:
// the one an artifact record holds (#378), the one repo-add writes into
// the repository database, and the one Publish checks a file against
// before publishing it (#561).
package checksum

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// File returns the lowercase hex SHA-256 of the file at path, reading it
// as a stream (package files can be large). A read failure is an error,
// never an empty digest; the error wraps the cause, so errors.Is finds
// os.ErrNotExist for a missing file.
func File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

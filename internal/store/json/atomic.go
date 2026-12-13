package jsonstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pramod/aur-curator/internal/durable"
)

// tempPattern is the os.CreateTemp pattern for a record being written to
// path: a hidden file in the record's directory, ".review.json.tmp-123456"
// (domain.md § Workspace › Writes).
func tempPattern(path string) string {
	return "." + filepath.Base(path) + ".tmp-*"
}

// writeFileAtomic replaces the file at path with data, so that a reader,
// or a crash at any point, sees either the old content or the new, never
// part of it (#546, domain.md § Workspace › Writes). It writes a temporary
// file in path's directory, syncs it, renames it over path and syncs the
// directory. The file is created 0600 (§ File Modes).
//
// If writing, syncing or renaming fails, the temporary file is removed and
// path is left as it was. If only the final directory sync fails, the
// error is returned although the new content is already at path.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, tempPattern(path))
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := writeAndClose(tmp, data); err != nil {
		return removeTemp(tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return removeTemp(tmpPath, err)
	}
	if err := durable.SyncDir(dir); err != nil {
		return fmt.Errorf("%s written, but syncing its directory failed: %w", path, err)
	}
	return nil
}

// writeAndClose writes data to f, syncs it to disk and closes it. f is
// closed on every path.
func writeAndClose(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Sync(); err != nil {
		return errors.Join(err, f.Close())
	}
	return f.Close()
}

// removeTemp removes the temporary file after err, and returns err joined
// with the removal's own error, if any: a failed cleanup is reported, never
// dropped.
func removeTemp(tmpPath string, err error) error {
	if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return errors.Join(err, rmErr)
	}
	return err
}

// removeTemps removes the temporary files a killed writeFileAtomic may
// have left for path. It is for deleting a record together with its
// directory.
func removeTemps(path string) error {
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), tempPattern(path)))
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

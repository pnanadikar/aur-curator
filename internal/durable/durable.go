// Package durable holds what makes a write survive a power loss, shared by
// every writer that needs it: the stores (#546), Publish (#552) and the
// build (#558). See domain.md § Workspace › Writes.
package durable

import (
	"errors"
	"os"
)

// SyncDir syncs directory dir (fsync), which makes the names created,
// renamed or removed inside it durable. A file's own data needs its own
// sync ((*os.File).Sync) before it is named.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		return errors.Join(err, d.Close())
	}
	return d.Close()
}

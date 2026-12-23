package publish

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckLock631: a lock is described without a repo-add of our own.
func TestCheckLock631(t *testing.T) {
	db := filepath.Join(t.TempDir(), db552)
	if err := CheckLock(db); err != nil {
		t.Fatalf("no lock: err = %v", err)
	}
	writeRepoFile(t, db+lockSuffix, []byte("not a number"))
	if err := CheckLock(db); err == nil || !strings.Contains(err.Error(), db+lockSuffix) || strings.Contains(err.Error(), "nil") {
		t.Errorf("err = %v, want one naming the lock", err)
	}
}

package publish

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/durable"
)

// Tests for #552: Publish syncs each new package file before renaming it
// into place, syncs the repository directory before repo-add, and syncs the
// repository's filesystem after it. The sync functions are replaced by
// recorders that look at the repository directory at the moment of the
// call, so the order is pinned without hooking os.Rename.
//
// repo-add is replaced by `touch`, which creates the db file: the db file
// existing means repo-add has run.

const pkgC552 = "mypkg-docs-1.0-1-any.pkg.tar.zst"

const db552 = "custom.db.tar.gz"

var errSync552 = errors.New("injected sync failure")

// exists reports whether path exists.
func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err == nil {
		return true
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return false
}

// TestPublish552_TempFileSynced: each changed package is synced once, as a
// temporary file that already holds the new content and mode, before the
// old file is backed up and before the new one has its real name. An
// unchanged package is not synced.
func TestPublish552_TempFileSynced(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("rebuilt-a")}, // replaces "published-a"
		artifactFile{pkgB, []byte("new-b")},     // not in the repository yet
		artifactFile{pkgC552, []byte("same-c")}, // unchanged
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))
	writeRepoFile(t, filepath.Join(repo, pkgC552), []byte("same-c"))

	want := []struct{ name, content string }{{pkgA, "rebuilt-a"}, {pkgB, "new-b"}}
	calls := 0
	p.syncFile = func(f *os.File) error {
		if calls >= len(want) {
			t.Fatalf("file sync %d on %s; want %d calls", calls+1, f.Name(), len(want))
		}
		w := want[calls]
		calls++
		if filepath.Dir(f.Name()) != repo || !strings.HasPrefix(filepath.Base(f.Name()), ".aur-curator-publish-") {
			t.Errorf("synced %s, want a temporary file in %s", f.Name(), repo)
		}
		assertContent(t, f.Name(), []byte(w.content))
		info, err := os.Stat(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != repoFileMode {
			t.Errorf("%s mode %v at sync, want %v", w.name, info.Mode().Perm(), repoFileMode)
		}
		if exists(t, filepath.Join(repo, w.name+backupSuffix)) {
			t.Errorf("%s backed up before its new content was synced", w.name)
		}
		if got, err := os.ReadFile(filepath.Join(repo, w.name)); err == nil && string(got) == w.content {
			t.Errorf("%s holds its new content before it was synced", w.name)
		}
		return f.Sync()
	}

	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if calls != len(want) {
		t.Fatalf("file syncs = %d, want %d", calls, len(want))
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt-a"))
	assertContent(t, filepath.Join(repo, pkgB), []byte("new-b"))
	assertRepoNames(t, repo, pkgA, pkgB, pkgC552, db552)
}

// TestPublish552_DirSyncedBeforeRepoAdd: the repository directory is synced
// once, after every package is in place under its real name and before
// repo-add has run.
func TestPublish552_DirSyncedBeforeRepoAdd(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("rebuilt-a")},
		artifactFile{pkgB, []byte("new-b")},
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))

	calls := 0
	p.syncDir = func(dir string) error {
		calls++
		if dir != repo {
			t.Errorf("synced directory %s, want %s", dir, repo)
		}
		assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt-a"))
		assertContent(t, filepath.Join(repo, pkgB), []byte("new-b"))
		// Backup still there (commit comes later); no temporary file; no db.
		assertRepoNames(t, repo, pkgA, pkgA+backupSuffix, pkgB)
		return durable.SyncDir(dir)
	}

	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if calls != 1 {
		t.Fatalf("directory syncs = %d, want 1", calls)
	}
}

// TestPublish552_FSSyncedAfterRepoAdd: the repository's filesystem is
// synced once, after repo-add has written the db.
func TestPublish552_FSSyncedAfterRepoAdd(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch", artifactFile{pkgA, []byte("new-a")})

	calls := 0
	p.syncFS = func(dir string) error {
		calls++
		if dir != repo {
			t.Errorf("synced filesystem of %s, want %s", dir, repo)
		}
		if !exists(t, filepath.Join(repo, db552)) {
			t.Error("filesystem synced before repo-add ran")
		}
		return syncFS(dir)
	}

	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if calls != 1 {
		t.Fatalf("filesystem syncs = %d, want 1", calls)
	}
}

// TestPublish552_TempSyncFailure: a failed file sync fails the publish
// before repo-add: the error names the package, the replaced file is back,
// the new one is gone, and no temporary file is left.
func TestPublish552_TempSyncFailure(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("rebuilt-a")},
		artifactFile{pkgB, []byte("new-b")},
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))
	calls := 0
	p.syncFile = func(f *os.File) error {
		calls++
		if calls == 2 { // pkgB
			return errSync552
		}
		return f.Sync()
	}
	p.syncDir = func(string) error {
		t.Error("directory synced after a failed file sync")
		return nil
	}

	err := p.Publish(context.Background(), "mypkg")
	if !errors.Is(err, errSync552) || !strings.Contains(err.Error(), pkgB) {
		t.Fatalf("error = %v, want the sync failure naming %s", err, pkgB)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("published-a"))
	assertRepoNames(t, repo, pkgA) // no pkgB, no temporary file, no db
}

// TestPublish552_DirSyncFailureUndoes: a failed directory sync fails the
// publish like a failed copy: every placement is undone and repo-add does
// not run.
func TestPublish552_DirSyncFailureUndoes(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("rebuilt-a")},
		artifactFile{pkgB, []byte("new-b")},
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))
	p.syncDir = func(string) error { return errSync552 }
	p.syncFS = func(string) error {
		t.Error("filesystem synced after a failed directory sync")
		return nil
	}

	err := p.Publish(context.Background(), "mypkg")
	if !errors.Is(err, errSync552) || !strings.Contains(err.Error(), "sync repository directory") {
		t.Fatalf("error = %v, want the directory sync failure", err)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("published-a"))
	assertRepoNames(t, repo, pkgA) // no pkgB, no backup, no db
}

// TestPublish552_FSSyncFailure: a failed filesystem sync after repo-add is
// an error, but nothing is undone: the db already names the new files, so
// they stay, a new one as well as a replaced one, and the backups are
// deleted.
func TestPublish552_FSSyncFailure(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("rebuilt-a")},
		artifactFile{pkgB, []byte("new-b")},
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))
	p.syncFS = func(string) error { return errSync552 }

	err := p.Publish(context.Background(), "mypkg")
	if !errors.Is(err, errSync552) || !strings.Contains(err.Error(), "is in the repository database") {
		t.Fatalf("error = %v, want the filesystem sync failure, saying the db names the package", err)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt-a"))
	assertContent(t, filepath.Join(repo, pkgB), []byte("new-b"))
	assertRepoNames(t, repo, pkgA, pkgB, db552) // no backup
}

// TestPublish552_RealSyncsWired: NewPublisher installs the real sync
// functions, not no-ops: each one fails on something it cannot sync.
func TestPublish552_RealSyncsWired(t *testing.T) {
	t.Parallel()
	p := NewPublisher(nil, nil, domain.PackageRepository{}, t.TempDir(), db552).(*impl)
	missing := filepath.Join(t.TempDir(), "missing")

	f, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.syncFile(f); err == nil {
		t.Error("syncFile on a closed file succeeded: not (*os.File).Sync")
	}
	if err := p.syncDir(missing); err == nil {
		t.Error("syncDir on a missing directory succeeded: not durable.SyncDir")
	}
	if err := p.syncFS(missing); err == nil {
		t.Error("syncFS on a missing directory succeeded: not the real syncFS")
	}
}

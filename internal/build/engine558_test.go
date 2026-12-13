package build

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/durable"
	"github.com/pramod/aur-curator/internal/store"
	jsonstore "github.com/pramod/aur-curator/internal/store/json"
)

// Tests for #558: a successful build syncs each package file it copies
// into its build directory, then that directory and builds/, before any
// record names the files. The sync functions are replaced by recorders
// that look at the files and the artifact store at the moment of the call.

var errSync558 = errors.New("injected sync failure")

type engine558 struct {
	engine   *Engine
	paths    *store.StorePaths
	bstore   domain.BuildStore
	artStore domain.ArtifactStore
}

func newEngine558(t *testing.T, contents ...string) engine558 {
	t.Helper()
	paths := store.NewStorePaths(t.TempDir())
	bstore := jsonstore.NewBuildStore(paths)
	artStore := jsonstore.NewArtifactStore(paths)
	return engine558{
		engine:   NewEngine(newFakeBuilder(contents...), bstore, artStore, &fakeGitProviderForBuild{}, paths),
		paths:    paths,
		bstore:   bstore,
		artStore: artStore,
	}
}

// noArtifactRecords fails the test if pkg has any artifact record of a
// build other than keep.
func (s engine558) noArtifactRecords(t *testing.T, pkg domain.PackageName, keep domain.BuildID) {
	t.Helper()
	arts, err := s.artStore.GetArtifactsByPackage(pkg)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	for _, a := range arts {
		if a.BuildID != keep {
			t.Errorf("artifact record %s (build %s) exists", a.Filename, a.BuildID)
		}
	}
}

// TestEngine558_FilesSynced: each package file is synced once, in its
// build directory, holding its full content, before any artifact record
// exists.
func TestEngine558_FilesSynced(t *testing.T) {
	t.Parallel()
	s := newEngine558(t, "content-0", "content-1")
	var synced []string
	s.engine.syncFile = func(f *os.File) error {
		if filepath.Dir(filepath.Dir(f.Name())) != s.paths.BuildsDir() {
			t.Errorf("synced %s, not in a build directory", f.Name())
		}
		want := "content-" + strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f.Name()), "testpkg-1.0-"), "-x86_64.pkg.tar.zst")
		got, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s holds %q at its sync, want %q", f.Name(), got, want)
		}
		s.noArtifactRecords(t, "p558", "")
		synced = append(synced, filepath.Base(f.Name()))
		return f.Sync()
	}

	if _, err := s.engine.RunBuild(context.Background(), "p558"); err != nil {
		t.Fatalf("RunBuild: %v", err)
	}
	want := []string{"testpkg-1.0-0-x86_64.pkg.tar.zst", "testpkg-1.0-1-x86_64.pkg.tar.zst"}
	if !slices.Equal(synced, want) {
		t.Errorf("synced %q, want %q", synced, want)
	}
}

// TestEngine558_DirsSyncedBeforeRecords: the build directory, then
// builds/, are synced once each, after every package file is copied and
// before the first artifact record is saved.
func TestEngine558_DirsSyncedBeforeRecords(t *testing.T) {
	t.Parallel()
	s := newEngine558(t, "content-0", "content-1")
	var synced []string
	s.engine.syncDir = func(dir string) error {
		if dir != s.paths.BuildsDir() {
			for _, name := range []string{"testpkg-1.0-0-x86_64.pkg.tar.zst", "testpkg-1.0-1-x86_64.pkg.tar.zst"} {
				if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
					t.Errorf("%s synced before %s was copied: %v", dir, name, err)
				}
			}
		}
		s.noArtifactRecords(t, "p558", "")
		synced = append(synced, dir)
		return durable.SyncDir(dir)
	}

	b, err := s.engine.RunBuild(context.Background(), "p558")
	if err != nil {
		t.Fatalf("RunBuild: %v", err)
	}
	want := []string{s.paths.BuildArtifactsDir(b.ID), s.paths.BuildsDir()}
	if !slices.Equal(synced, want) {
		t.Errorf("synced %q, want %q", synced, want)
	}
}

// syncFailure558 runs a successful build 1, then build 2 with fail
// applied to its engine, and checks build 2 failed with a sync error,
// left no artifact record, and left build 1 the last success.
func syncFailure558(t *testing.T, fail func(*Engine)) {
	t.Helper()
	s := newEngine558(t, "v1")
	build1, err := s.engine.RunBuild(context.Background(), "p558")
	if err != nil {
		t.Fatalf("build 1: %v", err)
	}

	e2 := NewEngine(newFakeBuilder("v2"), s.bstore, s.artStore, &fakeGitProviderForBuild{}, s.paths)
	fail(e2)
	_, err = e2.RunBuild(context.Background(), "p558")
	if !errors.Is(err, errSync558) || !strings.Contains(err.Error(), "sync") {
		t.Fatalf("build 2 error = %v, want the sync failure", err)
	}

	latest, err := s.bstore.Get("p558")
	if err != nil {
		t.Fatal(err)
	}
	if latest.Status != domain.BuildFailed {
		t.Errorf("build 2 status = %v, want failed", latest.Status)
	}
	last, err := s.bstore.GetLastSuccess("p558")
	if err != nil {
		t.Fatal(err)
	}
	if last == nil || last.ID != build1.ID {
		t.Errorf("last success = %v, want build 1 (%s)", last, build1.ID)
	}
	s.noArtifactRecords(t, "p558", build1.ID)
}

// TestEngine558_FileSyncFailure: a failed file sync fails the build before
// any record names its files.
func TestEngine558_FileSyncFailure(t *testing.T) {
	t.Parallel()
	syncFailure558(t, func(e *Engine) {
		e.syncFile = func(*os.File) error { return errSync558 }
	})
}

// TestEngine558_DirSyncFailure: so does a failed directory sync, of
// either directory.
func TestEngine558_DirSyncFailure(t *testing.T) {
	t.Parallel()
	t.Run("build directory", func(t *testing.T) {
		t.Parallel()
		syncFailure558(t, func(e *Engine) {
			e.syncDir = func(dir string) error {
				if dir == e.paths.BuildsDir() {
					return nil
				}
				return errSync558
			}
		})
	})
	t.Run("builds", func(t *testing.T) {
		t.Parallel()
		syncFailure558(t, func(e *Engine) {
			e.syncDir = func(dir string) error {
				if dir == e.paths.BuildsDir() {
					return errSync558
				}
				return nil
			}
		})
	})
}

// TestEngine558_RealSyncsWired: NewEngine installs the real sync
// functions, not no-ops: each one fails on something it cannot sync.
func TestEngine558_RealSyncsWired(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil, store.NewStorePaths(t.TempDir()))

	f, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := e.syncFile(f); err == nil {
		t.Error("syncFile on a closed file succeeded: not (*os.File).Sync")
	}
	if err := e.syncDir(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("syncDir on a missing directory succeeded: not durable.SyncDir")
	}
}

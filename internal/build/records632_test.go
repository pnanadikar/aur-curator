package build

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/store"
	jsonstore "github.com/pramod/aur-curator/internal/store/json"
)

// Tests for #632: a build record that cannot be read or saved reaches the
// error log, and what is left on disk is what the app then shows. They
// read the log, whose writer is global, so none runs in parallel.

const pkg632 = domain.PackageName("p632")

// fixture632 is a workspace with real stores and an open log.
type fixture632 struct {
	root   string
	paths  *store.StorePaths
	builds *jsonstore.BuildStore
	arts   *jsonstore.ArtifactStore
}

func newFixture632(t *testing.T) fixture632 {
	t.Helper()
	root := t.TempDir()
	applogtest.Open(t, root, false)
	paths := store.NewStorePaths(root)
	return fixture632{root: root, paths: paths, builds: jsonstore.NewBuildStore(paths), arts: jsonstore.NewArtifactStore(paths)}
}

// run builds pkg632 with b, its records kept in bs.
func (f fixture632) run(b *fakeBuilder, bs domain.BuildStore) (*domain.Build, error) {
	return NewEngine(b, bs, f.arts, &fakeGitProviderForBuild{}, f.paths).RunBuild(context.Background(), pkg632)
}

// succeed and fail are earlier builds, whose records are saved.
func (f fixture632) succeed(t *testing.T) domain.BuildID {
	t.Helper()
	b, err := f.run(newFakeBuilder("ok"), f.builds)
	if err != nil {
		t.Fatalf("earlier build: %v", err)
	}
	return b.ID
}

func (f fixture632) fail(t *testing.T) domain.BuildID {
	t.Helper()
	b, err := f.run(failing632(), f.builds)
	if err == nil {
		t.Fatal("earlier build did not fail")
	}
	return b.ID
}

func failing632() *fakeBuilder   { b := newFakeBuilder("x"); b.failNext = true; return b }
func cancelled632() *fakeBuilder { b := newFakeBuilder("x"); b.cancel = true; return b }

// damage makes a record file unreadable as JSON, as a hand edit does.
func damage632(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f fixture632) latest(t *testing.T) *domain.Build {
	t.Helper()
	b, err := f.builds.Get(pkg632)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return b
}

// wantWarning checks that the log has one warning, about the unreadable
// record, and that it names the package and the cause.
func (f fixture632) wantWarning(t *testing.T) {
	t.Helper()
	w := applogtest.Warnings(t, f.root)
	if len(w) != 1 || w[0].Str("msg") != "latest build record not read; building without it" ||
		w[0].Str("source") != "build" || w[0].Str("pkg") != string(pkg632) ||
		!strings.Contains(w[0].Str("err"), "build.json") {
		t.Errorf("warnings = %v, want one naming the unreadable record", w)
	}
}

// TestRecords632_Unreadable: the build goes on, with a warning, and the
// last success stands in for the record: a failure keeps its pointer, a
// success purges its directory, a cancel restores it.
func TestRecords632_Unreadable(t *testing.T) {
	setup := func(t *testing.T) (fixture632, domain.BuildID) {
		f := newFixture632(t)
		oldFail := f.fail(t)
		old := f.succeed(t) // its record names oldFail
		if got := f.latest(t).LastFailureBuildID; got != oldFail {
			t.Fatalf("setup: last failure = %q, want %q", got, oldFail)
		}
		damage632(t, mustPath(f.paths.BuildPath(pkg632)))
		return f, old
	}

	t.Run("build fails", func(t *testing.T) {
		f, old := setup(t)
		if _, err := f.run(failing632(), f.builds); err == nil {
			t.Fatal("want the build's failure")
		}
		f.wantWarning(t)
		if b := f.latest(t); b.Status != domain.BuildFailed || b.LastSuccessBuildID != old {
			t.Errorf("record = %s, last success %q; want failed, %q", b.Status, b.LastSuccessBuildID, old)
		}
		// This build's directory and the last success's: the earlier
		// failure's is purged.
		if n := len(dirs632(t, f)); n != 2 {
			t.Errorf("%d build directories, want 2", n)
		}
	})
	t.Run("build succeeds", func(t *testing.T) {
		f, old := setup(t)
		b, err := f.run(newFakeBuilder("new"), f.builds)
		if err != nil {
			t.Fatal(err)
		}
		f.wantWarning(t)
		if exists(f.paths.BuildArtifactsDir(old)) {
			t.Error("the old success's directory was not purged")
		}
		if ls, err := f.builds.GetLastSuccess(pkg632); err != nil || ls.ID != b.ID {
			t.Errorf("last success = %v, %v; want the new build", ls, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		f, old := setup(t)
		if _, err := f.run(cancelled632(), f.builds); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want a cancel", err)
		}
		f.wantWarning(t)
		if b := f.latest(t); b.ID != old || b.Status != domain.BuildSuccess {
			t.Errorf("record = %s %q, want the last success %q", b.Status, b.ID, old)
		}
	})
	t.Run("last success unreadable too", func(t *testing.T) {
		f, _ := setup(t)
		damage632(t, mustPath(f.paths.LastSuccessBuildPath(pkg632)))
		if _, err := f.run(newFakeBuilder("new"), f.builds); err != nil {
			t.Fatal(err)
		}
		f.wantWarning(t)
		if w := applogtest.Warnings(t, f.root); len(w) == 1 && !strings.Contains(w[0].Str("err"), "last-success.json") {
			t.Errorf("warning lacks the second read: %v", w[0])
		}
	})
}

// TestRecords632_NoRecord: a first build has nothing to read, which is not
// a warning.
func TestRecords632_NoRecord(t *testing.T) {
	f := newFixture632(t)
	f.succeed(t)
	f.succeed(t)
	if w := applogtest.Warnings(t, f.root); len(w) != 0 {
		t.Errorf("warnings = %v, want none", w)
	}
}

// dirs632 is the names of the build directories.
func dirs632(t *testing.T, f fixture632) []string {
	t.Helper()
	entries, err := os.ReadDir(f.paths.BuildsDir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestRecords632_CancelNotRestored: a cancel that cannot put the previous
// record back is a failure, not a cancel; the record still names the
// build, so its directory stays, without the workspace.
func TestRecords632_CancelNotRestored(t *testing.T) {
	check := func(t *testing.T, f fixture632, bs *failingSaveBuildStore, want string) {
		t.Helper()
		bs.BuildStore = f.builds
		b, err := f.run(cancelled632(), bs)
		if err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
		if errors.Is(err, context.Canceled) {
			t.Error("the error counts as a cancel")
		}
		if b != nil {
			t.Errorf("build = %v, want none", b)
		}
		rec := f.latest(t)
		if rec.Status != domain.BuildRunning {
			t.Fatalf("record = %s, want running", rec.Status)
		}
		if !exists(f.paths.BuildLogPath(rec.ID)) {
			t.Error("the build's log was deleted, but the record names it")
		}
		if exists(f.paths.BuildWorkDir(rec.ID)) {
			t.Error("the cancelled build's workspace was kept")
		}
	}
	t.Run("restore", func(t *testing.T) {
		f := newFixture632(t)
		f.succeed(t)
		check(t, f, &failingSaveBuildStore{failSaveN: 3}, "cancelled, but its record was not restored: simulated save failure")
	})
	t.Run("first build", func(t *testing.T) {
		check(t, newFixture632(t), &failingSaveBuildStore{failDelete: true}, "cancelled, but its record was not removed: simulated delete failure")
	})
}

// TestRecords632_FailureNotSaved: the error log says that the failure was
// not recorded; the build's own error is what RunBuild returns.
func TestRecords632_FailureNotSaved(t *testing.T) {
	f := newFixture632(t)
	b, err := f.run(failing632(), &failingSaveBuildStore{BuildStore: f.builds, failSaveN: 3})
	if err == nil || err.Error() != "simulated build failure" {
		t.Fatalf("err = %v, want the build's own", err)
	}
	if rec := f.latest(t); rec.Status != domain.BuildRunning {
		t.Fatalf("record = %s, want running", rec.Status)
	}
	f.wantNotRecorded(t, b.ID)
}

// wantNotRecorded checks that the log's only error says build id's failure
// was not recorded, and why.
func (f fixture632) wantNotRecorded(t *testing.T, id domain.BuildID) {
	t.Helper()
	e := applogtest.Errors(t, f.root)
	if len(e) != 1 || e[0].Str("msg") != "build failure not recorded; its last saved status is still shown" ||
		e[0].Str("source") != "build" || e[0].Str("pkg") != string(pkg632) ||
		e[0].Str("cause") != "simulated save failure" || e[0].Str("build_id") != string(id) {
		t.Errorf("errors = %v, want one saying the failure of %s was not recorded", e, id)
	}
}

// TestRecords632_RunningNotSaved: a build whose running record cannot be
// saved is recorded as failed, not left pending.
func TestRecords632_RunningNotSaved(t *testing.T) {
	f := newFixture632(t)
	old := f.succeed(t)
	builder := newFakeBuilder("new")
	_, err := f.run(builder, &failingSaveBuildStore{BuildStore: f.builds, failSaveN: 2})
	if err == nil || err.Error() != "save running build: simulated save failure" {
		t.Fatalf("err = %v", err)
	}
	if builder.gotWorkspace != "" {
		t.Error("the builder ran")
	}
	rec := f.latest(t)
	if rec.Status != domain.BuildFailed || rec.LastFailureBuildID != rec.ID || rec.LastSuccessBuildID != old {
		t.Errorf("record = %s, last failure %q, last success %q; want failed, itself, %q",
			rec.Status, rec.LastFailureBuildID, rec.LastSuccessBuildID, old)
	}
}

// TestRecords632_SuccessLeftOnDisk: build.json says Success, then neither
// last-success.json nor the failure can be saved. The artifact records
// stay, so the success on disk is true: a first build counts as built,
// with every file recorded, and a rebuild leaves the old success alone.
func TestRecords632_SuccessLeftOnDisk(t *testing.T) {
	check := func(t *testing.T, f fixture632, wantLastSuccess func(rec *domain.Build) domain.BuildID) {
		t.Helper()
		bs := &failingSaveBuildStore{BuildStore: f.builds, failSaveFrom: 4, failLastSuccess: true}
		b, err := f.run(newFakeBuilder("new"), bs)
		if err == nil || err.Error() != "save last success: simulated last-success save failure" {
			t.Fatalf("err = %v", err)
		}
		f.wantNotRecorded(t, b.ID)
		rec := f.latest(t)
		if rec.ID != b.ID || rec.Status != domain.BuildSuccess || len(rec.ArtifactIDs) != 1 {
			t.Fatalf("record = %s %q, %d artifacts; want this build's success", rec.Status, rec.ID, len(rec.ArtifactIDs))
		}
		art, err := f.arts.Get(rec.ArtifactIDs[0])
		if err != nil {
			t.Fatalf("the artifact record the success names is gone: %v", err)
		}
		if !exists(f.paths.BuildArtifactsDir(b.ID) + "/" + art.Filename) {
			t.Error("the package file is gone")
		}
		ls, err := f.builds.GetLastSuccess(pkg632)
		if err != nil || ls.ID != wantLastSuccess(rec) {
			t.Errorf("last success = %v, %v", ls, err)
		}
	}
	t.Run("first build", func(t *testing.T) {
		check(t, newFixture632(t), func(rec *domain.Build) domain.BuildID { return rec.ID })
	})
	t.Run("rebuild", func(t *testing.T) {
		f := newFixture632(t)
		old := f.succeed(t)
		check(t, f, func(*domain.Build) domain.BuildID { return old })
	})
}

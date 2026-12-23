package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/domain"
)

// Tests for #644: a build's clean-up that fails is a warning in the error
// log, and does not change the build's result.

// wantWarning644 checks that the log's only warning is msg, about build id.
func (f fixture632) wantWarning644(t *testing.T, msg string, id domain.BuildID) {
	t.Helper()
	w := applogtest.Warnings(t, f.root)
	if len(w) != 1 || w[0].Str("msg") != msg || w[0].Str("source") != "build" ||
		w[0].Str("pkg") != string(pkg632) || w[0].Str("build_id") != string(id) || w[0].Str("err") == "" {
		t.Errorf("warnings = %v, want %q for build %s", w, msg, id)
	}
}

// TestCleanup644_BuildDir: the old success's directory cannot be deleted;
// the new build still succeeds.
func TestCleanup644_BuildDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory modes")
	}
	f := newFixture632(t)
	old := f.succeed(t)
	locked := filepath.Join(f.paths.BuildArtifactsDir(old), "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // a directory needs its x bit
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // as above

	b, err := f.run(newFakeBuilder("new"), f.builds)
	if err != nil || b.Status != domain.BuildSuccess {
		t.Fatalf("build = %v, %v; want a success", b, err)
	}
	f.wantWarning644(t, "build directory not deleted", old)
}

// TestCleanup644_ArtifactRecord: a failed build's artifact record cannot be
// deleted; the build's own failure is what is returned.
func TestCleanup644_ArtifactRecord(t *testing.T) {
	f := newFixture632(t)
	builds := &failingSaveBuildStore{BuildStore: f.builds, failLastSuccess: true}
	arts := &fakeFailingArtifactStore{store: f.arts, failDelete: true}
	b, err := NewEngine(newFakeBuilder("new"), builds, arts, &fakeGitProviderForBuild{}, f.paths).RunBuild(t.Context(), pkg632)
	if err == nil || err.Error() != "save last success: simulated last-success save failure" {
		t.Fatalf("err = %v, want the build's own", err)
	}
	f.wantWarning644(t, "failed build's artifact record not deleted", b.ID)
	if w := applogtest.Warnings(t, f.root); len(w) == 1 && w[0].Str("id") == "" {
		t.Errorf("the warning does not name the record: %v", w[0])
	}
}

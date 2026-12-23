package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/store"
	jsonstore "github.com/pramod/aur-curator/internal/store/json"
)

// Tests for #630: a removal is finished, undone, or finished by running it
// again, and says which. They read the log, so none runs in parallel.

// world630 is a workspace with one published package, "yay", its records
// in real JSON stores and a Gitea that is a set of names. It is the
// remover's forge and wraps its stores, so a test can end the removal's
// goroutine between any two of its calls, as a kill does.
type world630 struct {
	t           *testing.T
	root        string
	paths       *store.StorePaths
	gitea       map[string]bool
	giteaErr    error
	onDelete    func() // runs inside the Gitea request
	killAt      int    // end the goroutine at this call; 0 = never
	calls       int
	killed      bool
	reviewErr   error
	artifactErr error // returned by GetArtifactsByPackage beside the records
	reviews     domain.ReviewStore
	builds      domain.BuildStore
	artifacts   domain.ArtifactStore
}

func newWorld630(t *testing.T) *world630 {
	t.Helper()
	w := &world630{t: t, root: t.TempDir(), gitea: map[string]bool{"yay": true}}
	applogtest.Open(t, w.root, false)
	w.paths = store.NewStorePaths(w.root)
	w.reviews, w.builds, w.artifacts = jsonstore.NewReviewStore(w.paths), jsonstore.NewBuildStore(w.paths), jsonstore.NewArtifactStore(w.paths)
	w.must(os.MkdirAll(filepath.Join(w.root, "yay"), 0o750))
	w.must(os.WriteFile(filepath.Join(w.root, "yay", "PKGBUILD"), []byte("pkgver=1\n"), 0o600))
	w.must(w.reviews.Save("yay", &domain.Review{ID: "yay@c1", PackageName: "yay", Status: domain.ReviewApproved}))
	success := &domain.Build{ID: "b1", PackageName: "yay", Status: domain.BuildSuccess, LastSuccessBuildID: "b1", LastFailureBuildID: "b0", ArtifactIDs: []domain.ArtifactID{"a1"}}
	w.must(w.builds.Save("yay", success))
	w.must(w.builds.SaveLastSuccess("yay", success))
	w.must(w.artifacts.Save("a1", &domain.Artifact{ID: "a1", BuildID: "b1", PackageName: "yay"}))
	for _, id := range []domain.BuildID{"b0", "b1"} {
		w.must(os.MkdirAll(w.paths.BuildArtifactsDir(id), 0o750))
	}
	return w
}

func (w *world630) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// call counts a point between two steps, and ends the goroutine at killAt.
func (w *world630) call() {
	w.calls++
	if w.calls == w.killAt {
		w.killed = true
		runtime.Goexit()
	}
}

func (w *world630) DeleteRepository(ctx context.Context, name string) error {
	w.call()
	if w.onDelete != nil {
		w.onDelete()
	}
	if err := errors.Join(w.giteaErr, ctx.Err()); err != nil {
		return err
	}
	if !w.gitea[name] {
		return git.ErrNoSuchRepository
	}
	delete(w.gitea, name)
	w.call()
	return nil
}

type reviews630 struct {
	domain.ReviewStore
	w *world630
}

func (s reviews630) Delete(pkg domain.PackageName) error {
	if s.w.reviewErr != nil {
		return s.w.reviewErr
	}
	err := s.ReviewStore.Delete(pkg)
	s.w.call()
	return err
}

type builds630 struct {
	domain.BuildStore
	w *world630
}

func (s builds630) Delete(pkg domain.PackageName) error {
	err := s.BuildStore.Delete(pkg)
	s.w.call()
	return err
}

type artifacts630 struct {
	domain.ArtifactStore
	w *world630
}

func (s artifacts630) GetArtifactsByPackage(pkg domain.PackageName) ([]domain.Artifact, error) {
	as, err := s.ArtifactStore.GetArtifactsByPackage(pkg)
	return as, errors.Join(err, s.w.artifactErr)
}

func (s artifacts630) Delete(id domain.ArtifactID) error {
	err := s.ArtifactStore.Delete(id)
	s.w.call()
	return err
}

// remove runs one removal in its own goroutine, so a kill ends only that.
func (w *world630) remove(ctx context.Context) removeResult {
	var res removeResult
	done := make(chan struct{})
	go func() {
		defer close(done)
		res = remover{
			paths: w.paths, repoPath: filepath.Join(w.root, "yay"), forge: w,
			reviews: reviews630{w.reviews, w}, builds: builds630{w.builds, w}, artifacts: artifacts630{w.artifacts, w},
		}.remove(ctx, "yay", &removal{})
	}()
	<-done
	return res
}

// files lists what the workspace holds, but the logs and the empty
// directories that are always there.
func (w *world630) files() []string {
	w.t.Helper()
	keep := map[string]bool{".aur-curator/packages": true, ".aur-curator/artifacts": true, ".aur-curator/builds": true, ".aur-curator/removing": true}
	var got []string
	w.must(filepath.WalkDir(w.root, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(w.root, path)
		if err == nil && rel != "." && rel != ".aur-curator" && !keep[rel] && !strings.HasSuffix(rel, ".log") {
			got = append(got, rel)
		}
		return err
	}))
	return got
}

func (w *world630) assertGone() {
	w.t.Helper()
	if got := w.files(); len(got) != 0 {
		w.t.Errorf("left in the workspace: %v", got)
	}
	if w.gitea["yay"] {
		w.t.Error("the Gitea repository is left")
	}
}

func (w *world630) listed() bool {
	w.t.Helper()
	pkgs, _, err := catalog.NewFilesystemCatalog(w.root).Packages(context.Background())
	w.must(err)
	return reflect.DeepEqual(pkgs, []domain.PackageName{"yay"})
}

// TestRemove630_Complete: everything is removed, and only then is it said.
func TestRemove630_Complete(t *testing.T) {
	w := newWorld630(t)
	res := w.remove(context.Background())
	if !res.complete() || res.message("yay") != "Removed \"yay\".\n" {
		t.Errorf("complete = %v, message = %q", res.complete(), res.message("yay"))
	}
	w.assertGone()
}

// TestRemove630_Killed: killed anywhere, the package is not listed, an
// import is refused, the TUI says so, and removing again finishes.
func TestRemove630_Killed(t *testing.T) {
	points := []string{"before Gitea", "after Gitea", "after the review", "after the build", "after the artifact"}
	for i, name := range points {
		t.Run(name, func(t *testing.T) {
			w := newWorld630(t)
			w.killAt = i + 1
			w.remove(context.Background())
			if !w.killed {
				t.Fatal("not killed")
			}
			if w.listed() {
				t.Error("the package is still listed")
			}
			if err := checkRemovalFinished(w.paths, "yay"); err == nil {
				t.Error("an import would be accepted")
			}
			if got, want := unfinishedRemovals(w.paths), "An earlier remove did not finish: run remove again for yay"; got != want {
				t.Errorf("startup notice = %q, want %q", got, want)
			}

			if res := w.remove(context.Background()); !res.complete() {
				t.Errorf("removing again: %s", res.message("yay"))
			}
			w.assertGone()
			if err := checkRemovalFinished(w.paths, "yay"); err != nil {
				t.Errorf("an import is still refused: %v", err)
			}
			if got := unfinishedRemovals(w.paths); got != "" {
				t.Errorf("startup notice = %q, want none", got)
			}
		})
	}
}

// TestRemove630_GiteaFails: nothing is removed when Gitea cannot delete the
// repository, and the message says why.
func TestRemove630_GiteaFails(t *testing.T) {
	for _, tt := range []struct {
		name        string
		err         error
		cancel      bool
		interrupted bool
		want        string
	}{
		{"refused", errors.New("delete repository: connection refused"), false, false, "delete repository: connection refused"},
		{"timed out", fmt.Errorf("delete: %w", context.DeadlineExceeded), false, true, "deadline exceeded"},
		{"cancelled", nil, true, true, "cancelled"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld630(t)
			before := w.files()
			w.giteaErr = tt.err
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancel {
				w.onDelete = cancel
			}

			res := w.remove(ctx)
			msg := res.message("yay")
			if !res.kept || res.complete() || !strings.HasPrefix(msg, `remove "yay": nothing was removed`) || !strings.Contains(msg, tt.want) {
				t.Errorf("kept = %v, message = %q", res.kept, msg)
			}
			if got := strings.Contains(msg, "its repository may be gone"); got != tt.interrupted {
				t.Errorf("says the repository may be gone = %v, want %v: %q", got, tt.interrupted, msg)
			}
			if after := w.files(); !reflect.DeepEqual(after, before) {
				t.Errorf("the workspace changed:\n got %v\nwant %v", after, before)
			}
			if !w.listed() {
				t.Error("the package is no longer listed")
			}
			if len(applogtest.Errors(t, w.root)) != 1 {
				t.Errorf("error log = %v, want one record", applogtest.Errors(t, w.root))
			}
		})
	}
}

// TestRemove630_NotMovedBack: a clone that cannot be moved back is said,
// not called unchanged, and removing again finishes.
func TestRemove630_NotMovedBack(t *testing.T) {
	w := newWorld630(t)
	w.giteaErr = errors.New("boom")
	blocker := filepath.Join(w.root, "yay", "in the way")
	w.onDelete = func() { w.must(os.MkdirAll(blocker, 0o750)) }
	res := w.remove(context.Background())
	if msg := res.message("yay"); res.kept || !strings.Contains(msg, "not finished") || !strings.Contains(msg, "could not be moved back") {
		t.Errorf("kept = %v, message = %q", res.kept, msg)
	}
	w.giteaErr, w.onDelete = nil, nil
	if res := w.remove(context.Background()); !res.complete() {
		t.Errorf("removing again: %s", res.message("yay"))
	}
	w.assertGone()
}

// TestRemove630_GiteaFailsAgain: when a removal being finished fails at
// Gitea, it is still unfinished.
func TestRemove630_GiteaFailsAgain(t *testing.T) {
	w := newWorld630(t)
	w.killAt = 1
	w.remove(context.Background())
	w.giteaErr = errors.New("boom")
	res := w.remove(context.Background())
	if msg := res.message("yay"); res.kept || !strings.HasPrefix(msg, `remove "yay": not finished: boom`) {
		t.Errorf("kept = %v, message = %q", res.kept, msg)
	}
	if w.listed() || checkRemovalFinished(w.paths, "yay") == nil {
		t.Error("the removal is no longer marked unfinished")
	}
}

// TestRemove630_LocalStepFails: a record that cannot be deleted is named,
// the others are deleted, and removing again finishes.
func TestRemove630_LocalStepFails(t *testing.T) {
	w := newWorld630(t)
	w.reviewErr = errors.New("disk on fire")
	res := w.remove(context.Background())
	msg := res.message("yay")
	if res.complete() || !strings.Contains(msg, "partly removed") || !strings.Contains(msg, "  - the review: disk on fire\n") || strings.Contains(msg, "Removed") {
		t.Errorf("message = %q", msg)
	}
	if as, err := w.artifacts.GetArtifactsByPackage("yay"); err != nil || len(as) != 0 {
		t.Errorf("artifacts = %v, %v; want the later steps done", as, err)
	}
	if checkRemovalFinished(w.paths, "yay") == nil {
		t.Error("the removal is not marked unfinished")
	}
	w.reviewErr = nil
	if res := w.remove(context.Background()); !res.complete() {
		t.Errorf("removing again: %s", res.message("yay"))
	}
	w.assertGone()
}

// TestRemove630_BuildDirStays: while a build directory cannot be deleted,
// the build records that name it stay, so removing again finds it.
func TestRemove630_BuildDirStays(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory modes")
	}
	w := newWorld630(t)
	dir := w.paths.BuildArtifactsDir("b0")
	w.must(os.WriteFile(filepath.Join(dir, "build.log"), nil, 0o600))
	w.must(os.Chmod(dir, 0o500))                   //nolint:gosec // read-only on purpose
	t.Cleanup(func() { _ = os.Chmod(dir, 0o750) }) //nolint:gosec // so TempDir can be removed

	res := w.remove(context.Background())
	if msg := res.message("yay"); len(res.left) != 1 || !strings.Contains(msg, dir) {
		t.Errorf("message = %q, want it to name %s", msg, dir)
	}
	if _, err := w.builds.Get("yay"); err != nil {
		t.Errorf("the build record: %v, want it kept", err)
	}
	w.must(os.Chmod(dir, 0o750)) //nolint:gosec // as created
	if res := w.remove(context.Background()); !res.complete() {
		t.Errorf("removing again: %s", res.message("yay"))
	}
	w.assertGone()
}

// TestRemove630_Unreadable: records that cannot be read do not hold the
// removal up; the message says what may be left.
func TestRemove630_Unreadable(t *testing.T) {
	w := newWorld630(t)
	path, err := w.paths.BuildPath("yay")
	w.must(err)
	w.must(os.WriteFile(path, []byte("{"), 0o600))
	w.artifactErr = errors.New("a9: unreadable")

	res := w.remove(context.Background())
	msg := res.message("yay")
	if res.complete() || !strings.HasPrefix(msg, "Removed \"yay\".\n") || !strings.Contains(msg, "its build directories: ") ||
		!strings.Contains(msg, "a9: unreadable") || !strings.Contains(msg, "Run check") {
		t.Errorf("message = %q", msg)
	}
	if err := checkRemovalFinished(w.paths, "yay"); err != nil {
		t.Errorf("still unfinished: %v", err)
	}
	if got, want := w.files(), []string{".aur-curator/builds/b0", ".aur-curator/builds/b1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("left = %v, want only the build directories %v", got, want)
	}
}

// TestRemove630_NotOnGitea: a repository Gitea does not find counts as
// deleted, and is said.
func TestRemove630_NotOnGitea(t *testing.T) {
	w := newWorld630(t)
	w.gitea = map[string]bool{}
	res := w.remove(context.Background())
	if msg := res.message("yay"); !res.complete() || !strings.Contains(msg, "Its Gitea repository was not found") {
		t.Errorf("complete = %v, message = %q", res.complete(), msg)
	}
	w.assertGone()
}

// TestRemove630_HasDeadline: the request to Gitea cannot hang for ever.
func TestRemove630_HasDeadline(t *testing.T) {
	var ok bool
	forge := forgeFunc630(func(ctx context.Context) error { _, ok = ctx.Deadline(); return nil })
	if err := (remover{forge: forge}).deleteRemote(context.Background(), "yay"); err != nil || !ok {
		t.Errorf("err = %v, deadline = %v; want one", err, ok)
	}
}

type forgeFunc630 func(context.Context) error

func (f forgeFunc630) DeleteRepository(ctx context.Context, _ string) error { return f(ctx) }

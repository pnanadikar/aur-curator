package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
)

// Tests for #629: wherever an Import stops, nothing unreviewed counts as
// merged and no half-imported package is listed.

// initRunner629 is a fakeRunner whose successful `git init` makes the
// directory, as git does.
type initRunner629 struct{ fakeRunner }

func (r *initRunner629) Run(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := r.fakeRunner.Run(ctx, dir, args...)
	if err == nil && args[0] == "init" {
		err = os.MkdirAll(args[len(args)-1], 0o750)
	}
	return out, err
}

// assertNoLocalTrace629 fails if the workspace lists yay, or an Import's
// working directory is left.
func assertNoLocalTrace629(t *testing.T, root string) {
	t.Helper()
	for _, path := range []string{filepath.Join(root, "yay"), workDir629(root)} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: err = %v, want it not to exist", path, err)
		}
	}
}

func workDir629(root string) string {
	return filepath.Join(root, ".aur-curator", "importing", "yay")
}

// TestImportSequence629: the git commands, in order, and where each runs.
func TestImportSequence629(t *testing.T) {
	root := t.TempDir()
	work := workDir629(root)
	r := &initRunner629{}
	f := &fakeForge{}
	p := &provider{catalog: catalog.NewFilesystemCatalog(root), runner: r, forge: f, client: mockAUROk()}
	if err := p.Import(context.Background(), "yay"); err != nil {
		t.Fatal(err)
	}
	want := []runnerCall{
		{Dir: filepath.Dir(work), Args: []string{"init", "--object-format=sha1", "-b", "master", work}},
		{Dir: work, Args: []string{"remote", "add", "upstream", "https://aur.archlinux.org/yay.git"}},
		{Dir: work, Args: []string{"fetch", "upstream"}},
		{Dir: work, Args: []string{"commit", "--allow-empty", "-m", "Initial managed branch"}},
		{Dir: work, Args: []string{"remote", "add", "origin", "https://gitea.example.com/aur/yay.git"}},
	}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("git calls:\n got %v\nwant %v", r.calls, want)
	}
	if !reflect.DeepEqual(f.created, []string{"yay"}) {
		t.Errorf("Gitea repositories created = %v, want [yay]", f.created)
	}
}

// world629 is a workspace, an AUR repository with two commits and a Gitea
// that holds bare repositories. It is the git runner and the forge of its
// provider. killAt ends the Import's goroutine after that many completed
// steps (git calls and the Gitea call), running none of Import's own
// failure handling, as a kill does.
type world629 struct {
	t            *testing.T
	root, aur    string
	origin       string
	tip          string // the AUR's newest commit
	killAt, done int
	killed       bool
	p            *provider
}

func newWorld629(t *testing.T) *world629 {
	t.Helper()
	base := t.TempDir()
	w := &world629{t: t, root: filepath.Join(base, "ws"), aur: filepath.Join(base, "aur.git"), origin: filepath.Join(base, "gitea.git"), killAt: -1}
	seed := filepath.Join(base, "seed")
	mustMkdir(t, w.root)
	mustMkdir(t, seed)
	runGit(t, base, "init", "--bare", "-b", "master", w.aur)
	runGit(t, seed, "init", "-b", "master")
	for _, v := range []string{"1.0", "1.1"} {
		writeFile(t, filepath.Join(seed, "PKGBUILD"), "pkgver="+v+"\n")
		runGit(t, seed, "add", "PKGBUILD")
		runGit(t, seed, "commit", "-m", "upstream "+v)
	}
	runGit(t, seed, "push", w.aur, "master")
	w.tip = strings.TrimSpace(runGit(t, seed, "rev-parse", "HEAD"))
	w.p = &provider{catalog: catalog.NewFilesystemCatalog(w.root), runner: w, forge: w, client: mockAUROk()}
	return w
}

func (w *world629) step() {
	w.done++
	if w.done == w.killAt {
		w.killed = true
		runtime.Goexit()
	}
}

// Run is git, with the AUR's address replaced by the local repository's.
func (w *world629) Run(ctx context.Context, dir string, args ...string) (string, error) {
	real := append([]string(nil), args...)
	for i, a := range real {
		if a == AURCloneURL("yay") {
			real[i] = w.aur
		}
	}
	out, err := ExecRunner{}.Run(ctx, dir, real...)
	w.step()
	return out, err
}

func (w *world629) CreateRepository(context.Context, string) (string, error) {
	if _, err := os.Lstat(w.origin); err == nil {
		return "", errors.New("already exists on Gitea")
	}
	runGit(w.t, filepath.Dir(w.origin), "init", "--bare", w.origin)
	w.step()
	return w.origin, nil
}

func (w *world629) ListRepositories(context.Context) ([]RemoteRepository, error) { return nil, nil }

func (w *world629) DeleteRepository(context.Context, string) error { return os.RemoveAll(w.origin) }

// importPkg imports yay in its own goroutine, so a kill ends only that.
func (w *world629) importPkg() (err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = w.p.Import(context.Background(), "yay")
	}()
	<-done
	return err
}

func (w *world629) packages() []domain.PackageName {
	w.t.Helper()
	pkgs, rejected, err := w.p.catalog.Packages(context.Background())
	if err != nil || len(rejected) > 0 {
		w.t.Fatalf("Packages: %v, rejected %v", err, rejected)
	}
	return pkgs
}

// assertImported checks a finished Import: listed, its first review shows
// every file, nothing is merged, and Merge pushes and moves master.
func (w *world629) assertImported() {
	w.t.Helper()
	ctx := context.Background()
	if got := w.packages(); !reflect.DeepEqual(got, []domain.PackageName{"yay"}) {
		w.t.Fatalf("packages = %v, want [yay]", got)
	}
	d, err := w.p.Diff(ctx, "yay")
	if err != nil {
		w.t.Fatal(err)
	}
	if len(d.Files) != 1 || len(d.Commits) != 2 || d.BaseCommit != "" {
		w.t.Errorf("first review: %d files, %d commits, base %q; want 1, 2 and none", len(d.Files), len(d.Commits), d.BaseCommit)
	}
	if merged, err := w.p.IsMerged(ctx, "yay", w.tip); err != nil || merged {
		w.t.Errorf("IsMerged before Merge = %v, %v; want false", merged, err)
	}
	if err := w.p.Merge(ctx, "yay", w.tip); err != nil {
		w.t.Fatalf("Merge: %v", err)
	}
	if merged, err := w.p.IsMerged(ctx, "yay", w.tip); err != nil || !merged {
		w.t.Errorf("IsMerged after Merge = %v, %v; want true", merged, err)
	}
	if got := strings.TrimSpace(runGit(w.t, w.origin, "rev-parse", "refs/heads/master")); got != w.tip {
		w.t.Errorf("Gitea's master = %s, want %s", got, w.tip)
	}
}

// TestImport629_Complete: an Import that runs to its end.
func TestImport629_Complete(t *testing.T) {
	w := newWorld629(t)
	if err := w.importPkg(); err != nil {
		t.Fatal(err)
	}
	w.assertImported()
	if _, err := os.Lstat(workDir629(w.root)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working directory is left: %v", err)
	}
}

// TestImport629_Killed: killed after any step, the package is not listed,
// master holds nothing of the AUR's, and importing again works once the
// Gitea repository, if created, is deleted.
func TestImport629_Killed(t *testing.T) {
	steps := []string{"init", "add upstream", "fetch", "commit", "create on Gitea", "add origin"}
	for i, name := range steps {
		t.Run(name, func(t *testing.T) {
			w := newWorld629(t)
			w.killAt = i + 1
			if err := w.importPkg(); err != nil || !w.killed {
				t.Fatalf("err = %v, killed = %v; want a kill", err, w.killed)
			}
			if got := w.packages(); len(got) != 0 {
				t.Errorf("packages = %v, want none", got)
			}
			// Even looked at directly, the AUR's commit is not in master.
			out, err := ExecRunner{}.Run(context.Background(), workDir629(w.root), "for-each-ref", "--contains", w.tip, "refs/heads/")
			if i >= 2 && err != nil {
				t.Errorf("for-each-ref: %v", err)
			}
			if out != "" {
				t.Errorf("local branches hold the AUR's commit: %s", out)
			}

			if i >= 4 {
				if err := w.importPkg(); err == nil || !strings.Contains(err.Error(), "already exists on Gitea") {
					t.Fatalf("err = %v, want Gitea's refusal", err)
				}
				assertNoLocalTrace629(t, w.root)
				if err := w.DeleteRepository(context.Background(), "yay"); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.importPkg(); err != nil {
				t.Fatalf("importing again: %v", err)
			}
			w.assertImported()
		})
	}
}

// TestImport629_LeftoverReported: removing what a killed Import left is
// recorded in the error log.
func TestImport629_LeftoverReported(t *testing.T) {
	w := newWorld629(t)
	applogtest.Open(t, w.root, false)
	mustMkdir(t, workDir629(w.root))
	if err := w.importPkg(); err != nil {
		t.Fatal(err)
	}
	recs := applogtest.Warnings(t, w.root)
	if len(recs) != 1 || recs[0].Str("path") != workDir629(w.root) {
		t.Errorf("warnings = %v, want one naming the directory", recs)
	}
}

// TestImport629_AlreadyThere: an existing directory is refused, unchanged,
// and nothing is created on Gitea.
func TestImport629_AlreadyThere(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "yay")) // empty: a rename would replace it
	r, f := &initRunner629{}, &fakeForge{}
	p := &provider{catalog: catalog.NewFilesystemCatalog(root), runner: r, forge: f, client: mockAUROk()}
	err := p.Import(context.Background(), "yay")
	if !errors.Is(err, ErrAlreadyImported) {
		t.Fatalf("err = %v, want ErrAlreadyImported", err)
	}
	if strings.Contains(err.Error(), "Before retrying") {
		t.Errorf("unexpected guidance: %v", err)
	}
	if len(f.created) != 0 || len(r.calls) != 0 {
		t.Errorf("created %v on Gitea and ran %v, want nothing", f.created, r.calls)
	}
}

// TestImport629_Cancelled: a cancelled Import removes its directory and says
// what is left. It is an error-log entry only when something is.
func TestImport629_Cancelled(t *testing.T) {
	cancelled := fmt.Errorf("git: %w", context.Canceled)
	for _, tt := range []struct {
		name     string
		errs     []error
		forgeErr error
		want     string
		logged   int
	}{
		{"download", []error{nil, nil, cancelled}, nil, "Nothing was left behind.", 0},
		{"creating on Gitea", nil, cancelled, `Before retrying, delete the Gitea repository "yay" if it was created (the request was interrupted).`, 1},
		{"after Gitea", []error{nil, nil, nil, nil, cancelled}, nil, "Before retrying, delete the Gitea repository https://gitea.example.com/aur/yay.git.", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			applogtest.Open(t, root, false)
			p := &provider{catalog: catalog.NewFilesystemCatalog(root), runner: &initRunner629{fakeRunner{errs: tt.errs}}, forge: &fakeForge{err: tt.forgeErr}, client: mockAUROk()}
			err := p.Import(context.Background(), "yay")
			if want := "import \"yay\": cancelled\n\n" + tt.want; err == nil || err.Error() != want {
				t.Errorf("err = %v\nwant %s", err, want)
			}
			assertNoLocalTrace629(t, root)
			if recs := applogtest.Errors(t, root); len(recs) != tt.logged {
				t.Errorf("error log = %v, want %d records", recs, tt.logged)
			}
		})
	}
}

// TestImport629_WorkDirNotRemoved: a working directory that cannot be
// removed is named.
func TestImport629_WorkDirNotRemoved(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory modes")
	}
	root := t.TempDir()
	importing := filepath.Dir(workDir629(root))
	t.Cleanup(func() { _ = os.Chmod(importing, 0o750) }) //nolint:gosec // so TempDir can be removed
	client := mockAUROk()
	forge := forgeFunc629(func() error { return errors.Join(os.Chmod(importing, 0o500), errors.New("boom")) }) //nolint:gosec // read-only on purpose
	p := &provider{catalog: catalog.NewFilesystemCatalog(root), runner: &initRunner629{}, forge: forge, client: client}
	err := p.Import(context.Background(), "yay")
	if err == nil || !strings.HasSuffix(err.Error(), "Before retrying, remove the directory "+workDir629(root)+".") {
		t.Errorf("err = %v, want it to name the working directory", err)
	}
}

// forgeFunc629 is a Forge whose CreateRepository fails with the func's error.
type forgeFunc629 func() error

func (f forgeFunc629) CreateRepository(context.Context, string) (string, error) { return "", f() }
func (f forgeFunc629) ListRepositories(context.Context) ([]RemoteRepository, error) {
	return nil, f()
}
func (f forgeFunc629) DeleteRepository(context.Context, string) error { return nil }

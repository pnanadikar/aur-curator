package screens

import (
	"context"
	"errors"
	"fmt"
	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"os/exec"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
)

// metadataGit513 is a fakeGitProvider whose Metadata answers per package:
// an error from errs, else metas[pkg], else both remotes set.
type metadataGit513 struct {
	fakeGitProvider
	errs  map[domain.PackageName]error
	metas map[domain.PackageName]*git.RepositoryMetadata
	calls *int
}

func (g metadataGit513) Metadata(_ context.Context, pkg domain.PackageName) (*git.RepositoryMetadata, error) {
	if g.calls != nil {
		*g.calls++
	}
	if err, ok := g.errs[pkg]; ok {
		return nil, err
	}
	if meta, ok := g.metas[pkg]; ok {
		return meta, nil
	}
	return &git.RepositoryMetadata{OriginURL: "o", UpstreamURL: "u"}, nil
}

// errGitNotFound513 is the error ExecRunner returns when git is not on PATH.
var errGitNotFound513 = fmt.Errorf("git [branch --show-current]: %w", &exec.Error{Name: "git", Err: exec.ErrNotFound})

// load513 runs loadPackagesCmd over pkgs and returns its message and the
// error log's contents.
func load513(t *testing.T, ctx context.Context, g metadataGit513, pkgs ...domain.PackageName) (PackagesLoadedMsg, string) {
	t.Helper()
	root := openLog601(t) // callers are not parallel: the writer is global
	store := &fakeReviewStore{review: &domain.Review{ID: "r1", Status: domain.ReviewPending}}
	m := NewDashboardModel(deps.Dependencies{
		Git:     g,
		Catalog: &mockCatalog{pkgs: pkgs},
		Reviews: review.NewEngine(g, store, fakeAnalyzerManager{}, policy.NewEngine(domain.PolicyConfig{})),
		Config:  domain.WorkspaceConfig{RootPath: root},
	})
	msg, ok := m.loadPackagesCmd(ctx)().(PackagesLoadedMsg)
	if !ok {
		t.Fatal("loadPackagesCmd did not return a PackagesLoadedMsg")
	}
	// Errors and warnings: a skipped package is a warning (#607).
	return msg, applogtest.Text(applogtest.Main(t, root))
}

// TestLoadPackagesGitCannotStart513: git not starting ends the load with
// its own error, checked on the first package only, and logged once —
// not "no origin/upstream remotes found" per package (#513).
func TestLoadPackagesGitCannotStart513(t *testing.T) {
	// Not parallel: it opens the log writer, which is global (#601).
	calls := 0
	all := map[domain.PackageName]error{"a": errGitNotFound513, "b": errGitNotFound513}
	msg, logged := load513(t, context.Background(), metadataGit513{errs: all, calls: &calls}, "a", "b")

	if !errors.Is(msg.Err, exec.ErrNotFound) {
		t.Fatalf("Err = %v, want exec.ErrNotFound", msg.Err)
	}
	if len(msg.Packages) != 0 || len(msg.Skipped) != 0 {
		t.Errorf("Packages = %v, Skipped = %v, want both empty", msg.Packages, msg.Skipped)
	}
	if calls != 1 {
		t.Errorf("Metadata called %d times, want 1", calls)
	}
	if !strings.Contains(logged, "[catalog] package list not loaded ") || !strings.Contains(logged, " err="+errGitNotFound513.Error()) {
		t.Errorf("error log lacks the real error:\n%s", logged)
	}
	if n := strings.Count(logged, "\n"); n != 1 {
		t.Errorf("error log has %d lines, want 1:\n%s", n, logged)
	}
	if strings.Contains(logged, "no origin/upstream") {
		t.Errorf("error log blames the remotes:\n%s", logged)
	}
}

// TestLoadPackagesContextEnded513: a cancelled (or timed-out) load ends
// with that error instead of skipping every remaining package (#513).
func TestLoadPackagesContextEnded513(t *testing.T) {
	// Not parallel: it opens the log writer, which is global (#601).
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	interrupted := git.Interrupted(ctx, errors.New("signal: killed"))
	msg, logged := load513(t, ctx, metadataGit513{errs: map[domain.PackageName]error{"a": interrupted}}, "a", "b")

	if !errors.Is(msg.Err, context.Canceled) {
		t.Fatalf("Err = %v, want context.Canceled", msg.Err)
	}
	if len(msg.Skipped) != 0 {
		t.Errorf("Skipped = %v, want empty", msg.Skipped)
	}
	if !strings.Contains(logged, "package list not loaded") {
		t.Errorf("error log lacks the failed load:\n%s", logged)
	}
}

// TestLoadPackagesCatalogErrorLogged513: a catalog failure ends the load
// as before, and now also reaches the error log.
func TestLoadPackagesCatalogErrorLogged513(t *testing.T) {
	// Not parallel: it opens the log writer, which is global (#601).
	root := openLog601(t)
	m := NewDashboardModel(deps.Dependencies{
		Catalog: failingCatalog513{},
		Config:  domain.WorkspaceConfig{RootPath: root},
	})
	msg := m.loadPackagesCmd(context.Background())().(PackagesLoadedMsg)
	if msg.Err == nil {
		t.Fatal("Err = nil, want the catalog's error")
	}
	if logged := errorLog601(t, root); !strings.Contains(logged, "[catalog] package list not loaded cause=catalog: unreadable err=catalog: unreadable") {
		t.Errorf("error log = %q; want the catalog's error", logged)
	}
}

type failingCatalog513 struct{}

func (failingCatalog513) Packages(context.Context) ([]domain.PackageName, []catalog.Rejected, error) {
	return nil, nil, errors.New("catalog: unreadable")
}

func (failingCatalog513) RepositoryPath(domain.PackageName) (string, error) { return "", nil }

// gitExit returns git's error for a command that exited with code, as the
// runner wraps it: "git [args]: exit status <code>: <stderr>".
func gitExit(t *testing.T, args string, code int, stderr string) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("setup: %v", err)
	}
	return fmt.Errorf("git [%s]: %w: %s", args, exitErr, stderr)
}

// TestLoadPackagesSkipReasons513: a package with a missing remote is
// skipped with its real reason; one whose clone git cannot read is listed,
// its remote check logged (#404); the rest load.
func TestLoadPackagesSkipReasons513(t *testing.T) {
	// Not parallel: it opens the log writer, which is global (#601).
	noRemote := gitExit(t, "remote get-url upstream", 2, "error: No such remote 'upstream'")
	unreadable := gitExit(t, "branch --show-current", 128, "fatal: not a git repository")
	g := metadataGit513{
		errs:  map[domain.PackageName]error{"broken": noRemote, "unreadable": unreadable},
		metas: map[domain.PackageName]*git.RepositoryMetadata{"emptyurl": {OriginURL: "o"}, "nilmeta": nil},
	}
	msg, logged := load513(t, context.Background(), g, "good", "broken", "emptyurl", "nilmeta", "unreadable")

	if msg.Err != nil {
		t.Fatalf("Err = %v, want nil", msg.Err)
	}
	if fmt.Sprint(msg.Packages) != "[good unreadable]" {
		t.Errorf("Packages = %v, want [good unreadable]", msg.Packages)
	}
	if want := "[catalog] remotes not checked cause=exit status 128 err=" + unreadable.Error() + " pkg=unreadable"; !strings.Contains(logged, want) {
		t.Errorf("error log lacks %q:\n%s", want, logged)
	}
	if fmt.Sprint(msg.Skipped) != "[broken emptyurl nilmeta]" {
		t.Errorf("Skipped = %v, want [broken emptyurl nilmeta]", msg.Skipped)
	}
	for _, want := range []string{
		"WARN [catalog] package skipped pkg=broken reason=" + noRemote.Error(),
		"WARN [catalog] package skipped pkg=emptyurl reason=no origin/upstream remotes found",
		"WARN [catalog] package skipped pkg=nilmeta reason=no origin/upstream remotes found",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("error log lacks %q:\n%s", want, logged)
		}
	}
}

// TestDashboardSkippedState513: Skipped is kept from the last load, the
// empty body says packages were left out, and a clean load clears it.
func TestDashboardSkippedState513(t *testing.T) {
	t.Parallel()
	m := NewDashboardModel(deps.Dependencies{})

	m, _ = m.Update(PackagesLoadedMsg{Skipped: []domain.PackageName{"a", "b"}, TraceCtx: context.Background()})
	if fmt.Sprint(m.Skipped()) != "[a b]" {
		t.Errorf("Skipped() = %v, want [a b]", m.Skipped())
	}
	if got, want := m.View(), "No packages loaded: 2 left out (see the error log, menu 5).\n"; got != want {
		t.Errorf("View() = %q, want %q", got, want)
	}

	m, _ = m.Update(PackagesLoadedMsg{TraceCtx: context.Background()})
	if len(m.Skipped()) != 0 {
		t.Errorf("Skipped() after a clean load = %v, want empty", m.Skipped())
	}
	if got, want := m.View(), "No curated packages found.\n"; got != want {
		t.Errorf("View() = %q, want %q", got, want)
	}

	m, _ = m.Update(PackagesLoadedMsg{Err: errGitNotFound513, TraceCtx: context.Background()})
	if got := m.View(); !strings.Contains(got, "Error loading packages: "+errGitNotFound513.Error()) {
		t.Errorf("View() = %q, want the load error", got)
	}
}

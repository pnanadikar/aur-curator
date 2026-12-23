package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/store"
	jsonstore "github.com/pramod/aur-curator/internal/store/json"
)

// Tests for check 5 (#631), on real git repositories.

// world631 is a workspace with the package "yay", its bare repositories on
// the AUR and on Gitea, and Gitea's answer about them.
type world631 struct {
	t       *testing.T
	root    string
	clone   string
	aur     string
	origin  string
	tip     string // the AUR's newest commit
	reviews *jsonstore.ReviewStore
	p       git.Provider
	repos   []git.RemoteRepository
	err     error
}

func (w *world631) ListRepositories(context.Context) ([]git.RemoteRepository, error) {
	return w.repos, w.err
}

func (w *world631) git(dir string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world631) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func newWorld631(t *testing.T) *world631 {
	t.Helper()
	base := t.TempDir()
	w := &world631{t: t, root: filepath.Join(base, "ws"), aur: filepath.Join(base, "aur.git"), origin: filepath.Join(base, "gitea.git")}
	w.clone = filepath.Join(w.root, "yay")
	applogtest.Open(t, w.root, false)
	w.reviews = jsonstore.NewReviewStore(store.NewStorePaths(w.root))
	w.p = git.New(catalog.NewFilesystemCatalog(w.root), git.ExecRunner{}, nil)
	seed := filepath.Join(base, "seed")
	w.must(os.MkdirAll(seed, 0o750))
	w.git(base, "init", "-q", "--bare", "-b", "master", w.aur)
	w.git(base, "init", "-q", "--bare", "-b", "master", w.origin)
	w.git(seed, "init", "-q", "-b", "master")
	w.must(os.WriteFile(filepath.Join(seed, "PKGBUILD"), []byte("pkgver=1\n"), 0o600))
	w.git(seed, "add", ".")
	w.git(seed, "commit", "-q", "-m", "one")
	w.git(seed, "push", "-q", w.aur, "master")
	w.tip = w.git(seed, "rev-parse", "HEAD")
	return w
}

// imported makes the clone as Import does, with its first review, and
// Gitea's empty repository.
func (w *world631) imported() *world631 {
	w.t.Helper()
	w.git(w.root, "init", "-q", "-b", "master", w.clone)
	w.git(w.clone, "remote", "add", "upstream", w.aur)
	w.git(w.clone, "fetch", "-q", "upstream")
	w.git(w.clone, "commit", "-q", "--allow-empty", "-m", "Initial managed branch")
	w.git(w.clone, "remote", "add", "origin", w.origin)
	w.repos = []git.RemoteRepository{{Name: "yay", Empty: true}}
	w.review()
	return w
}

// review stores the review the app would create for the clone as it is.
func (w *world631) review() {
	w.t.Helper()
	d, err := w.p.Diff(context.Background(), "yay")
	w.must(err)
	w.must(w.reviews.Save("yay", &domain.Review{ID: "r", PackageName: "yay", Status: domain.ReviewApproved, BaseCommit: d.BaseCommit, UpstreamCommit: w.tip}))
}

func (w *world631) merged() *world631 {
	w.t.Helper()
	w.imported()
	w.must(w.p.Merge(context.Background(), "yay", w.tip))
	w.repos = []git.RemoteRepository{{Name: "yay"}}
	return w
}

func (w *world631) check() gitCheckResult {
	w.t.Helper()
	pkgs, _, err := catalog.NewFilesystemCatalog(w.root).Packages(context.Background())
	w.must(err)
	return gitChecker{root: w.root, paths: store.NewStorePaths(w.root), org: "aur", runner: git.ExecRunner{}, forge: w, reviews: w.reviews}.
		check(context.Background(), pkgs)
}

// TestCheck631 has one world for each row of check 5, and healthy ones.
func TestCheck631(t *testing.T) {
	push := func(w *world631) string { return "git -C " + w.clone + " push origin " + w.tip + ":refs/heads/master" }
	unpushed := func(w *world631) { // merged, its push lost: before #624
		w.imported()
		w.git(w.clone, "reset", "-q", "--hard", w.tip)
	}
	halfImported := func(w *world631) { // an Import stopped after "add origin": before #629
		w.git(w.root, "clone", "-q", w.aur, w.clone)
		w.git(w.clone, "remote", "rename", "origin", "upstream")
		w.git(w.clone, "remote", "add", "origin", w.origin)
		w.repos = []git.RemoteRepository{{Name: "yay", Empty: true}}
		w.review()
	}
	for _, tt := range []struct {
		name  string
		setup func(w *world631)
		want  func(w *world631) []string // one finding each
	}{
		{"imported", func(w *world631) { w.imported() }, nil},
		{"merged", func(w *world631) { w.merged() }, nil},
		{"merged, with the user's own commit", func(w *world631) {
			w.merged()
			w.git(w.clone, "commit", "-q", "--allow-empty", "-m", "mine")
		}, nil},
		{"merged, its review created again", func(w *world631) { w.merged(); w.review() }, nil},
		{"merged, not pushed", unpushed, func(w *world631) []string {
			return []string{`package "yay": merged, but its reviewed commit is not on Gitea; remedy: ` + push(w)}
		}},
		{"merged, not pushed, Gitea unknown", func(w *world631) { unpushed(w); w.err = errors.New("connection refused") }, func(w *world631) []string {
			return []string{"Gitea not checked: connection refused", `package "yay": merged, but its reviewed commit is not on Gitea; remedy: ` + push(w)}
		}},
		{"an interrupted import", halfImported, func(*world631) []string {
			return []string{`package "yay": merged, but its reviewed commit is not on Gitea, and its review showed no changes, so nobody has reviewed what is in master; remedy: remove it, then import and review it again (do not push it)`}
		}},
		{"an interrupted import, no repository", func(w *world631) { halfImported(w); w.repos = nil }, func(*world631) []string {
			return []string{`package "yay": no repository aur/yay on Gitea, and its review showed no changes, so nobody has reviewed what is in master; remedy: remove it, then import and review it again (do not push it)`}
		}},
		{"merged, repository deleted", func(w *world631) { w.merged(); w.repos = nil }, func(w *world631) []string {
			return []string{`package "yay": no repository aur/yay on Gitea; remedy: create an empty one of that name on Gitea, then ` + push(w)}
		}},
		{"merged, repository created again", func(w *world631) { w.merged(); w.repos[0].Empty = true }, func(w *world631) []string {
			return []string{`package "yay": merged, but its reviewed commit is not on Gitea; remedy: ` + push(w)}
		}},
		{"imported, no repository", func(w *world631) { w.imported(); w.repos = nil }, func(*world631) []string {
			return []string{`package "yay": no repository aur/yay on Gitea; remedy: create an empty one of that name on Gitea`}
		}},
		{"healthy, Gitea unknown", func(w *world631) { w.merged(); w.repos, w.err = nil, errors.New("connection refused") }, func(*world631) []string {
			return []string{"Gitea not checked: connection refused"}
		}},
		{"on another branch", func(w *world631) { w.merged(); w.git(w.clone, "switch", "-q", "-c", "mine") }, func(w *world631) []string {
			return []string{`package "yay": its clone is on branch mine, not master; remedy: git -C ` + w.clone + ` switch master`}
		}},
		{"detached", func(w *world631) { w.merged(); w.git(w.clone, "checkout", "-q", "--detach") }, func(w *world631) []string {
			return []string{`package "yay": its clone is on a checked-out commit, not master; remedy: git -C ` + w.clone + ` switch master`}
		}},
		{"no origin", func(w *world631) { w.merged(); w.git(w.clone, "remote", "remove", "origin") }, func(*world631) []string {
			return []string{`package "yay": its clone has no origin remote; remedy: remove it, then import it again`}
		}},
		{"no upstream, no master", func(w *world631) {
			w.imported()
			w.git(w.clone, "remote", "remove", "upstream")
			w.git(w.clone, "checkout", "-q", "--detach")
			w.git(w.clone, "branch", "-q", "-D", "master")
		}, func(*world631) []string {
			return []string{`package "yay": its clone has no upstream remote and no master branch; remedy: remove it, then import it again`}
		}},
		{"not a repository", func(w *world631) {
			w.must(os.MkdirAll(w.clone, 0o750))
			w.git(w.root, "init", "-q") // a repository above it must not be taken for it
			w.repos = []git.RemoteRepository{{Name: "yay"}}
		}, func(*world631) []string {
			return []string{`package "yay": its clone is not a git repository; remedy: remove it, then import it again`}
		}},
		{"a repository that is no package", func(w *world631) {
			w.merged()
			w.repos = append(w.repos, git.RemoteRepository{Name: "units", Empty: true})
		}, func(*world631) []string {
			return []string{"Gitea repository aur/units: no package here; remedy: delete it on Gitea if you do not need it (importing units fails until then)"}
		}},
		{"an unfinished removal", func(w *world631) {
			w.merged()
			w.must(os.MkdirAll(filepath.Join(w.root, ".aur-curator", "removing", "units"), 0o750))
			w.repos = append(w.repos, git.RemoteRepository{Name: "units"})
		}, func(*world631) []string {
			return []string{`package "units": an earlier remove did not finish; remedy: run remove units again`}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld631(t)
			tt.setup(w)
			var want []string
			if tt.want != nil {
				want = tt.want(w)
			}
			if got := w.check().findings; !reflect.DeepEqual(got, want) {
				t.Errorf("findings:\n got %q\nwant %q", got, want)
			}
		})
	}
}

// TestCheck631_PushRemedyWorks: the printed command, run as it is, ends the
// finding.
func TestCheck631_PushRemedyWorks(t *testing.T) {
	w := newWorld631(t).imported()
	w.git(w.clone, "reset", "-q", "--hard", w.tip)
	w.git(w.clone, "commit", "-q", "--allow-empty", "-m", "mine")
	f := w.check().findings
	if len(f) != 1 {
		t.Fatalf("findings = %q, want one", f)
	}
	_, cmd, _ := strings.Cut(f[0], "remedy: git ")
	w.git(w.root, strings.Fields(cmd)...)
	w.repos[0].Empty = false
	if f := w.check().findings; len(f) != 0 {
		t.Errorf("findings after the remedy = %q", f)
	}
	if got := w.git(w.origin, "rev-parse", "master"); got != w.tip {
		t.Errorf("Gitea's master = %s, want the reviewed commit %s, without the user's own", got, w.tip)
	}
}

// TestCheck631_InterruptedImportDeleted: what an Import left goes; what a
// Remove left stays.
func TestCheck631_InterruptedImportDeleted(t *testing.T) {
	w := newWorld631(t)
	importing, removing := filepath.Join(w.root, ".aur-curator", "importing", "a"), filepath.Join(w.root, ".aur-curator", "removing", "b")
	w.must(os.MkdirAll(filepath.Join(importing, ".git"), 0o750))
	w.must(os.MkdirAll(removing, 0o750))
	r := w.check()
	if _, err := os.Lstat(importing); !errors.Is(err, os.ErrNotExist) || r.importsDeleted != 1 {
		t.Errorf("importing/a: %v, deleted = %d; want it gone, 1", err, r.importsDeleted)
	}
	if _, err := os.Lstat(removing); err != nil || r.unfinished != 1 {
		t.Errorf("removing/b: %v, unfinished = %d; want it kept, 1", err, r.unfinished)
	}
	if act := applogtest.Activity(t, w.root); len(act) != 1 || act[0].Str("deleted") != "interrupted_import" {
		t.Errorf("activity = %v, want the one deletion", act)
	}
}

// TestCheck631_UnrecordedSuccess: a latest success that is not the last
// success is found; the ordinary cases are not.
func TestCheck631_UnrecordedSuccess(t *testing.T) {
	b := func(id string, st domain.BuildStatus) *domain.Build {
		return &domain.Build{ID: domain.BuildID(id), PackageName: "yay", Status: st}
	}
	for _, tt := range []struct {
		name         string
		latest, last *domain.Build
		found        bool
	}{
		{"never built", nil, nil, false},
		{"the last success", b("1", domain.BuildSuccess), b("1", domain.BuildSuccess), false},
		{"a failed rebuild", b("2", domain.BuildFailed), b("1", domain.BuildSuccess), false},
		{"stopped between the records", b("2", domain.BuildSuccess), b("1", domain.BuildSuccess), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bs := jsonstore.NewBuildStore(store.NewStorePaths(t.TempDir()))
			if tt.latest != nil {
				if err := errors.Join(bs.Save("yay", tt.latest), bs.SaveLastSuccess("yay", tt.last)); err != nil {
					t.Fatal(err)
				}
			}
			if f := unrecordedSuccess(bs, "yay"); (f != "") != tt.found {
				t.Errorf("finding = %q, want one: %v", f, tt.found)
			}
		})
	}
}

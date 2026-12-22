package git

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// mergeFixture624 is an imported package as Import leaves it: upstream
// cloned and renamed, origin an empty bare repository, master Import's
// empty placeholder. upstream has two commits, c1 then c2.
type mergeFixture624 struct {
	pkg, origin, missing string
	c1, c2               string
	p                    *provider
}

func newMergeFixture624(t *testing.T) mergeFixture624 {
	t.Helper()
	requireGit(t)
	root := t.TempDir()
	upstream := filepath.Join(root, "upstream.git")
	seed := filepath.Join(root, "seed")
	f := mergeFixture624{
		pkg:     filepath.Join(root, "pkg"),
		origin:  filepath.Join(root, "origin.git"),
		missing: filepath.Join(root, "missing.git"),
	}

	runGit(t, root, "init", "--bare", upstream)
	runGit(t, root, "init", "--bare", f.origin)
	mustMkdir(t, seed)
	runGit(t, seed, "init", "-b", "master")
	for i, v := range []string{"1.0", "1.1"} {
		writeFile(t, filepath.Join(seed, "PKGBUILD"), "pkgver="+v+"\n")
		runGit(t, seed, "add", "PKGBUILD")
		runGit(t, seed, "commit", "-m", "upstream "+v)
		head := strings.TrimSpace(runGit(t, seed, "rev-parse", "HEAD"))
		if i == 0 {
			f.c1 = head
		} else {
			f.c2 = head
		}
	}
	runGit(t, seed, "push", upstream, "master")

	// Import's steps (import.go).
	runGit(t, root, "clone", upstream, f.pkg)
	runGit(t, f.pkg, "remote", "rename", "origin", "upstream")
	runGit(t, f.pkg, "remote", "add", "origin", f.origin)
	runGit(t, f.pkg, "checkout", "--detach")
	runGit(t, f.pkg, "branch", "-D", "master")
	runGit(t, f.pkg, "switch", "--orphan", "master")
	runGit(t, f.pkg, "rm", "-rf", "--ignore-unmatch", ".")
	runGit(t, f.pkg, "clean", "-fdx")
	runGit(t, f.pkg, "commit", "--allow-empty", "-m", "Initial managed branch")

	f.p = &provider{runner: ExecRunner{}, catalog: &fakeCatalog{repoPath: f.pkg}, client: http.DefaultClient}
	return f
}

// originURL points origin at the bare repository, or at one that does
// not exist, so a push fails.
func (f mergeFixture624) originURL(t *testing.T, reachable bool) {
	t.Helper()
	url := f.missing
	if reachable {
		url = f.origin
	}
	runGit(t, f.pkg, "remote", "set-url", "origin", url)
}

func (f mergeFixture624) merge(commit string) error {
	return f.p.Merge(context.Background(), domain.PackageName("yay"), commit)
}

// master is local master's commit subject: "Initial managed branch"
// for the placeholder, "upstream 1.0" or "upstream 1.1" after a merge.
func (f mergeFixture624) master(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, f.pkg, "log", "-1", "--format=%s", "master"))
}

// originMaster is origin's master, "" when origin has none.
func (f mergeFixture624) originMaster(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, f.origin, "for-each-ref", "--format=%(objectname)", "refs/heads/master"))
}

// TestMergePushesBeforeMovingMaster624 is #624 with real git: a failed
// push leaves master and origin as they were, so Merge again finishes;
// and origin already at the reviewed commit (a push whose local step was
// lost) is finished by the next Merge.
func TestMergePushesBeforeMovingMaster624(t *testing.T) {
	f := newMergeFixture624(t)

	// First merge, origin unreachable: nothing changes.
	f.originURL(t, false)
	err := f.merge(f.c1)
	if err == nil {
		t.Fatal("first merge with origin unreachable: no error")
	}
	var lu *LocalUpdateError
	if errors.As(err, &lu) {
		t.Fatalf("a failed push reported as a failed local step: %v", err)
	}
	if got := f.master(t); got != "Initial managed branch" {
		t.Fatalf("after a failed first push, master is %q, want the placeholder", got)
	}
	if got := f.originMaster(t); got != "" {
		t.Fatalf("after a failed first push, origin has master %s", got)
	}

	// Merge again: done.
	f.originURL(t, true)
	if err := f.merge(f.c1); err != nil {
		t.Fatalf("first merge, origin back: %v", err)
	}
	if got := f.master(t); got != "upstream 1.0" {
		t.Fatalf("after the first merge, master is %q", got)
	}
	if got := f.originMaster(t); got != f.c1 {
		t.Fatalf("after the first merge, origin's master is %q, want %s", got, f.c1)
	}

	// Later merge, origin unreachable: nothing changes.
	f.originURL(t, false)
	if err := f.merge(f.c2); err == nil {
		t.Fatal("later merge with origin unreachable: no error")
	}
	if got := f.master(t); got != "upstream 1.0" {
		t.Fatalf("after a failed later push, master is %q, want upstream 1.0", got)
	}

	// origin already at c2 (its push succeeded, master never moved):
	// Merge again pushes nothing and moves master.
	f.originURL(t, true)
	runGit(t, f.pkg, "push", "origin", f.c2+":refs/heads/master")
	if err := f.merge(f.c2); err != nil {
		t.Fatalf("later merge with origin ahead: %v", err)
	}
	if got := f.master(t); got != "upstream 1.1" {
		t.Fatalf("after the later merge, master is %q", got)
	}
	if got := f.originMaster(t); got != f.c2 {
		t.Fatalf("after the later merge, origin's master is %q, want %s", got, f.c2)
	}
}

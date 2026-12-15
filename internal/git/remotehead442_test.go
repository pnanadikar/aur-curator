package git

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
)

// UpstreamHead asks the AUR remote for its master without fetching: the
// fixture's upstream has a commit the package repository has not fetched
// (#442).
func TestUpstreamHeadAsksTheRemoteWithoutFetching442(t *testing.T) {
	requireGit(t)
	workspace, pkgName, upstreamHead := createGitFixture(t)
	pkgDir := filepath.Join(workspace, pkgName)
	refsBefore := runGit(t, pkgDir, "for-each-ref")

	p := &provider{runner: ExecRunner{}, catalog: &fakeCatalog{repoPath: pkgDir}, client: http.DefaultClient}
	got, err := p.UpstreamHead(context.Background(), domain.PackageName(pkgName))
	if err != nil {
		t.Fatal(err)
	}
	if got != upstreamHead {
		t.Fatalf("UpstreamHead = %q, want the remote's master %q", got, upstreamHead)
	}
	if refsAfter := runGit(t, pkgDir, "for-each-ref"); refsAfter != refsBefore {
		t.Fatalf("UpstreamHead changed local refs:\nbefore\n%s\nafter\n%s", refsBefore, refsAfter)
	}
}

// A remote with no master (a name the AUR never had answers as an empty
// repository) is ErrNoUpstreamMaster, not an empty commit.
func TestUpstreamHeadEmptyRemote442(t *testing.T) {
	requireGit(t)
	root := t.TempDir()
	empty := filepath.Join(root, "empty.git")
	pkgDir := filepath.Join(root, "pkg")
	runGit(t, root, "init", "--bare", empty)
	runGit(t, root, "init", pkgDir)
	runGit(t, pkgDir, "remote", "add", "upstream", empty)

	p := &provider{runner: ExecRunner{}, catalog: &fakeCatalog{repoPath: pkgDir}, client: http.DefaultClient}
	got, err := p.UpstreamHead(context.Background(), "pkg")
	if !errors.Is(err, ErrNoUpstreamMaster) || got != "" {
		t.Fatalf("UpstreamHead = %q, %v; want ErrNoUpstreamMaster", got, err)
	}
}

// The answer is parsed by ref: other lines are ignored, and only
// refs/heads/master is asked for.
func TestUpstreamHeadParsesTheMasterLine442(t *testing.T) {
	r := &fakeRunner{output: "1111111111111111111111111111111111111111\trefs/heads/mastery\n" +
		"2222222222222222222222222222222222222222\trefs/heads/master\n"}
	p := &provider{runner: r, catalog: &fakeCatalog{repoPath: "/ws/yay"}}
	got, err := p.UpstreamHead(context.Background(), "yay")
	if err != nil || got != strings.Repeat("2", 40) {
		t.Fatalf("UpstreamHead = %q, %v", got, err)
	}
	want := []string{"ls-remote", "upstream", "refs/heads/master"}
	if len(r.calls) != 1 || r.calls[0].Dir != "/ws/yay" || !slices.Equal(r.calls[0].Args, want) {
		t.Fatalf("calls %+v, want one in /ws/yay with %v", r.calls, want)
	}
}

// A failed ls-remote is returned, never an empty commit.
func TestUpstreamHeadRunnerError442(t *testing.T) {
	boom := errors.New("could not resolve host")
	p := &provider{runner: &fakeRunner{err: boom}, catalog: &fakeCatalog{repoPath: "/ws/yay"}}
	if got, err := p.UpstreamHead(context.Background(), "yay"); !errors.Is(err, boom) || got != "" {
		t.Fatalf("UpstreamHead = %q, %v; want the runner's error", got, err)
	}
}

// A deadline stops ls-remote and says it timed out: the remote here is
// a command that never answers.
func TestUpstreamHeadTimesOut442(t *testing.T) {
	requireGit(t)
	root := t.TempDir()
	pkgDir := filepath.Join(root, "pkg")
	runGit(t, root, "init", pkgDir)
	runGit(t, pkgDir, "remote", "add", "upstream", "ext::sleep 30")
	runGit(t, pkgDir, "config", "protocol.ext.allow", "always")

	p := &provider{runner: ExecRunner{}, catalog: &fakeCatalog{repoPath: pkgDir}, client: http.DefaultClient}
	ctx, cancel := WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := p.UpstreamHead(ctx, "pkg")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "timed out after 200ms") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v: the remote was not stopped", d)
	}
}

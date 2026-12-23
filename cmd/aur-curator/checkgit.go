package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/trace"
)

// repositoryLister is the part of git.Forge check 5 uses.
type repositoryLister interface {
	ListRepositories(ctx context.Context) ([]git.RemoteRepository, error)
}

// reviewGetter is the part of domain.ReviewStore check 5 uses.
type reviewGetter interface {
	Get(name domain.PackageName) (*domain.Review, error)
}

// gitChecker is check 5 (workflow.md § Check (Consistency), #631): the
// clones and the Gitea organization against the curated packages. It
// deletes only what an interrupted Import left; everything else it reports.
type gitChecker struct {
	root    string // the workspace
	paths   *store.StorePaths
	org     string
	runner  git.Runner
	forge   repositoryLister
	reviews reviewGetter
}

// gitCheckResult is what check 5 found, one counter per summary line.
type gitCheckResult struct {
	importsDeleted int
	unfinished     int // removals
	clones         int
	notOnGitea     int
	noPackage      int
	findings       []string
}

func (c gitChecker) check(ctx context.Context, pkgs []domain.PackageName) gitCheckResult {
	var r gitCheckResult
	c.deleteImports(ctx, &r)
	removing := c.unfinishedRemovals(ctx, &r)

	remote, err := c.listRemote(ctx)
	if err != nil {
		trace.Log(ctx, "check", "kind", "gitea", "status", "not_checked")
		r.findings = append(r.findings, fmt.Sprintf("Gitea not checked: %v", err))
	}
	for _, pkg := range pkgs {
		c.checkPackage(trace.WithPackage(ctx, pkg), pkg, remote, &r)
	}

	known := make(map[string]bool, len(pkgs))
	for _, pkg := range pkgs {
		known[string(pkg)] = true
	}
	for _, repo := range remote.repos {
		if known[repo.Name] || removing[repo.Name] {
			continue // one being removed has its own finding
		}
		r.noPackage++
		trace.Log(ctx, "check", "kind", "gitea_no_package", "name", repo.Name, "empty", repo.Empty)
		r.findings = append(r.findings, fmt.Sprintf("Gitea repository %s/%s: no package here; remedy: delete it on Gitea if you do not need it (importing %s fails until then)", c.org, repo.Name, repo.Name))
	}
	return r
}

// remoteList is Gitea's list. known is false when it could not be read.
type remoteList struct {
	known  bool
	repos  []git.RemoteRepository
	byName map[string]git.RemoteRepository
}

func (c gitChecker) listRemote(ctx context.Context) (remoteList, error) {
	gctx, cancel := git.GitTimeoutCtx(ctx)
	defer cancel()
	repos, err := c.forge.ListRepositories(gctx)
	if err != nil {
		return remoteList{}, err
	}
	l := remoteList{known: true, repos: repos, byName: make(map[string]git.RemoteRepository, len(repos))}
	for _, r := range repos {
		l.byName[r.Name] = r
	}
	return l, nil
}

// checkPackage checks one package's clone, and that Gitea has its
// repository and the commit it was merged at.
func (c gitChecker) checkPackage(ctx context.Context, pkg domain.PackageName, remote remoteList, r *gitCheckResult) {
	dir := filepath.Join(c.root, string(pkg))
	clone := func(kind, text string) {
		r.clones++
		trace.Log(ctx, "check", "kind", "clone", "status", kind, "path", dir)
		r.findings = append(r.findings, fmt.Sprintf("package %q: %s", pkg, text))
	}

	// Without a readable review nothing is known to be merged; check 1
	// reports that.
	reviewed, shown := "", false
	if review, err := c.reviews.Get(pkg); err == nil && review != nil {
		reviewed = review.UpstreamCommit
		// The range starts at the reviewed commit when master already had it
		// as the review was created: the review showed nothing.
		shown = review.BaseCommit != review.UpstreamCommit
	}
	s, err := git.ReadCloneState(ctx, c.runner, dir, reviewed)
	if err != nil {
		clone("unreadable", fmt.Sprintf("its clone could not be read, clone and Gitea checks skipped: %s", sweepErrText(err)))
		return
	}
	if missing := missingParts(s); missing != "" {
		clone("incomplete", fmt.Sprintf("its clone %s; remedy: remove it, then import it again", missing))
		return
	}
	if s.Branch != "master" {
		on := "on a checked-out commit"
		if s.Branch != "" {
			on = "on branch " + s.Branch
		}
		clone("not_on_master", fmt.Sprintf("its clone is %s, not master; remedy: git -C %s switch master", on, dir))
	}

	repo, exists := remote.byName[string(pkg)]
	repoMissing := remote.known && !exists
	onGitea := s.Pushed && !repoMissing && !repo.Empty
	if !repoMissing && (!s.Merged || onGitea) {
		return
	}

	// What is wrong, then what to do about it.
	what := "merged, but its reviewed commit is not on Gitea"
	var remedy []string
	if repoMissing {
		what = fmt.Sprintf("no repository %s/%s on Gitea", c.org, pkg)
		remedy = append(remedy, "create an empty one of that name on Gitea")
	}
	switch {
	case s.Merged && !shown:
		what += ", and its review showed no changes, so nobody has reviewed what is in master"
		remedy = []string{"remove it, then import and review it again (do not push it)"}
	case s.Merged:
		remedy = append(remedy, fmt.Sprintf("git -C %s push origin %s:refs/heads/master", dir, reviewed))
	}
	r.notOnGitea++
	trace.Log(ctx, "check", "kind", "not_on_gitea", "commit", reviewed, "merged", s.Merged, "repository", exists, "shown", shown)
	r.findings = append(r.findings, fmt.Sprintf("package %q: %s; remedy: %s", pkg, what, strings.Join(remedy, ", then ")))
}

// missingParts says what an unusable clone lacks, or "".
func missingParts(s git.CloneState) string {
	if !s.IsRepository {
		return "is not a git repository"
	}
	var parts []string
	if !s.HasUpstream {
		parts = append(parts, "no upstream remote")
	}
	if !s.HasOrigin {
		parts = append(parts, "no origin remote")
	}
	if !s.HasMaster {
		parts = append(parts, "no master branch")
	}
	if len(parts) == 0 {
		return ""
	}
	return "has " + strings.Join(parts, " and ")
}

// deleteImports deletes what interrupted Imports left (#629). check holds
// the workspace lock, so none is running.
func (c gitChecker) deleteImports(ctx context.Context, r *gitCheckResult) {
	for _, name := range c.list(ctx, c.paths.ImportingRoot(), r) {
		path := filepath.Join(c.paths.ImportingRoot(), name)
		if err := os.RemoveAll(path); err != nil {
			trace.Log(ctx, "check", "kind", "interrupted_import", "path", path, "status", "failed")
			r.findings = append(r.findings, fmt.Sprintf("interrupted import of %q: could not delete what it left: %v", name, err))
			continue
		}
		r.importsDeleted++
		aurlog.Log(ctx, "check", name, "deleted", "interrupted_import", "path", path) // #609
		fmt.Fprintf(os.Stderr, "check 5: removed what an interrupted import of %q left\n", name)
	}
}

// unfinishedRemovals reports the removals that did not finish (#630), and
// returns their names.
func (c gitChecker) unfinishedRemovals(ctx context.Context, r *gitCheckResult) map[string]bool {
	names := make(map[string]bool)
	for _, name := range c.list(ctx, c.paths.RemovingRoot(), r) {
		names[name] = true
		r.unfinished++
		trace.Log(ctx, "check", "kind", "unfinished_removal", "name", name)
		r.findings = append(r.findings, fmt.Sprintf("package %q: an earlier remove did not finish; remedy: run remove %s again", name, name))
	}
	return names
}

// list returns the names in dir, which need not exist.
func (c gitChecker) list(ctx context.Context, dir string, r *gitCheckResult) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			trace.Log(ctx, "check", "kind", "read_dir", "path", dir, "status", "failed")
			r.findings = append(r.findings, fmt.Sprintf("directory not checked: %v", err))
		}
		return nil
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

// unrecordedSuccess returns a finding when pkg's latest build succeeded but
// is not its last success: aur-curator stopped between saving the two
// records (#627 F4). It cannot be confirmed or published. Records that
// cannot be read are check 1's and check 2's findings.
func unrecordedSuccess(bs domain.BuildStore, pkg domain.PackageName) string {
	latest, err := bs.Get(pkg)
	if err != nil || latest == nil || latest.Status != domain.BuildSuccess {
		return ""
	}
	ls, err := bs.GetLastSuccess(pkg)
	if err != nil || ls == nil || ls.ID == latest.ID {
		return ""
	}
	return fmt.Sprintf("package %q: its latest build succeeded but was not recorded as its last success; remedy: build it again", pkg)
}

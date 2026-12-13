package pkgstate

import (
	"context"
	"sync"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// fakeReviews is a ReviewStore whose writes panic: Load only reads (#547).
type fakeReviews struct {
	review *domain.Review
	err    error
}

func (f *fakeReviews) Get(domain.PackageName) (*domain.Review, error) {
	return f.review, f.err
}

func (f *fakeReviews) Save(domain.PackageName, *domain.Review) error {
	panic("Load saved a review")
}

func (f *fakeReviews) Delete(domain.PackageName) error {
	panic("Load deleted a review")
}

// fakeBuilds is a BuildStore whose writes panic.
type fakeBuilds struct {
	latest, lastSuccess       *domain.Build
	latestErr, lastSuccessErr error
}

func (f *fakeBuilds) Get(domain.PackageName) (*domain.Build, error) {
	return f.latest, f.latestErr
}

func (f *fakeBuilds) GetLastSuccess(domain.PackageName) (*domain.Build, error) {
	return f.lastSuccess, f.lastSuccessErr
}

func (f *fakeBuilds) Save(domain.PackageName, *domain.Build) error {
	panic("Load saved a build")
}

func (f *fakeBuilds) SaveLastSuccess(domain.PackageName, *domain.Build) error {
	panic("Load saved a last success")
}

func (f *fakeBuilds) ReadBuildLog(domain.BuildID, string) (string, error) {
	panic("Load read a build log")
}

func (f *fakeBuilds) Delete(domain.PackageName) error {
	panic("Load deleted a build")
}

// fakeGit implements the reads Load uses. Every other git.Provider method
// is the embedded nil interface's, so calling one panics.
type fakeGit struct {
	git.Provider

	merged        bool
	mergedErr     error
	head          string
	headErr       error
	behind        int
	behindErr     error
	local         int
	localErr      error
	files         map[string]string // commit → PKGBUILD
	fileErr       map[string]error  // commit → error
	mergedChecked string            // the commit IsMerged was asked about

	mu        sync.Mutex
	calls     []string
	noTimeout []string // reads whose context had no deadline
}

func (f *fakeGit) record(ctx context.Context, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	if _, ok := ctx.Deadline(); !ok {
		f.noTimeout = append(f.noTimeout, name)
	}
}

func (f *fakeGit) IsMerged(ctx context.Context, _ domain.PackageName, commit string) (bool, error) {
	f.record(ctx, "IsMerged")
	f.mergedChecked = commit
	return f.merged, f.mergedErr
}

func (f *fakeGit) LocalHeadCommit(ctx context.Context, _ domain.PackageName) (string, error) {
	f.record(ctx, "LocalHeadCommit")
	return f.head, f.headErr
}

func (f *fakeGit) CommitsBehind(ctx context.Context, _ domain.PackageName) (int, error) {
	f.record(ctx, "CommitsBehind")
	return f.behind, f.behindErr
}

func (f *fakeGit) LocalOnlyCommits(ctx context.Context, _ domain.PackageName) (int, error) {
	f.record(ctx, "LocalOnlyCommits")
	return f.local, f.localErr
}

func (f *fakeGit) FileAtCommit(ctx context.Context, _ domain.PackageName, commit, _ string) (string, error) {
	f.record(ctx, "FileAtCommit "+commit)
	if err := f.fileErr[commit]; err != nil {
		return "", err
	}
	return f.files[commit], nil
}

// pkgbuild is a PKGBUILD with a readable version.
func pkgbuild(ver, rel string) string {
	return "pkgname=yay\npkgver=" + ver + "\npkgrel=" + rel + "\n"
}

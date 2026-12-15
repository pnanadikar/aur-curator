package aurinfo

import (
	"context"
	"errors"
	"fmt"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// Why there is no reviewed commit to compare (VersionPair.ReviewErr), or
// why a local version is unknown (Local.VersionErr). A resolver returns
// one of these, or the error from reading the review or the PKGBUILD,
// wrapped.
var (
	// ErrNoReview: the package has no review, so there is no reviewed
	// commit.
	ErrNoReview = errors.New("no review record")
	// ErrNoUpstreamCommit: the review does not name the commit it covers.
	ErrNoUpstreamCommit = errors.New("review has no upstream commit")
	// ErrVersionNotReadable: the PKGBUILD was read, but its version cannot
	// be taken from it — a missing pkgver or pkgrel, or a computed epoch,
	// pkgver or pkgrel (ExtractFullVersion). The version is then shown as
	// unknown; the package is still checked (workflow.md § Local Version,
	// #442).
	ErrVersionNotReadable = errors.New("version cannot be read from the PKGBUILD (pkgver/pkgrel missing, or epoch/pkgver/pkgrel computed)")
)

// Local is what the check knows locally about a package: the commit its
// current review covers, compared with the AUR's (#442), and the version
// at that commit, shown only.
type Local struct {
	// Commit is Review.UpstreamCommit.
	Commit string
	// Version is the version string at Commit, "" when VersionErr is set.
	Version string
	// VersionErr says why Version is unknown (#402).
	VersionErr error
}

// LocalResolver resolves a package's Local. Implementations must read
// git-committed content — never a working-tree disk read — per
// workflow.md § Local Version — Git-Committed, Not Working Tree, since
// Build (internal/build/engine.go) clones and builds only from a resolved
// commit, never the working tree.
//
// A non-nil error means there is no reviewed commit to compare and says
// why; Local is then zero. An unknown version is not an error: it is
// Local.VersionErr.
type LocalResolver func(ctx context.Context, pkg domain.PackageName) (Local, error)

// NewGitLocalResolver returns a LocalResolver that reads the package's
// current review for its commit (Review.UpstreamCommit), whatever the
// review's state — Pending, Approved, Rejected, or Approved and merged —
// and the PKGBUILD's version at that commit (workflow.md § Local Version,
// #426). Local master is never read: what is left to do with the reviewed
// commit is the lifecycle state's business, not the check's.
//
// The error is ErrNoReview when the package has no review, the read error
// when the review cannot be read, and ErrNoUpstreamCommit when it names no
// commit. The version read (VersionAt) runs under its own git.GitTimeout,
// so a caller with no deadline of its own (update, #417) cannot hang on
// it.
func NewGitLocalResolver(provider git.Provider, reviewDB domain.ReviewStore) LocalResolver {
	return func(ctx context.Context, pkg domain.PackageName) (Local, error) {
		review, err := reviewDB.Get(pkg)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return Local{}, ErrNoReview
		case err != nil:
			return Local{}, fmt.Errorf("read review: %w", err)
		case review.UpstreamCommit == "":
			return Local{}, ErrNoUpstreamCommit
		}

		ver, verErr := VersionAt(ctx, provider, pkg, review.UpstreamCommit)
		return Local{Commit: review.UpstreamCommit, Version: ver, VersionErr: verErr}, nil
	}
}

// VersionAt returns the version ("[epoch:]pkgver-pkgrel",
// ExtractFullVersion) of the PKGBUILD at commit. The git read runs under
// its own git.GitTimeout. The error is the wrapped git error when the read
// fails, or ErrVersionNotReadable when the PKGBUILD computes or lacks the
// version; version is then "".
//
// The local version for the AUR check is VersionAt the reviewed commit
// (NewGitLocalResolver). The Dashboard's State column also uses it,
// for display only (tui-dashboard-wireframe.md § State, #428).
func VersionAt(ctx context.Context, provider git.Provider, pkg domain.PackageName, commit string) (string, error) {
	gitCtx, cancel := git.GitTimeoutCtx(ctx)
	defer cancel()
	content, err := provider.FileAtCommit(gitCtx, pkg, commit, "PKGBUILD")
	if err != nil {
		return "", fmt.Errorf("read PKGBUILD at %s: %w", shortCommit(commit), err)
	}
	ver, unknown := ExtractFullVersion(content)
	if unknown {
		return "", ErrVersionNotReadable
	}
	return ver, nil
}

// shortCommit abbreviates a commit hash for messages.
func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

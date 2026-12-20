// Package pkgstate decides, in one place, what a package's lifecycle state
// is and which actions it offers (#404). Every screen asks it, so a screen's
// rows and its keys cannot disagree.
//
// It has three pieces, each feeding the next:
//
//   - Load reads everything the screens need about one package into a
//     Snapshot, each read with its error beside its value. It is the only
//     part that does I/O, and it only reads (#547).
//   - Snapshot.State derives the lifecycle state with lifecycle.DeriveState,
//     or reports it unknown when a read the derivation uses failed.
//   - Actions and ReviewActions turn a snapshot, or a review, into each
//     action's availability: workflow.md § State Transitions and Action
//     Availability written as code.
//
// A failed read is never a fact: it is never turned into "no review", "not
// merged" or "no build". UI wording stays in the UI: Reason and Read are
// codes, which the screens turn into text.
//
// See developer-guide.md § Package Snapshots and Action Availability.
package pkgstate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/trace"
)

// ErrNotConfigured is the error of a read whose source is nil in Sources.
// Like any failed read, it is never taken to mean "nothing there".
var ErrNotConfigured = errors.New("not configured")

// Sources is what Load reads from: the stores and git provider of
// deps.Dependencies (ReviewDB, BuildDB, Git). Load calls only their read
// methods.
type Sources struct {
	Reviews domain.ReviewStore
	Builds  domain.BuildStore
	Git     git.Provider
}

// Read names one of the reads a Snapshot is made of. ReadNone is the zero
// value: no read.
type Read int

// The reads, in the order Load does them.
const (
	ReadNone Read = iota
	ReadReview
	ReadMerge
	ReadHead
	ReadLastSuccess
	ReadLatest
	ReadVersions
	ReadCommitsBehind
	ReadLocalCommits
)

// String names the read for logs and traces. The screens' wording is in
// screens/actiontext.go.
func (r Read) String() string {
	switch r {
	case ReadReview:
		return "review"
	case ReadMerge:
		return "merge state"
	case ReadHead:
		return "master HEAD"
	case ReadLastSuccess:
		return "last successful build"
	case ReadLatest:
		return "latest build"
	case ReadVersions:
		return "versions"
	case ReadCommitsBehind:
		return "commits behind"
	case ReadLocalCommits:
		return "local commits"
	default:
		return "none"
	}
}

// Versions are the versions the Dashboard's State column shows (#428,
// tui-dashboard-wireframe.md § State). They are display only: they decide
// no state and no action.
type Versions struct {
	Base     string // at the review's base commit
	Reviewed string // at the review's reviewed commit (UpstreamCommit)
	Head     string // at local master HEAD

	// FirstReview: the review has no base commit, so Base is "" by
	// design, not because its read failed.
	FirstReview bool
}

// Snapshot is everything the screens need about one package, read in one
// load. Each read's error sits beside its value; when the error is
// non-nil, the value is meaningless. Not found (no review, no build yet)
// is a value (nil), not an error.
//
// The reads that need the review (the merge check, the versions) are
// skipped, leaving zero values and no error, when there is no review or it
// could not be read; State is then decided by the review alone. The merge
// check is also skipped when the review names no reviewed commit, which
// counts as not merged, as before #404.
type Snapshot struct {
	Pkg domain.PackageName

	Review    *domain.Review // nil: no review
	ReviewErr error

	IsMerged bool // the review's reviewed commit is in master
	MergeErr error

	Head    string // local master HEAD
	HeadErr error

	LastSuccess    *domain.Build // nil: no successful build
	LastSuccessErr error

	Latest    *domain.Build // the latest build attempt; nil: none
	LatestErr error

	Versions    Versions
	VersionsErr error // every failed version read, joined

	CommitsBehind    int
	CommitsBehindErr error

	LocalCommits    int // commits on master not on upstream
	LocalCommitsErr error
}

// Failure is one failed read of a Snapshot.
type Failure struct {
	Read Read
	Err  error
}

// Failures lists the snapshot's failed reads in read order; nil when every
// read succeeded.
func (s Snapshot) Failures() []Failure {
	var out []Failure
	for _, f := range []Failure{
		{ReadReview, s.ReviewErr},
		{ReadMerge, s.MergeErr},
		{ReadHead, s.HeadErr},
		{ReadLastSuccess, s.LastSuccessErr},
		{ReadLatest, s.LatestErr},
		{ReadVersions, s.VersionsErr},
		{ReadCommitsBehind, s.CommitsBehindErr},
		{ReadLocalCommits, s.LocalCommitsErr},
	} {
		if f.Err != nil {
			out = append(out, f)
		}
	}
	return out
}

// Load reads one package's snapshot: the review, the merge check, master
// HEAD, the last success, the latest attempt, the State versions, commits
// behind and local commits, in that order. Each git read runs under its
// own git.GitTimeout. Load only reads: it never creates or changes
// anything (#547).
//
// Every failed read is traced, and the load's failures are written to the
// error log in one entry, so a package that keeps failing adds one line
// per load. Load never fails as a whole: every field is a value or an
// error.
//
// Load runs in a tea.Cmd. It uses only its arguments, never a screen's
// model (developer-guide.md § Generations).
func Load(ctx context.Context, src Sources, pkg domain.PackageName) Snapshot {
	s := Snapshot{Pkg: pkg}

	s.Review, s.ReviewErr = readReview(src, pkg)
	if s.Review != nil && s.Review.UpstreamCommit != "" {
		s.IsMerged, s.MergeErr = gitRead(ctx, src.Git, func(ctx context.Context, g git.Provider) (bool, error) {
			return g.IsMerged(ctx, pkg, s.Review.UpstreamCommit)
		})
	}
	s.Head, s.HeadErr = gitRead(ctx, src.Git, func(ctx context.Context, g git.Provider) (string, error) {
		return g.LocalHeadCommit(ctx, pkg)
	})
	s.LastSuccess, s.LastSuccessErr = readBuild(src.Builds, pkg, domain.BuildStore.GetLastSuccess)
	s.Latest, s.LatestErr = readBuild(src.Builds, pkg, domain.BuildStore.Get)
	s.Versions, s.VersionsErr = readVersions(ctx, src.Git, s)
	s.CommitsBehind, s.CommitsBehindErr = gitRead(ctx, src.Git, func(ctx context.Context, g git.Provider) (int, error) {
		return g.CommitsBehind(ctx, pkg)
	})
	s.LocalCommits, s.LocalCommitsErr = gitRead(ctx, src.Git, func(ctx context.Context, g git.Provider) (int, error) {
		return g.LocalOnlyCommits(ctx, pkg)
	})

	traceFailures(ctx, s)
	return s
}

// readReview reads the stored review; not found is no review, not an
// error.
func readReview(src Sources, pkg domain.PackageName) (*domain.Review, error) {
	if src.Reviews == nil {
		return nil, fmt.Errorf("review store: %w", ErrNotConfigured)
	}
	r, err := src.Reviews.Get(pkg)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

// readBuild reads a build record with get; not found is no build, not an
// error.
func readBuild(bs domain.BuildStore, pkg domain.PackageName, get func(domain.BuildStore, domain.PackageName) (*domain.Build, error)) (*domain.Build, error) {
	if bs == nil {
		return nil, fmt.Errorf("build store: %w", ErrNotConfigured)
	}
	b, err := get(bs, pkg)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// gitRead runs one git read under its own git.GitTimeout.
func gitRead[T any](ctx context.Context, g git.Provider, read func(context.Context, git.Provider) (T, error)) (T, error) {
	var zero T
	if g == nil {
		return zero, fmt.Errorf("git: %w", ErrNotConfigured)
	}
	gitCtx, cancel := git.GitTimeoutCtx(ctx)
	defer cancel()
	v, err := read(gitCtx, g)
	if err != nil {
		return zero, err
	}
	return v, nil
}

// readVersions reads the versions the State column shows, from the
// snapshot's own review, merge check and HEAD (tui-dashboard-wireframe.md
// § State): before the merge, the reviewed version and, unless it is a
// first review, the base version; after it, the version at master HEAD.
// The base is read only when the reviewed version was, since State never
// shows half a pair. A version the PKGBUILD computes or lacks is "" and
// not an error: it is a property of the package
// (aurinfo.ErrVersionNotReadable). Nothing is read when the state's own
// reads failed, since the state is then unknown and shows no versions.
func readVersions(ctx context.Context, g git.Provider, s Snapshot) (Versions, error) {
	var v Versions
	if s.Review == nil || s.ReviewErr != nil || g == nil {
		return v, nil
	}
	var errs []error
	read := func(what, commit string) string {
		if commit == "" {
			return ""
		}
		ver, err := aurinfo.VersionAt(ctx, g, s.Pkg, commit)
		if err != nil && !errors.Is(err, aurinfo.ErrVersionNotReadable) {
			errs = append(errs, fmt.Errorf("%s version: %w", what, err))
		}
		return ver
	}
	switch s.Review.Status {
	case domain.ReviewApproved:
		if s.MergeErr != nil {
			break
		}
		if s.IsMerged {
			v.Head = read("master HEAD", s.Head) // "" when HEAD failed: not read
			break
		}
		v = readReviewedVersions(s.Review, read)
	case domain.ReviewPending:
		v = readReviewedVersions(s.Review, read)
	case domain.ReviewRejected:
		v.Reviewed = read("reviewed", s.Review.UpstreamCommit)
	}
	return v, errors.Join(errs...)
}

// readReviewedVersions reads the reviewed version and, unless r is a first
// review, its base.
func readReviewedVersions(r *domain.Review, read func(what, commit string) string) Versions {
	var v Versions
	v.Reviewed = read("reviewed", r.UpstreamCommit)
	if r.BaseCommit == "" {
		v.FirstReview = true
	} else if v.Reviewed != "" {
		v.Base = read("base", r.BaseCommit)
	}
	return v
}

// traceFailures traces each failed read of s. The error log is the
// App's to write, once per failure (LogFailures, #607).
func traceFailures(ctx context.Context, s Snapshot) {
	for _, f := range s.Failures() {
		trace.Log(ctx, "pkgstate_load", "read", f.Read.String(), "error", f.Err.Error())
	}
}

// FailureKey says which reads of s failed and how: equal keys are the
// same failure (#607). Empty when every read succeeded.
func (s Snapshot) FailureKey() string {
	var b strings.Builder
	for _, f := range s.Failures() {
		fmt.Fprintf(&b, "%s: %v\n", f.Read, f.Err)
	}
	return b.String()
}

// LogFailures writes s's failed reads to the error log as one record
// (#607): "failed" names the reads, "cause" and "err" come from their
// errors joined, each prefixed with its read. Nothing when none failed.
// The App calls it when a package's failure is new or changed. The
// record names s's package whatever ctx carries.
func LogFailures(ctx context.Context, s Snapshot) {
	failures := s.Failures()
	if len(failures) == 0 {
		return
	}
	ctx = trace.WithPackage(ctx, s.Pkg)
	reads := make([]string, len(failures))
	errs := make([]error, len(failures))
	for i, f := range failures {
		reads[i] = f.Read.String()
		errs[i] = fmt.Errorf("%s: %w", f.Read, f.Err)
	}
	errorlog.Error(ctx, "state", "state not read", errors.Join(errs...), "failed", reads)
}

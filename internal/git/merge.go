package git

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/trace"
)

// NotFastForwardError reports that local master has commits that are not
// in the reviewed commit, so Merge cannot fast-forward to it. Resolving
// this is the user's job, in git, outside the application
// (workflow.md § Merge, § Local Commits Not on Upstream).
type NotFastForwardError struct {
	Package      domain.PackageName
	Commit       string // reviewed commit, full SHA
	LocalCommits int    // commits on master that are not in Commit
}

// Error names the reviewed commit and the local commits in the way, not
// the package or "merge": the lane and the banner name those (messages.md
// P4, #581). Package is for callers that need it.
func (e *NotFastForwardError) Error() string {
	return fmt.Sprintf("master has %d local commit(s) not in reviewed commit %s; fast-forward impossible — resolve in git (rebase or reset) and retry",
		e.LocalCommits, ShortHash(e.Commit))
}

// NotOnMasterError is a Merge that stopped because the clone has another
// branch checked out, or no branch (#637): the local step would move that
// one, not master, and could discard work on it. Nothing was pushed or
// changed.
type NotOnMasterError struct {
	Branch string // the checked-out branch; "" for a detached HEAD
	Dir    string // the clone
}

// row is what the lane shows. A row is cut to one line, so what to do
// comes first.
func (e *NotOnMasterError) row() string {
	on := "a commit, not a branch"
	if e.Branch != "" {
		on = "branch " + e.Branch
	}
	return "run git switch master in the clone, then Merge again: it is on " + on
}

// Error is the row and the whole command, for the error log.
func (e *NotOnMasterError) Error() string {
	return fmt.Sprintf("%s (git -C %s switch master)", e.row(), e.Dir)
}

// Reason is what the lane shows (widgets.FailureReason, #581).
func (e *NotOnMasterError) Reason() []string { return []string{e.row()} }

// LocalUpdateError is a Merge whose push succeeded but whose local step
// failed: the reviewed commit is on origin, local master was not moved to
// it (#624). The package is still Approved, and Merge again finishes it:
// its push sends nothing, then it moves master.
type LocalUpdateError struct {
	Commit string // reviewed commit, full SHA
	Err    error  // the local step's error
}

// localUpdateReason is the first line of the row: what was left and what
// to do. The package is not named (messages.md P4, #581).
func (e *LocalUpdateError) localUpdateReason() string {
	return fmt.Sprintf("reviewed commit %s is on origin, but local master was not updated: run Merge again", ShortHash(e.Commit))
}

// Error is the row's first line followed by the local step's error, for
// the error log.
func (e *LocalUpdateError) Error() string {
	return fmt.Sprintf("%s: %v", e.localUpdateReason(), e.Err)
}

// Reason is what the lane shows (widgets.FailureReason, #607): what was
// left, then the local step's own reason (git's line). It is one part:
// widgets.FitLine cuts a single part at its end, so a long line of git's
// is cut, and "run Merge again" stays (#645).
func (e *LocalUpdateError) Reason() []string {
	reason := e.Err.Error()
	var r interface{ Reason() []string }
	if errors.As(e.Err, &r) {
		reason = strings.Join(r.Reason(), "")
	}
	return []string{e.localUpdateReason() + ": " + reason}
}

// Unwrap returns the local step's error, so a cancel or timeout is still
// seen as one.
func (e *LocalUpdateError) Unwrap() error { return e.Err }

// Merge moves local master to commit — the reviewed upstream commit
// (Review.UpstreamCommit) — and pushes it to origin. It never merges the
// moving upstream/master ref, so only a reviewed commit can reach the
// trusted history (workflow.md § Merge).
//
// It decides everything from local master first. If master has commits
// of its own, the fast-forward is impossible and Merge returns
// *NotFastForwardError. If master already contains commit, nothing is
// merged and nothing is pushed, so Merge never pushes local commits that
// are not part of the review. Otherwise it pushes commit itself to
// origin's master, and only then moves local master: reset to commit for
// a freshly-imported package (master absent, or Import's empty-tree
// placeholder — see isEmptyMaster), a fast-forward otherwise (#624).
//
// So a failed or cancelled push changes nothing local: the package stays
// Approved and Merge can run again. A failed local step after the push
// returns *LocalUpdateError; Merge again finishes it.
//
// Its errors name neither the package nor "merge": the App's lane and
// banner name both (messages.md P4, #581). Only the App calls Merge.
func (p *provider) Merge(ctx context.Context, packageName domain.PackageName, commit string) error {
	ctx = trace.WithPackage(ctx, packageName) // #605
	if commit == "" {
		return errors.New("no reviewed commit given")
	}

	repo, err := p.repoPath(ctx, packageName)
	if err != nil {
		return fmt.Errorf("resolve repository: %w", err)
	}

	local, err := p.localMasterStrict(ctx, repo)
	if err != nil {
		return fmt.Errorf("resolve local master: %w", err)
	}

	out, err := p.runner.Run(ctx, repo, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return fmt.Errorf("reviewed commit %s not found: %w", commit, err)
	}
	target := strings.TrimSpace(out)
	if target == "" {
		return fmt.Errorf("reviewed commit %s not found", commit)
	}

	firstMerge, err := p.isEmptyMaster(ctx, repo, local)
	if err != nil {
		return fmt.Errorf("check master state: %w", err)
	}

	// The local step, run only after the push succeeded.
	localStep := []string{"reset", "--hard", target}
	if !firstMerge {
		mbOut, err := p.runner.Run(ctx, repo, "merge-base", "master", target)
		if err != nil {
			return fmt.Errorf("find merge base with %s: %w", target, err)
		}
		mergeBase := strings.TrimSpace(mbOut)

		switch mergeBase {
		case target:
			// The reviewed commit is already in master: nothing to
			// merge. Pushing master would publish any local commits on
			// top as part of this review, so nothing is pushed either.
			trace.Log(ctx, "result", "outcome", "already-contained")
			return nil
		case local:
			localStep = []string{"merge", "--ff-only", target}
		default:
			countOut, err := p.runner.Run(ctx, repo, "rev-list", "--count", target+"..master")
			if err != nil {
				return fmt.Errorf("count local commits: %w", err)
			}
			n, err := strconv.Atoi(strings.TrimSpace(countOut))
			if err != nil {
				return fmt.Errorf("count local commits: unexpected output %q: %w", countOut, err)
			}
			return &NotFastForwardError{Package: packageName, Commit: target, LocalCommits: n}
		}
	}

	// The local step moves the checked-out branch, so that must be master
	// (#637). The last check before anything changes.
	out, err = p.runner.Run(ctx, repo, "branch", "--show-current")
	if err != nil {
		return fmt.Errorf("read the checked-out branch: %w", err)
	}
	if branch := strings.TrimSpace(out); branch != "master" {
		return &NotOnMasterError{Branch: branch, Dir: repo}
	}

	// The reviewed commit itself, not master: master has not moved yet.
	trace.Log(ctx, "handoff", "to", "subprocess", "from", "merge", "cmd", "push")
	if _, err := p.runner.Run(ctx, repo, "push", "origin", target+":refs/heads/master"); err != nil {
		return fmt.Errorf("push to origin failed; local master unchanged: %w", err)
	}

	trace.Log(ctx, "handoff", "to", "subprocess", "from", "merge", "cmd", localStep[0])
	if _, err := p.runner.Run(ctx, repo, localStep...); err != nil {
		return &LocalUpdateError{Commit: target, Err: err}
	}
	return nil
}

// localMasterStrict returns master's commit, "" if the master ref does
// not exist, or an error if git itself failed — never reporting a git
// failure as "no master" (#323). Merge relies on that distinction before
// it will run reset --hard; Diff relies on it so a failure is never shown
// as a new package's review.
func (p *provider) localMasterStrict(ctx context.Context, repo string) (string, error) {
	out, err := p.runner.Run(ctx, repo, "for-each-ref", "--format=%(objectname)", "refs/heads/master")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

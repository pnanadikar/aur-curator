package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// TestFailedLaneNamesOnce581: a failed operation's lane names its
// package and its kind once each: "[yay] merge failed: master has …",
// not "[yay] merge: merge yay: master has …" (messages.md P4, #581).
func TestFailedLaneNamesOnce581(t *testing.T) {
	t.Parallel()
	const pkg = domain.PackageName("yay")
	approved := &fakeReviewStore{review: &domain.Review{Status: domain.ReviewApproved, UpstreamCommit: "0123456789abcdef"}}
	tests := []struct {
		name string
		kind OperationKind
		app  func(t *testing.T) App
		want string // the lane's text after "[yay] "
	}{
		{"merge, not a fast-forward", OpMerge, func(*testing.T) App {
			a := App{}
			a.deps.Git = &fakeGitProviderOps{mergeErr: &git.NotFastForwardError{Package: pkg, Commit: "0123456789abcdef", LocalCommits: 1}}
			a.deps.Reviews = review.NewEngine(nil, approved, nil, nil)
			return a
		}, "merge failed: master has 1 local commit(s) not in reviewed commit 0123456; fast-forward impossible — resolve in git (rebase or reset) and retry"},
		{"merge, local step failed (#645)", OpMerge, func(*testing.T) App {
			a := App{}
			a.deps.Git = &fakeGitProviderOps{mergeErr: &git.LocalUpdateError{Commit: "0123456789abcdef", Err: &git.Error{Stderr: "fatal: no", Err: errors.New("exit status 128")}}}
			a.deps.Reviews = review.NewEngine(nil, approved, nil, nil)
			return a
		}, "merge failed: reviewed commit 0123456 is on origin, but local master was not updated: run Merge again: fatal: no"},
		{"merge, not approved", OpMerge, func(*testing.T) App {
			a := App{}
			a.deps.Git = &fakeGitProviderOps{}
			a.deps.Reviews = review.NewEngine(nil, &fakeReviewStore{review: &domain.Review{Status: domain.ReviewPending}}, nil, nil)
			return a
		}, "merge failed: review status is pending, not approved"},
		{"build, not merged", OpBuild, func(t *testing.T) App {
			a := App{}
			a.deps.Git = &fakeGitProviderOps{merged: false}
			a.deps.Reviews = review.NewEngine(nil, approved, nil, nil)
			a.deps.BuildEngine = build.NewEngine(&fakeBuilder{}, &fakeBuildStore{}, &fakeArtifactStore{},
				&fakeGitProviderOps{}, store.NewStorePaths(t.TempDir()))
			return a
		}, "build failed: not yet merged (reviewed commit 0123456 is not in master)"},
		{"confirm", OpConfirm, func(*testing.T) App { return App{} }, "confirm failed: build store not configured"},
		{"publish", OpPublish, func(*testing.T) App { return App{} }, "publish failed: not implemented yet"},
		{"fetch", OpFetch, func(*testing.T) App { return App{} }, "fetch failed: git provider not configured"},
		{"analyze", OpAnalyze, func(*testing.T) App { return App{} }, "analyze failed: dependencies not configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := tt.app(t)
			a.deps.Config.RootPath = t.TempDir() // the error log (#588)
			op := Operation{ID: string(pkg), Kind: tt.kind, Pkg: pkg, TraceCtx: context.Background()}
			msg := a.executeOperation(op)()
			failed, ok := msg.(msgs.OperationFailedMsg)
			if !ok {
				t.Fatalf("got %#v, want OperationFailedMsg", msg)
			}
			a.ops.active = &op
			a.ops.MarkStarted(op)
			updated, _ := a.Update(failed)
			a = updated.(App)

			panel := ansi.Strip(widgets.RenderOperationsPanel(a.operationsPanelLanes(), 300, ""))
			want := "[yay] " + tt.want
			if !strings.Contains(panel, want) {
				t.Fatalf("lane lacks %q:\n%s", want, panel)
			}
			if n := strings.Count(want, "yay"); n != 1 {
				t.Errorf("%q names the package %d times", want, n)
			}
			if n := strings.Count(want, tt.kind.String()); n != 1 {
				t.Errorf("%q names %q %d times", want, tt.kind.String(), n)
			}
		})
	}
}

// TestBuildFailureLane581: a failed Build's lane shows makepkg's error
// line, the hint's short form and "(see the Build Log)"; cut to a narrow
// lane, makepkg's line goes first, then the hint, and the pointer stays.
// The error log gets the whole error: stderr tail and full hint
// (domain.md § Build, #581).
func TestBuildFailureLane581(t *testing.T) {
	const pkg = domain.PackageName("fd")
	root := openLog601(t) // the log writer is global: not parallel
	a := App{}
	a.deps.Config.RootPath = root
	op := Operation{ID: string(pkg), Kind: OpBuild, Pkg: pkg, TraceCtx: context.Background()}
	a.ops.active = &op
	a.ops.MarkStarted(op)
	failure := &build.MakepkgError{
		Failed: "makepkg failed",
		Err:    errors.New("exit status 4"),
		Stderr: "error[E0425]: cannot find value `x`\n==> ERROR: A failure occurred in build().\n    Aborting...\n",
		Hints: []build.Hint{{
			Full:  "this build had no network (#522); if the package needs it, check why in the PKGBUILD, then add fd to buildNetwork in the config",
			Short: "no network: if it needs it, check why, then add fd to buildNetwork",
		}},
	}
	updated, _ := a.Update(msgs.OperationFailedMsg{OpID: string(pkg), Kind: "build", Err: failure, TraceCtx: context.Background()})
	a = updated.(App)

	lane := func(width int) string {
		panel := ansi.Strip(widgets.RenderOperationsPanel(a.operationsPanelLanes(), width, ""))
		for _, l := range strings.Split(panel, "\n") {
			if strings.Contains(l, "Build ") {
				return strings.TrimRight(strings.Trim(l, "│ "), " ")
			}
		}
		t.Fatalf("no Build lane:\n%s", panel)
		return ""
	}
	const head = "Build        — [fd] build failed: "
	if got, want := lane(300), head+"A failure occurred in build(); no network: if it needs it, check why, then add fd to buildNetwork (see the Build Log)"; got != want {
		t.Errorf("wide lane:\n got %q\nwant %q", got, want)
	}
	if got, want := lane(120), head+"…; no network: if it needs it, check why, then add fd to buil… (see the Build Log)"; got != want {
		t.Errorf("120-wide lane:\n got %q\nwant %q", got, want)
	}
	if got, want := lane(80), head+"…; no network: if it … (see the Build Log)"; got != want {
		t.Errorf("80-wide lane:\n got %q\nwant %q", got, want)
	}
	if got, want := lane(60), head+"… (see the Build Log)"; got != want {
		t.Errorf("60-wide lane:\n got %q\nwant %q", got, want)
	}

	data := errorLog601(t, root)
	for _, want := range []string{"cannot find value", "this build had no network (#522)"} {
		if !strings.Contains(data, want) {
			t.Errorf("error log lacks %q:\n%s", want, data)
		}
	}
}

// TestLocalUpdateLaneCut645: when Merge's row is too long, git's line is
// cut; what was left, and "run Merge again", stay.
func TestLocalUpdateLaneCut645(t *testing.T) {
	t.Parallel()
	err := &git.LocalUpdateError{Commit: "0123456789abcdef", Err: &git.Error{
		Stderr: "error: Unable to create '/home/u/ws/yay/.git/index.lock': File exists.\n\nAnother git process seems to be running in this repository",
		Err:    errors.New("exit status 128"),
	}}
	got := widgets.FitAfter(130, "⚠ Merge failed: ", widgets.FailureReason(err)...)
	const want = "⚠ Merge failed: reviewed commit 0123456 is on origin, but local master was not updated: run Merge again: error: Unable"
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "…") {
		t.Errorf("row = %q\nwant it to start %q and be cut", got, want)
	}
}

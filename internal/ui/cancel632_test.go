package ui

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/widgets"
)

// cancelledBuilder632 is a builder whose build the user cancels.
type cancelledBuilder632 struct{}

func (*cancelledBuilder632) Build(context.Context, string, string, build.BuildOptions) (build.BuildResult, error) {
	return build.BuildResult{}, fmt.Errorf("makepkg cancelled: %w", context.Canceled)
}

// undeletable632 is a build store with no record, whose Delete fails with
// a long path in its error, as the JSON store does.
type undeletable632 struct{ fakeBuildStore }

func (*undeletable632) Delete(domain.PackageName) error {
	return fmt.Errorf("delete build for yay: %w", &fs.PathError{Op: "remove", Path: "/ws/.aur-curator/packages/yay/build.json", Err: fs.ErrPermission})
}

// TestCancelNotRestoredLane632: a cancelled Build whose record could not
// be put back is shown as a failure: in the lane with its reason only, in
// the error log with the whole error.
func TestCancelNotRestoredLane632(t *testing.T) {
	const pkg = domain.PackageName("yay")
	root := openLog601(t) // the log writer is global: not parallel
	a := App{}
	a.deps.Config.RootPath = root
	a.deps.Git = &fakeGitProviderOps{merged: true}
	a.deps.Reviews = review.NewEngine(nil, &fakeReviewStore{review: &domain.Review{Status: domain.ReviewApproved, UpstreamCommit: "0123456789abcdef"}}, nil, nil)
	a.deps.BuildEngine = build.NewEngine(&cancelledBuilder632{}, &undeletable632{}, &fakeArtifactStore{},
		&fakeGitProviderOps{}, store.NewStorePaths(root))
	op := Operation{ID: string(pkg), Kind: OpBuild, Pkg: pkg, TraceCtx: context.Background()}
	a.ops.active = &op
	a.ops.MarkStarted(op)

	updated, _ := a.Update(a.executeOperation(op)())
	a = updated.(App)

	const reason = "cancelled, but its record was not removed: permission denied"
	const whole = "cancelled, but its record was not removed: delete build for yay: remove /ws/.aur-curator/packages/yay/build.json: permission denied"
	panel := ansi.Strip(widgets.RenderOperationsPanel(a.operationsPanelLanes(), 300, ""))
	if want := "[yay] build failed: " + reason; !strings.Contains(panel, want) {
		t.Errorf("lane lacks %q:\n%s", want, panel)
	}
	if log := errorLog601(t, root); !strings.Contains(log, whole) {
		t.Errorf("error log lacks %q:\n%s", whole, log)
	}
}

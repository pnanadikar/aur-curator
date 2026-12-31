// Package msgs holds the messages the TUI's screens and App exchange:
// navigation, operation requests and results, loaded data. A message that
// means something different is a different type.
package msgs

import (
	"context"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
)

// Screen identifies one of the top-level application views.
type Screen int

// The screens. Settings is not implemented yet.
const (
	ScreenDashboard Screen = iota
	ScreenPackageDetail
	ScreenRepositoryStatus
	ScreenSettings
	ScreenReview
)

// NavigateMsg instructs App to switch to a different screen.
type NavigateMsg struct {
	To       Screen
	Package  domain.PackageName // set when navigating to ScreenPackageDetail or ScreenReview
	FromMenu bool               // true when triggered by a Nav Menu digit key: a target already in the history is gone back to (#533)
	// ShowArtifacts opens Package Details on its Artifacts tab (the
	// Confirm modal's `a`, #525).
	ShowArtifacts bool
}

// BackMsg pops the top of the navigation stack, returning to the
// previous screen. Set Changed to true when the back navigation is
// triggered by a successful save that may have modified state on
// the destination screen, so the destination can selectively
// re-initialize rather than blindly reloading.
type BackMsg struct{ Changed bool }

// ReviewDecisionBackMsg is the Review screen's Back after an Approve or
// Reject decision. App handles it as a BackMsg: the screens reload the
// package's snapshot rather than trust a copy of the review (#404).
type ReviewDecisionBackMsg struct {
	Changed bool
}

// FetchRequestedMsg requests a package fetch.
type FetchRequestedMsg struct {
	Pkg      domain.PackageName
	TraceCtx context.Context
}

// AnalyzeRequestedMsg requests an analyzer run on the review with ReviewID,
// the review the screen shows (#399).
type AnalyzeRequestedMsg struct {
	Pkg      domain.PackageName
	ReviewID domain.ReviewID
	TraceCtx context.Context
}

// BuildRequestedMsg requests a package build.
type BuildRequestedMsg struct {
	Pkg      domain.PackageName
	TraceCtx context.Context
}

// ConfirmRequestedMsg requests a package build confirmation.
type ConfirmRequestedMsg struct {
	Pkg domain.PackageName
	// BuildID is the build the Confirm modal showed; Confirm refuses if
	// the last success is another by then (#525). Empty when the modal
	// could not read the build.
	BuildID  domain.BuildID
	TraceCtx context.Context
}

// PublishRequestedMsg requests a package publish.
type PublishRequestedMsg struct {
	Pkg      domain.PackageName
	TraceCtx context.Context
}

// DecisionRequestedMsg asks the App to record an Approve or Reject
// decision on the review the Review screen shows (#545). The App saves it
// only while no other writer is changing the package (workflow.md note
// 16), and answers with DecisionSavedMsg.
type DecisionRequestedMsg struct {
	Pkg domain.PackageName
	// ReviewID is the review the decision applies to (#399).
	ReviewID domain.ReviewID
	// Status is domain.ReviewApproved or domain.ReviewRejected.
	Status        domain.ReviewStatus
	Rationale     string
	ReviewerNotes string
	TraceCtx      context.Context
}

// DecisionSavedMsg carries the result of a DecisionRequestedMsg: the
// saved review, or the error that kept it from being saved. Event is
// "approve" or "reject".
type DecisionSavedMsg struct {
	Pkg      domain.PackageName
	Review   *domain.Review
	Err      error
	Event    string
	TraceCtx context.Context
}

// DecisionRefusedMsg answers a DecisionRequestedMsg the App refused
// without starting it, because another decision is held or being saved
// (#554). Nothing was saved. Unlike DecisionSavedMsg it ends no save, so
// it leaves the decision slot alone; only the Review screen gets it.
type DecisionRefusedMsg struct {
	Pkg domain.PackageName
	Err error
	// Event is the refused decision, "approve" or "reject", as in
	// DecisionSavedMsg: the Review screen's banner names it (#582).
	Event    string
	TraceCtx context.Context
}

// SnapshotWantedMsg asks the App for Pkg's snapshot (#404). The App
// starts the load, or, while a writer for Pkg is in progress, marks Pkg
// wanted and loads it when the writer ends (developer-guide.md § Who
// Loads, and When).
type SnapshotWantedMsg struct {
	Pkg      domain.PackageName
	TraceCtx context.Context
}

// SnapshotLoadedMsg is a snapshot load's result: Gen is the generation
// the load recorded when it was created. The App forwards it to the
// screens only if Gen is still current (developer-guide.md
// § Generations).
type SnapshotLoadedMsg struct {
	Pkg      domain.PackageName
	Gen      uint64
	Snapshot pkgstate.Snapshot
	// TraceCtx is the load's context, its trace and package (#605): the
	// App logs the snapshot's failures and a dropped load under it
	// (#607). Nil on a snapshot the App forwards to the screens.
	TraceCtx context.Context
}

// MergeRequestedMsg requests a package merge.
type MergeRequestedMsg struct {
	Pkg      domain.PackageName
	TraceCtx context.Context
}

// OperationCompletedMsg carries the successful result of an operation.
type OperationCompletedMsg struct {
	OpID     string
	Result   any // narrowed by OperationKind at the call site (e.g. formatted status string)
	Review   *domain.Review
	Build    *domain.Build
	TraceCtx context.Context
}

// OperationFailedMsg carries the error result of an operation.
type OperationFailedMsg struct {
	OpID     string
	Kind     string
	Err      error
	TraceCtx context.Context
}

// OperationCancelledMsg carries the result of a user-requested
// cancellation. Unlike OperationFailedMsg, this is not an error — the
// operation was intentionally aborted by the user and should be logged
// as status=cancelled reason=user_abort in the activity log, not as a
// failure in the error log.
type OperationCancelledMsg struct {
	OpID     string
	TraceCtx context.Context
}

// ToolDoneMsg reports that a tool the user opened from a screen (the diff
// tool or the pager, #488) has exited and the TUI is back. Err is set when
// the tool could not be started or exited with an error; Stderr is the
// tail of what it wrote there, which the redraw would otherwise wipe out.
// App toasts and logs a failure; success needs nothing.
type ToolDoneMsg struct {
	What   string // "Diff tool", "Pager"
	Pkg    domain.PackageName
	Err    error
	Stderr string
}

// OpenGuideMsg asks App to open the guide in the pager: Nav Menu entry 4
// (#661). It is not a screen, so nothing goes into the history.
type OpenGuideMsg struct{}

// OpenErrorLogMsg asks App to open the error log in the pager: Nav Menu
// entry 5 (#590). It is not a screen, so nothing goes into the history.
type OpenErrorLogMsg struct{}

// OpenActivityLogMsg asks App to open the activity log in the pager: Nav
// Menu entry 6 (#590).
type OpenActivityLogMsg struct{}

// ToastMsg carries a transient notification string dispatched to App.
type ToastMsg struct {
	Text string
}

// AURUpdateMsg carries the result of a bulk AUR update check for all
// curated packages. Populated by a parallel tea.Cmd and handled by
// the Dashboard model to refresh its version-aware summary cards.
type AURUpdateMsg struct {
	Pairs []aurinfo.VersionPair
	// Err is non-nil when the whole check failed; every package is then
	// unknown, never "up to date" (#331).
	Err      error
	TraceCtx context.Context
}

// QuitRequestedMsg asks App to quit. Screens emit it instead of
// returning tea.Quit directly, so every quit goes through App's
// active-operation guard (#179, #300).
type QuitRequestedMsg struct{}

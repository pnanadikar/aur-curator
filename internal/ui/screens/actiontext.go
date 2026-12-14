package screens

import (
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/widgets"
)

// scrollActions are the content-pane scroll keys of Review and Package
// Details. They are listed in the full help only: the compact bar is not
// cut to the screen width, and a wrapped bar would throw off the
// content-height calculation (#471).
var scrollActions = []widgets.Action{
	{Key: "↑/↓ k/j", Label: "Scroll line", Enabled: true},
	{Key: "←/→ h/l", Label: "Scroll sideways", Enabled: true},
	{Key: "PgUp/PgDn", Label: "Scroll page", Enabled: true},
	{Key: "Home/End", Label: "Top/Bottom", Enabled: true},
}

// withScrollActions returns actions followed by scrollActions, for the
// full help.
func withScrollActions(actions []widgets.Action) []widgets.Action {
	return append(append([]widgets.Action(nil), actions...), scrollActions...)
}

// Prerequisite texts for unavailable actions, shown in the full help
// (tui-package-details.md § Action Bar Convention). Each is written once
// and shared by every screen; the lifecycle ones state the rules in
// workflow.md § Action Availability.
const (
	prereqApproved      = "requires Approved"
	prereqMergedOrLater = "requires Merged or later"
	prereqBuilt         = "requires Built"
	prereqConfirmed     = "requires Confirmed"
	prereqPendingReview = "requires a Pending review"
	reasonAnalyzing     = "analyzers running"

	// Reasons the lifecycle does not express.
	reasonNoPackage      = "no package selected"
	reasonNothingToMerge = "nothing to merge"
	reasonNoReview       = "no review"
	reasonNoGit          = "git not configured"
	reasonPackagesCard   = "Packages card only"
	reasonNoDiffTab      = "open a tab with a diff"
	reasonNothingToView  = "nothing to show"
	// reasonStateUnknown: a read the state depends on failed; the
	// warning row says which (#404).
	reasonStateUnknown = "state unknown"
)

// stateUnknownText is how a screen shows an unknown state (#404,
// developer-guide.md § How Unknown Looks).
const stateUnknownText = "unknown"

// reasonText is the text of a pkgstate reason code: the same wording
// every screen uses. ReasonNone has none.
func reasonText(r pkgstate.Reason) string {
	switch r {
	case pkgstate.ReasonUnknown:
		return reasonStateUnknown
	case pkgstate.ReasonNotApproved:
		return prereqApproved
	case pkgstate.ReasonNothingToMerge:
		return reasonNothingToMerge
	case pkgstate.ReasonNotMerged:
		return prereqMergedOrLater
	case pkgstate.ReasonNotBuilt:
		return prereqBuilt
	case pkgstate.ReasonNotConfirmed:
		return prereqConfirmed
	case pkgstate.ReasonNoReview:
		return reasonNoReview
	case pkgstate.ReasonNotPending:
		return prereqPendingReview
	}
	return ""
}

// failedReadText is the start of a warning row for a failed snapshot
// read (tui-package-details.md § 5); the error follows it. "" for a read
// no screen shows a row for (the versions, which only the Dashboard
// shows, and which decide nothing).
func failedReadText(r pkgstate.Read) string {
	switch r {
	case pkgstate.ReadReview:
		return "Could not read the review"
	case pkgstate.ReadMerge:
		return "Could not check merge state"
	case pkgstate.ReadHead:
		return "Could not check local HEAD"
	case pkgstate.ReadLastSuccess:
		return "Could not check the last build"
	case pkgstate.ReadLatest:
		return "Could not check the latest build"
	case pkgstate.ReadCommitsBehind:
		return "Could not check commits behind"
	case pkgstate.ReadLocalCommits:
		return "Could not check for local commits not on upstream"
	}
	return ""
}

// nextText is the Next Action column's text for a pkgstate next action
// (tui-dashboard-wireframe.md § Next Action): "—" when there is none.
func nextText(n pkgstate.Next) string {
	switch n {
	case pkgstate.NextFetch:
		return "Fetch"
	case pkgstate.NextReview:
		return "Review"
	case pkgstate.NextMerge:
		return "Merge"
	case pkgstate.NextBuild:
		return "Build"
	case pkgstate.NextConfirm:
		return "Confirm"
	case pkgstate.NextPublish:
		return "Publish"
	}
	return "—"
}

// stateText is the state as a screen shows it: the lifecycle state, or
// "unknown".
func stateText(av pkgstate.Availability) string {
	if av.Unknown.IsUnknown() {
		return stateUnknownText
	}
	return string(av.State)
}

// availabilityAction is an action bar entry whose availability comes
// from the mapping.
func availabilityAction(key, label string, a pkgstate.Avail) widgets.Action {
	return widgets.Action{Key: key, Label: label, Enabled: a.Enabled, Reason: reasonText(a.Reason)}
}

// lifecycleActions are the Merge, Build, Confirm and Publish entries of
// an action bar. Every screen builds them with newLifecycleActions and
// checks its keys against the same Availability, so a screen's bar and
// keys agree, and so do the screens (#404).
type lifecycleActions struct {
	Merge, Build, Confirm, Publish widgets.Action
}

// newLifecycleActions builds the four lifecycle entries from av.
func newLifecycleActions(av pkgstate.Availability) lifecycleActions {
	return lifecycleActions{
		Merge:   availabilityAction("m", "Merge", av.Merge),
		Build:   availabilityAction("b", "Build", av.Build),
		Confirm: availabilityAction("c", "Confirm", av.Confirm),
		Publish: availabilityAction("p", "Publish", av.Publish),
	}
}

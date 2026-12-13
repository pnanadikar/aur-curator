package pkgstate

import (
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
)

// Reason is why an action is unavailable, as a code; the screens turn it
// into text (screens/actiontext.go). ReasonNone goes with an available
// action.
type Reason int

// The reasons.
const (
	ReasonNone Reason = iota
	// ReasonUnknown: the state is unknown; Availability.Unknown names the
	// failed read.
	ReasonUnknown
	// ReasonNotApproved: Merge requires Approved.
	ReasonNotApproved
	// ReasonNothingToMerge: the approved review's commit is already in
	// master (Merged or later).
	ReasonNothingToMerge
	// ReasonNotMerged: Build requires Merged or later.
	ReasonNotMerged
	// ReasonNotBuilt: Confirm requires Built.
	ReasonNotBuilt
	// ReasonNotConfirmed: Publish requires Confirmed.
	ReasonNotConfirmed
	// ReasonNoReview: the package has no review.
	ReasonNoReview
	// ReasonNotPending: Analyze, Approve and Reject require a Pending
	// review.
	ReasonNotPending
)

// Next is the action a state calls for next: the Dashboard's Next Action
// column (tui-dashboard-wireframe.md § Next Action), as a code. NextNone:
// nothing (Rejected, Published, unknown).
type Next int

// The next actions.
const (
	NextNone Next = iota
	NextFetch
	NextReview
	NextMerge
	NextBuild
	NextConfirm
	NextPublish
)

// Avail is one action's availability: available, or unavailable with a
// reason.
type Avail struct {
	Enabled bool
	Reason  Reason
}

var available = Avail{Enabled: true}

func unavailable(r Reason) Avail {
	return Avail{Reason: r}
}

// Availability is what Actions gives for one snapshot: the state it was
// decided from, and each action's availability on the Dashboard and
// Package Details.
type Availability struct {
	State   lifecycle.State // "" when unknown
	Unknown Unknown

	Merge      Avail
	Build      Avail
	Confirm    Avail
	Publish    Avail
	OpenReview Avail

	// Next is the action the state calls for. It is decided here, with
	// the availabilities, so it never names an unavailable action (#404,
	// Decision 6): Fetch is always available, Review is Open Review.
	Next Next
}

// Actions decides Merge, Build, Confirm, Publish and Open Review for a
// snapshot, and the Next action (workflow.md § Dashboard / Package
// Details):
//
//	Merge        Approved
//	Build        Merged, Built, Confirmed, Published
//	Confirm      Built
//	Publish      Confirmed
//	Open Review  the package has a review
//
// With the state unknown, the four lifecycle actions are unavailable with
// ReasonUnknown; Open Review needs a review that could be read. Local
// commits never disable Build: the Build confirmation flow asks instead.
// Fetch, Refresh, navigation and Help are always available and not
// decided here; neither are a screen's own conditions, such as the
// Dashboard's selected row.
func Actions(s Snapshot) Availability {
	state, unknown := s.State()
	a := Availability{State: state, Unknown: unknown}

	switch {
	case s.ReviewErr != nil:
		a.OpenReview = unavailable(ReasonUnknown)
	case s.Review == nil:
		a.OpenReview = unavailable(ReasonNoReview)
	default:
		a.OpenReview = available
	}

	if unknown.IsUnknown() {
		u := unavailable(ReasonUnknown)
		a.Merge, a.Build, a.Confirm, a.Publish = u, u, u, u
		return a
	}

	a.Merge = unavailable(ReasonNotApproved)
	a.Build = unavailable(ReasonNotMerged)
	a.Confirm = unavailable(ReasonNotBuilt)
	a.Publish = unavailable(ReasonNotConfirmed)
	switch state {
	case lifecycle.NotReviewed:
		a.Next = NextFetch
	case lifecycle.ReviewPending:
		a.Next = NextReview
	case lifecycle.Approved:
		a.Merge = available
		a.Next = NextMerge
	case lifecycle.Merged:
		a.Merge = unavailable(ReasonNothingToMerge)
		a.Build = available
		a.Next = NextBuild
	case lifecycle.Built:
		a.Merge = unavailable(ReasonNothingToMerge)
		a.Build = available
		a.Confirm = available
		a.Next = NextConfirm
	case lifecycle.Confirmed:
		a.Merge = unavailable(ReasonNothingToMerge)
		a.Build = available
		a.Publish = available
		a.Next = NextPublish
	case lifecycle.Published:
		// Final: installing is done with pacman (#351).
		a.Merge = unavailable(ReasonNothingToMerge)
		a.Build = available
	}
	return a
}

// ReviewAvailability is the Review screen's Analyze, Approve and Reject.
type ReviewAvailability struct {
	Analyze Avail
	Approve Avail
	Reject  Avail
}

// ReviewActions decides Analyze, Approve and Reject for a review
// (workflow.md § Review): each is available exactly when the review is
// Pending. A nil review (none, or not loaded) gives ReasonNoReview. The
// Review screen's own conditions (its review loading, its Analyze
// running, its decision being saved; #551, #545) are not decided here.
func ReviewActions(r *domain.Review) ReviewAvailability {
	var a Avail
	switch {
	case r == nil:
		a = unavailable(ReasonNoReview)
	case r.Status == domain.ReviewPending:
		a = available
	default:
		a = unavailable(ReasonNotPending)
	}
	return ReviewAvailability{Analyze: a, Approve: a, Reject: a}
}

package pkgstate

import (
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
)

var (
	on = Avail{Enabled: true}

	offUnknown       = Avail{Reason: ReasonUnknown}
	offNotApproved   = Avail{Reason: ReasonNotApproved}
	offNothingMerge  = Avail{Reason: ReasonNothingToMerge}
	offNotMerged     = Avail{Reason: ReasonNotMerged}
	offNotBuilt      = Avail{Reason: ReasonNotBuilt}
	offNotConfirmed  = Avail{Reason: ReasonNotConfirmed}
	offNoReview      = Avail{Reason: ReasonNoReview}
	offNotPending    = Avail{Reason: ReasonNotPending}
	reviewNotPending = ReviewAvailability{Analyze: offNotPending, Approve: offNotPending, Reject: offNotPending}
)

// TestActions is workflow.md § Dashboard / Package Details, one row per
// state, and every unknown case.
func TestActions(t *testing.T) {
	boom := errors.New("boom")
	with := func(s Snapshot, edit func(*Snapshot)) Snapshot { edit(&s); return s }

	tests := []struct {
		name                                       string
		s                                          Snapshot
		state                                      lifecycle.State
		unknown                                    Read
		merge, build, confirm, publish, openReview Avail
	}{
		{
			name: "not reviewed", s: snap("", false, nil), state: lifecycle.NotReviewed,
			merge: offNotApproved, build: offNotMerged, confirm: offNotBuilt, publish: offNotConfirmed, openReview: offNoReview,
		},
		{
			name: "review pending", s: snap(domain.ReviewPending, false, nil), state: lifecycle.ReviewPending,
			merge: offNotApproved, build: offNotMerged, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "rejected", s: snap(domain.ReviewRejected, false, nil), state: lifecycle.Rejected,
			merge: offNotApproved, build: offNotMerged, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "approved", s: snap(domain.ReviewApproved, false, nil), state: lifecycle.Approved,
			merge: on, build: offNotMerged, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "merged", s: snap(domain.ReviewApproved, true, nil), state: lifecycle.Merged,
			merge: offNothingMerge, build: on, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "built", s: snap(domain.ReviewApproved, true, builtAtHead), state: lifecycle.Built,
			merge: offNothingMerge, build: on, confirm: on, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "confirmed", s: snap(domain.ReviewApproved, true, confirmedAtHead), state: lifecycle.Confirmed,
			merge: offNothingMerge, build: on, confirm: offNotBuilt, publish: on, openReview: on,
		},
		{
			name: "published", s: snap(domain.ReviewApproved, true, publishedAtHead), state: lifecycle.Published,
			merge: offNothingMerge, build: on, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name: "local commits never disable Build",
			s:    with(snap(domain.ReviewApproved, true, nil), func(s *Snapshot) { s.LocalCommits = 3 }), state: lifecycle.Merged,
			merge: offNothingMerge, build: on, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},

		// Unknown: the four lifecycle actions are unavailable.
		{
			name:    "review unreadable",
			s:       with(snap("", false, nil), func(s *Snapshot) { s.ReviewErr = boom }),
			unknown: ReadReview,
			merge:   offUnknown, build: offUnknown, confirm: offUnknown, publish: offUnknown, openReview: offUnknown,
		},
		{
			name:    "approved, merge check failed",
			s:       with(snap(domain.ReviewApproved, false, nil), func(s *Snapshot) { s.MergeErr = boom }),
			unknown: ReadMerge,
			merge:   offUnknown, build: offUnknown, confirm: offUnknown, publish: offUnknown, openReview: on,
		},
		{
			name:    "merged, HEAD failed",
			s:       with(snap(domain.ReviewApproved, true, builtAtHead), func(s *Snapshot) { s.Head, s.HeadErr = "", boom }),
			unknown: ReadHead,
			merge:   offUnknown, build: offUnknown, confirm: offUnknown, publish: offUnknown, openReview: on,
		},
		{
			name:    "merged, last success failed",
			s:       with(snap(domain.ReviewApproved, true, nil), func(s *Snapshot) { s.LastSuccessErr = boom }),
			unknown: ReadLastSuccess,
			merge:   offUnknown, build: offUnknown, confirm: offUnknown, publish: offUnknown, openReview: on,
		},

		// A failed read the state does not use changes nothing.
		{
			name:  "pending, HEAD failed",
			s:     with(snap(domain.ReviewPending, false, nil), func(s *Snapshot) { s.Head, s.HeadErr = "", boom }),
			state: lifecycle.ReviewPending,
			merge: offNotApproved, build: offNotMerged, confirm: offNotBuilt, publish: offNotConfirmed, openReview: on,
		},
		{
			name:  "built, latest attempt failed",
			s:     with(snap(domain.ReviewApproved, true, builtAtHead), func(s *Snapshot) { s.LatestErr = boom }),
			state: lifecycle.Built,
			merge: offNothingMerge, build: on, confirm: on, publish: offNotConfirmed, openReview: on,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Actions(tt.s)
			if got.State != tt.state {
				t.Errorf("State = %q, want %q", got.State, tt.state)
			}
			if got.Unknown.Read != tt.unknown {
				t.Errorf("Unknown.Read = %v, want %v", got.Unknown.Read, tt.unknown)
			}
			for _, c := range []struct {
				action    string
				got, want Avail
			}{
				{"Merge", got.Merge, tt.merge},
				{"Build", got.Build, tt.build},
				{"Confirm", got.Confirm, tt.confirm},
				{"Publish", got.Publish, tt.publish},
				{"Open Review", got.OpenReview, tt.openReview},
			} {
				if c.got != c.want {
					t.Errorf("%s = %+v, want %+v", c.action, c.got, c.want)
				}
			}
		})
	}
}

// TestReviewActions is workflow.md § Review.
func TestReviewActions(t *testing.T) {
	tests := []struct {
		name   string
		review *domain.Review
		want   ReviewAvailability
	}{
		{name: "pending", review: &domain.Review{Status: domain.ReviewPending}, want: ReviewAvailability{Analyze: on, Approve: on, Reject: on}},
		{name: "approved", review: &domain.Review{Status: domain.ReviewApproved}, want: reviewNotPending},
		{name: "rejected", review: &domain.Review{Status: domain.ReviewRejected}, want: reviewNotPending},
		{name: "no review", review: nil, want: ReviewAvailability{Analyze: offNoReview, Approve: offNoReview, Reject: offNoReview}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReviewActions(tt.review); got != tt.want {
				t.Errorf("ReviewActions = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestNext is the Next Action column (tui-dashboard-wireframe.md § Next
// Action), one row per state, and unknown.
func TestNext(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name string
		s    Snapshot
		want Next
	}{
		{"not reviewed", snap("", false, nil), NextFetch},
		{"review pending", snap(domain.ReviewPending, false, nil), NextReview},
		{"rejected", snap(domain.ReviewRejected, false, nil), NextNone},
		{"approved", snap(domain.ReviewApproved, false, nil), NextMerge},
		{"merged", snap(domain.ReviewApproved, true, nil), NextBuild},
		{"built", snap(domain.ReviewApproved, true, builtAtHead), NextConfirm},
		{"confirmed", snap(domain.ReviewApproved, true, confirmedAtHead), NextPublish},
		{"published", snap(domain.ReviewApproved, true, publishedAtHead), NextNone},
		{"unknown", func() Snapshot { s := snap(domain.ReviewApproved, false, nil); s.MergeErr = boom; return s }(), NextNone},
		{"review unreadable", Snapshot{Pkg: "yay", ReviewErr: boom}, NextNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Actions(tt.s).Next; got != tt.want {
				t.Errorf("Next = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestNextIsAvailable: whatever the snapshot, Next never names an
// unavailable action (Decision 6). Fetch is always available; Review is
// Open Review.
func TestNextIsAvailable(t *testing.T) {
	boom := errors.New("boom")
	var snaps []Snapshot
	for _, status := range []domain.ReviewStatus{"", domain.ReviewPending, domain.ReviewRejected, domain.ReviewApproved} {
		for _, merged := range []bool{false, true} {
			for _, last := range []*domain.Build{nil, builtOlder, builtAtHead, confirmedAtHead, publishedAtHead} {
				s := snap(status, merged, last)
				snaps = append(snaps, s)
				for _, fail := range []func(*Snapshot){
					func(s *Snapshot) { s.ReviewErr = boom },
					func(s *Snapshot) { s.MergeErr = boom },
					func(s *Snapshot) { s.HeadErr = boom },
					func(s *Snapshot) { s.LastSuccessErr = boom },
				} {
					f := s
					fail(&f)
					snaps = append(snaps, f)
				}
			}
		}
	}
	for _, s := range snaps {
		a := Actions(s)
		var avail Avail
		switch a.Next {
		case NextNone, NextFetch:
			continue
		case NextReview:
			avail = a.OpenReview
		case NextMerge:
			avail = a.Merge
		case NextBuild:
			avail = a.Build
		case NextConfirm:
			avail = a.Confirm
		case NextPublish:
			avail = a.Publish
		}
		if !avail.Enabled {
			t.Errorf("state %q: Next %v names an unavailable action: %+v", a.State, a.Next, avail)
		}
	}
}

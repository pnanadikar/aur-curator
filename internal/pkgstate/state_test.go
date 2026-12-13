package pkgstate

import (
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
)

// snap builds a snapshot for the State and Actions tables. status "" means
// no review.
func snap(status domain.ReviewStatus, merged bool, last *domain.Build) Snapshot {
	s := Snapshot{Pkg: "yay", IsMerged: merged, Head: commitHead, LastSuccess: last}
	if status != "" {
		s.Review = &domain.Review{UpstreamCommit: commitReviewed, Status: status}
	}
	return s
}

var (
	builtAtHead     = &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: commitHead}
	confirmedAtHead = &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: commitHead, Confirmed: true}
	publishedAtHead = &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: commitHead, Confirmed: true, Published: true}
	builtOlder      = &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: commitBase}
)

// TestState follows developer-guide.md § State and Unknown: a failed read
// makes the state unknown only when the derivation uses it.
func TestState(t *testing.T) {
	boom := errors.New("boom")
	with := func(s Snapshot, edit func(*Snapshot)) Snapshot { edit(&s); return s }

	tests := []struct {
		name        string
		s           Snapshot
		want        lifecycle.State
		wantUnknown Read
	}{
		// Every read succeeded: DeriveState's answer.
		{name: "no review", s: snap("", false, nil), want: lifecycle.NotReviewed},
		{name: "pending", s: snap(domain.ReviewPending, false, nil), want: lifecycle.ReviewPending},
		{name: "rejected", s: snap(domain.ReviewRejected, false, nil), want: lifecycle.Rejected},
		{name: "approved", s: snap(domain.ReviewApproved, false, nil), want: lifecycle.Approved},
		{name: "merged", s: snap(domain.ReviewApproved, true, nil), want: lifecycle.Merged},
		{name: "merged, older build", s: snap(domain.ReviewApproved, true, builtOlder), want: lifecycle.Merged},
		{name: "built", s: snap(domain.ReviewApproved, true, builtAtHead), want: lifecycle.Built},
		{name: "confirmed", s: snap(domain.ReviewApproved, true, confirmedAtHead), want: lifecycle.Confirmed},
		{name: "published", s: snap(domain.ReviewApproved, true, publishedAtHead), want: lifecycle.Published},

		// A read the derivation uses failed: unknown.
		{
			name:        "review unreadable",
			s:           with(snap("", false, nil), func(s *Snapshot) { s.ReviewErr = boom }),
			wantUnknown: ReadReview,
		},
		{
			name:        "approved, merge check failed",
			s:           with(snap(domain.ReviewApproved, false, nil), func(s *Snapshot) { s.MergeErr = boom }),
			wantUnknown: ReadMerge,
		},
		{
			name:        "merged, HEAD failed",
			s:           with(snap(domain.ReviewApproved, true, builtAtHead), func(s *Snapshot) { s.Head, s.HeadErr = "", boom }),
			wantUnknown: ReadHead,
		},
		{
			name:        "merged, HEAD failed, no build",
			s:           with(snap(domain.ReviewApproved, true, nil), func(s *Snapshot) { s.Head, s.HeadErr = "", boom }),
			wantUnknown: ReadHead,
		},
		{
			name:        "merged, last success failed",
			s:           with(snap(domain.ReviewApproved, true, nil), func(s *Snapshot) { s.LastSuccessErr = boom }),
			wantUnknown: ReadLastSuccess,
		},
		{
			name: "merged, HEAD and last success failed: HEAD first",
			s: with(snap(domain.ReviewApproved, true, nil), func(s *Snapshot) {
				s.Head, s.HeadErr, s.LastSuccessErr = "", boom, boom
			}),
			wantUnknown: ReadHead,
		},

		// A read the derivation does not use failed: still known.
		{
			name: "pending, merge check, HEAD and last success failed",
			s: with(snap(domain.ReviewPending, false, nil), func(s *Snapshot) {
				s.MergeErr, s.Head, s.HeadErr, s.LastSuccessErr = boom, "", boom, boom
			}),
			want: lifecycle.ReviewPending,
		},
		{
			name: "rejected, merge check, HEAD and last success failed",
			s: with(snap(domain.ReviewRejected, false, nil), func(s *Snapshot) {
				s.MergeErr, s.Head, s.HeadErr, s.LastSuccessErr = boom, "", boom, boom
			}),
			want: lifecycle.Rejected,
		},
		{
			name: "no review, HEAD and last success failed",
			s: with(snap("", false, nil), func(s *Snapshot) {
				s.Head, s.HeadErr, s.LastSuccessErr = "", boom, boom
			}),
			want: lifecycle.NotReviewed,
		},
		{
			name: "approved not merged, HEAD and last success failed",
			s: with(snap(domain.ReviewApproved, false, nil), func(s *Snapshot) {
				s.Head, s.HeadErr, s.LastSuccessErr = "", boom, boom
			}),
			want: lifecycle.Approved,
		},
		{
			name: "built, latest attempt, versions and counts failed",
			s: with(snap(domain.ReviewApproved, true, builtAtHead), func(s *Snapshot) {
				s.LatestErr, s.VersionsErr, s.CommitsBehindErr, s.LocalCommitsErr = boom, boom, boom, boom
			}),
			want: lifecycle.Built,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, unknown := tt.s.State()
			if unknown.Read != tt.wantUnknown {
				t.Fatalf("Unknown.Read = %v, want %v", unknown.Read, tt.wantUnknown)
			}
			if unknown.IsUnknown() != (tt.wantUnknown != ReadNone) {
				t.Errorf("IsUnknown = %v", unknown.IsUnknown())
			}
			if tt.wantUnknown != ReadNone {
				if got != "" {
					t.Errorf("state = %q with Unknown, want \"\"", got)
				}
				if !errors.Is(unknown.Err, boom) {
					t.Errorf("Unknown.Err = %v, want boom", unknown.Err)
				}
				return
			}
			if got != tt.want {
				t.Errorf("state = %q, want %q", got, tt.want)
			}
			if unknown.Err != nil {
				t.Errorf("Unknown.Err = %v with a known state", unknown.Err)
			}
		})
	}
}

func TestReadStringNamesEveryRead(t *testing.T) {
	seen := map[string]Read{}
	for r := ReadNone; r <= ReadLocalCommits; r++ {
		s := r.String()
		if prev, dup := seen[s]; dup {
			t.Errorf("%d and %d are both %q", prev, r, s)
		}
		seen[s] = r
	}
	if got := ReadNone.String(); got != "none" {
		t.Errorf("ReadNone = %q, want none", got)
	}
}

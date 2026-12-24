package pkgstate

import (
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// The commit whose keys the screens show is the one the next build would
// use (#650).
func TestNextBuildCommit650(t *testing.T) {
	boom := errors.New("boom")
	review := func(st domain.ReviewStatus, base string) *domain.Review {
		return &domain.Review{Status: st, BaseCommit: base, UpstreamCommit: "reviewed"}
	}
	for _, tc := range []struct {
		name   string
		s      Snapshot
		commit string
		known  bool
	}{
		{"import, pending", Snapshot{Review: review(domain.ReviewPending, ""), Head: "head"}, "reviewed", true},
		{"update, pending", Snapshot{Review: review(domain.ReviewPending, "base"), Head: "head"}, "reviewed", true},
		{"approved, not merged", Snapshot{Review: review(domain.ReviewApproved, "base"), Head: "head"}, "reviewed", true},
		{"approved, merged", Snapshot{Review: review(domain.ReviewApproved, "base"), IsMerged: true, Head: "head"}, "head", true},
		{"update rejected", Snapshot{Review: review(domain.ReviewRejected, "base"), Head: "head"}, "head", true},
		{"import rejected", Snapshot{Review: review(domain.ReviewRejected, ""), Head: "head"}, "", true},
		{"no review", Snapshot{Head: "head"}, "", true},
		{"review unreadable", Snapshot{ReviewErr: boom, Head: "head"}, "", false},
		{"merge check failed", Snapshot{Review: review(domain.ReviewApproved, "base"), MergeErr: boom, Head: "head"}, "", false},
		{"HEAD unreadable", Snapshot{Review: review(domain.ReviewApproved, "base"), IsMerged: true, HeadErr: boom}, "", false},
		{"HEAD unreadable, not needed", Snapshot{Review: review(domain.ReviewPending, "base"), HeadErr: boom}, "reviewed", true},
	} {
		if commit, known := tc.s.NextBuildCommit(); commit != tc.commit || known != tc.known {
			t.Errorf("%s: %q, %v; want %q, %v", tc.name, commit, known, tc.commit, tc.known)
		}
	}
}

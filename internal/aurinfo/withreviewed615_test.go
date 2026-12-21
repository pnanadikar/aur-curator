package aurinfo

import (
	"errors"
	"testing"
)

// #615 — a pair follows a review that moved after the check, by the same
// rule as the check; without a reviewed commit at check time it stays.
func TestWithReviewed615(t *testing.T) {
	boom := errors.New("timeout")
	checked := VersionPair{Pkg: "p", AURVersion: "2.0-1", ReviewedCommit: "c1", LocalVersion: "1.0-1", AURCommit: "c2", AURStale: true}

	tests := []struct {
		name        string
		pair        VersionPair
		commit      string
		version     string
		versionErr  error
		wantStale   bool
		wantSameVer bool
		wantLocal   string
	}{
		{"fetched to the AUR commit", checked, "c2", "2.0-1", nil, false, true, "2.0-1"},
		{"review still older", checked, "c1", "1.0-1", nil, true, false, "1.0-1"},
		{"older commit, same version", checked, "c0", "2.0-1", nil, true, true, "2.0-1"},
		{"version unknown", checked, "c2", "", ErrVersionNotReadable, false, false, ""},
		{"AUR commit unknown", VersionPair{Pkg: "p", ReviewedCommit: "c1", AURCommitErr: boom}, "c2", "2.0-1", nil, false, false, "2.0-1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.pair.WithReviewed(tc.commit, tc.version, tc.versionErr)
			if got.AURStale != tc.wantStale {
				t.Errorf("AURStale = %v, want %v", got.AURStale, tc.wantStale)
			}
			if got.SameVersion() != tc.wantSameVer {
				t.Errorf("SameVersion() = %v, want %v", got.SameVersion(), tc.wantSameVer)
			}
			if got.ReviewedCommit != tc.commit || got.LocalVersion != tc.wantLocal || !errors.Is(got.LocalErr, tc.versionErr) {
				t.Errorf("reviewed %q, local %q (%v); want %q, %q (%v)",
					got.ReviewedCommit, got.LocalVersion, got.LocalErr, tc.commit, tc.wantLocal, tc.versionErr)
			}
			if got.AURCommitErr != tc.pair.AURCommitErr || got.AURVersion != tc.pair.AURVersion {
				t.Error("the AUR's side changed")
			}
		})
	}
}

// #615 — the check asked no AUR commit for a package without a reviewed
// commit: a later review gives nothing to compare, so nothing changes.
func TestWithReviewed615_NoReviewAtCheck(t *testing.T) {
	p := VersionPair{Pkg: "p", AURVersion: "2.0-1", ReviewErr: ErrNoReview}
	if got := p.WithReviewed("c2", "2.0-1", nil); got != p {
		t.Errorf("got %+v, want the pair unchanged", got)
	}
}

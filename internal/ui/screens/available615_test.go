package screens

import (
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #615 — Available and the AUR card follow the review a Fetch makes,
// without a new AUR check.

// aurCount615 is the AUR card's count: the rows its filter keeps.
func aurCount615(m DashboardModel) int {
	n := 0
	for _, pkg := range m.packages {
		if m.cardFilterMap[CardAUR](m.cardRow(pkg)) {
			n++
		}
	}
	return n
}

// dashboard615 is a Dashboard whose last AUR check found yay stale: the
// AUR is at commit "u" (2.0-1), the review was at "u0" (1.0-1).
func dashboard615(t *testing.T) DashboardModel {
	t.Helper()
	old := snapInState("yay", lifecycle.Published)
	old.Review.UpstreamCommit = "u0"
	m := dashboard404(t, old)
	m, _ = m.Update(msgs.AURUpdateMsg{Pairs: []aurinfo.VersionPair{{
		Pkg: "yay", AURVersion: "2.0-1", ReviewedCommit: "u0", LocalVersion: "1.0-1", AURCommit: "u", AURStale: true,
	}}})
	if got := m.availableFor("yay"); got != "2.0-1" {
		t.Fatalf("precondition: Available %q, want 2.0-1", got)
	}
	if got := aurCount615(m); got != 1 {
		t.Fatalf("precondition: AUR card %d, want 1", got)
	}
	return m
}

func TestAvailableFollowsReview615(t *testing.T) {
	fetched := snapInState("yay", lifecycle.ReviewPending) // its review is at "u"
	fetched.Versions.Reviewed = "2.0-1"

	older := snapInState("yay", lifecycle.Published)
	older.Review.UpstreamCommit = "u0"
	older.Versions.Reviewed = "1.0-1"

	unread := pkgstate.Snapshot{Pkg: "yay", Head: "A", ReviewErr: errors.New("permission denied")}

	noCommit := snapInState("yay", lifecycle.ReviewPending)
	noCommit.Review.UpstreamCommit = ""

	tests := []struct {
		name      string
		snap      pkgstate.Snapshot
		wantAvail string
		wantCount int
	}{
		{"fetched to the AUR commit", fetched, "—", 0},
		{"review still older", older, "2.0-1", 1},
		{"review not read", unread, "2.0-1", 1},
		{"review names no commit", noCommit, "2.0-1", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := dashboard615(t)
			m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: tc.snap})
			if got := m.availableFor("yay"); got != tc.wantAvail {
				t.Errorf("Available %q, want %q", got, tc.wantAvail)
			}
			if got := aurCount615(m); got != tc.wantCount {
				t.Errorf("AUR card %d, want %d", got, tc.wantCount)
			}
		})
	}
}

// #615 — the pairs the AURUpdateMsg brought are not changed in place.
func TestAvailableFollowsReview615_CopiesPairs(t *testing.T) {
	old := snapInState("yay", lifecycle.Published)
	old.Review.UpstreamCommit = "u0"
	m := dashboard404(t, old)
	pairs := []aurinfo.VersionPair{{Pkg: "yay", AURVersion: "2.0-1", ReviewedCommit: "u0", AURCommit: "u", AURStale: true}}
	m, _ = m.Update(msgs.AURUpdateMsg{Pairs: pairs})
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: snapInState("yay", lifecycle.ReviewPending)})
	if got := m.availableFor("yay"); got != "—" {
		t.Fatalf("precondition: Available %q, want —", got)
	}
	if pairs[0].ReviewedCommit != "u0" || !pairs[0].AURStale {
		t.Errorf("the message's pair changed: %+v", pairs[0])
	}
}

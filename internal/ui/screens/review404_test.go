package screens

import (
	"context"
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #404 — the Review screen takes its review from the package's snapshot,
// and its Analyze, Approve and Reject from pkgstate.ReviewActions.

// loadFromStore does what the App and the screen do between them on a
// load: it reads the screen's stored review into a snapshot, as
// pkgstate.Load does, delivers the snapshot, and returns the diff load's
// result, ready to pass to Update.
func loadFromStore(m ReviewScreen) (ReviewScreen, tea.Msg) {
	snap := pkgstate.Snapshot{Pkg: m.pkgName}
	r, err := m.engine.GetReview(context.Background(), m.pkgName)
	switch {
	case errors.Is(err, domain.ErrNotFound):
	case err != nil:
		snap.ReviewErr = err
	default:
		snap.Review = r
	}
	m, cmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: m.pkgName, Snapshot: snap})
	return m, cmd()
}

// reloadFromStore is loadFromStore with its result applied.
func reloadFromStore(m ReviewScreen) ReviewScreen {
	m, msg := loadFromStore(m)
	m, _ = m.Update(msg)
	return m
}

func TestReviewInitAsksForSnapshot404(t *testing.T) {
	m := NewReviewScreen("yay", nil, nil, nil, domain.WorkspaceConfig{})
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned no command")
	}
	if w, ok := cmd().(msgs.SnapshotWantedMsg); !ok || w.Pkg != "yay" {
		t.Fatalf("Init = %#v, want a SnapshotWantedMsg for yay", cmd())
	}
}

// TestReviewReloadsAskForSnapshot404: every reload — after a result for
// the package, and after a refused decision — asks for the snapshot.
func TestReviewReloadsAskForSnapshot404(t *testing.T) {
	results := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "yay"},
		"failed":    msgs.OperationFailedMsg{OpID: "yay", Kind: "analyze", Err: errors.New("x")},
		"cancelled": msgs.OperationCancelledMsg{OpID: "yay"},
	}
	for name, res := range results {
		m := NewReviewScreen("yay", nil, nil, nil, domain.WorkspaceConfig{})
		_, cmd := m.Update(res)
		if cmd == nil {
			t.Fatalf("%s: no reload", name)
		}
		if _, ok := cmd().(msgs.SnapshotWantedMsg); !ok {
			t.Errorf("%s: reload = %T, want SnapshotWantedMsg", name, cmd())
		}
	}
}

// TestReviewUnreadableReview404: a failed review read fails the screen
// with the reason the other screens give.
func TestReviewUnreadableReview404(t *testing.T) {
	m, _ := newTestReviewScreen(t)
	m, cmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay", ReviewErr: errors.New("permission denied")}})
	m, _ = m.Update(cmd())
	if m.err == nil || m.err.Error() != "Could not read the review: permission denied" {
		t.Fatalf("err = %v", m.err)
	}
}

// TestReviewIgnoresOtherPackage404 and stale loads: a snapshot for another
// package starts nothing, and a diff result from an earlier snapshot is
// dropped.
func TestReviewIgnoresStaleLoads404(t *testing.T) {
	m, _ := newTestReviewScreen(t)
	if _, cmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: "paru"}); cmd != nil {
		t.Error("a snapshot for paru started a load")
	}

	first := pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{ID: "old", Status: domain.ReviewPending, UpstreamCommit: "a"}}
	second := pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{ID: "new", Status: domain.ReviewPending, UpstreamCommit: "b"}}
	m, firstCmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: first})
	m, secondCmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: second})
	m, _ = m.Update(secondCmd())
	m, _ = m.Update(firstCmd())
	if m.review == nil || m.review.ID != "new" {
		t.Errorf("review = %+v, want the second snapshot's", m.review)
	}
}

// TestReviewActionsFollowMapping404: Analyze, Approve and Reject are
// available exactly when pkgstate.ReviewActions says, and not while the
// screen loads or analyzes.
func TestReviewActionsFollowMapping404(t *testing.T) {
	for _, st := range []domain.ReviewStatus{domain.ReviewPending, domain.ReviewApproved, domain.ReviewRejected} {
		m, _ := newTestReviewScreen(t)
		m, cmd := m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{ID: "r", Status: st}}})
		m, _ = m.Update(cmd())
		want := pkgstate.ReviewActions(m.review).Approve.Enabled
		for _, k := range []string{"a", "ENTER", "^X"} {
			if got := actionByKey(t, m.actions(), k).Enabled; got != want {
				t.Errorf("%s, %s: enabled %v, want %v", st, k, got, want)
			}
		}
		if st == domain.ReviewPending {
			m.analyzing = true
			if m.actionsReady() {
				t.Error("ready while analyzing")
			}
			m.analyzing, m.loading = false, true
			if m.actionsReady() {
				t.Error("ready while loading")
			}
		}
	}
}

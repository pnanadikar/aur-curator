package ui

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// #554 — a decision the App refuses to start is answered with a
// DecisionRefusedMsg, which leaves the decision slot alone: the decision
// held or being saved is still held or being saved. Unlike #545's tests,
// these feed the refusal back through App.Update.

// refusedOf returns the DecisionRefusedMsg among the messages of cmd.
func refusedOf(t *testing.T, cmd tea.Cmd) msgs.DecisionRefusedMsg {
	t.Helper()
	for _, m := range run404(cmd) {
		if r, ok := m.(msgs.DecisionRefusedMsg); ok {
			return r
		}
	}
	t.Fatal("setup: the decision was not refused")
	return msgs.DecisionRefusedMsg{}
}

// refuse554 requests a decision for pkg, which the App must refuse, and
// feeds the refusal back. It returns the App and the command from that
// second update.
func refuse554(t *testing.T, a App, pkg domain.PackageName) (App, tea.Cmd) {
	t.Helper()
	a, cmd := updateCmd545(t, a, decide545(pkg, domain.ReviewRejected))
	return updateCmd545(t, a, refusedOf(t, cmd))
}

func TestRefusalKeepsSavingSlot554(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	if !a.decision.saving {
		t.Fatal("setup: decision not saving")
	}

	a, _ = refuse554(t, a, "paru")

	if !a.decision.saving || a.decision.savingPkg != "yay" {
		t.Errorf("saving=%v savingPkg=%q, want yay still saving", a.decision.saving, a.decision.savingPkg)
	}
	if !a.writerInProgress("yay") {
		t.Error("yay's save no longer counts as a writer")
	}
}

func TestRefusalKeepsHeldSlot554(t *testing.T) {
	a, _ := app545(t)
	a = withActive545(t, a, OpFetch, "yay")
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	if a.decision.held == nil {
		t.Fatal("setup: decision not held")
	}

	a, _ = refuse554(t, a, "paru")

	if a.decision.held == nil || a.decision.held.Pkg != "yay" || a.decision.saving {
		t.Fatalf("held=%v saving=%v, want yay still held", a.decision.held, a.decision.saving)
	}
	a = updateApp(t, a, msgs.OperationCompletedMsg{OpID: "yay"})
	if !a.decision.saving || a.decision.savingPkg != "yay" {
		t.Errorf("saving=%v savingPkg=%q after the Fetch, want yay saving", a.decision.saving, a.decision.savingPkg)
	}
}

func TestRefusalDoesNotQuit554(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, msgs.QuitRequestedMsg{})
	if !a.decision.quitAfter {
		t.Fatal("setup: quit not waiting")
	}

	a, cmd := refuse554(t, a, "paru")
	if hasQuit(cmd) || !a.decision.quitAfter {
		t.Fatalf("quit=%v quitAfter=%v, want the quit still waiting", hasQuit(cmd), a.decision.quitAfter)
	}

	_, cmd = updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	if !hasQuit(cmd) {
		t.Error("no quit after yay's decision was saved")
	}
}

func TestRefusalStartsNothing554(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, msgs.FetchRequestedMsg{Pkg: "paru", TraceCtx: context.Background()})

	a, _ = refuse554(t, a, "paru")
	if a.ops.active != nil || a.ops.LenPending() != 1 {
		t.Fatalf("active=%v pending=%d, want the fetch still pending", a.ops.active, a.ops.LenPending())
	}

	a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	if a.ops.active == nil || a.ops.active.Pkg != "paru" {
		t.Errorf("fetch did not start after yay's save: %+v", a.ops.active)
	}
}

func TestRefusalLoadsNothing554(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, want404("yay"))

	a, cmd := refuse554(t, a, "paru")
	if got := loaded404(run404(cmd)); len(got) != 0 {
		t.Fatalf("loads after the refusal = %+v, want none", got)
	}
	if !a.loads.wanted["yay"] {
		t.Fatal("yay no longer wanted while its decision is saving")
	}

	_, cmd = updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	if got := loaded404(runLoads404(cmd)); len(got) == 0 || got[0].Pkg != "yay" {
		t.Errorf("loads after yay's save = %+v, want yay", got)
	}
}

// TestRefusalReachesReviewOnly554: the refusal ends the Review screen's
// wait even when another screen is active, and nothing asks for a
// snapshot, since nothing was written.
func TestRefusalReachesReviewOnly554(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"yay", "paru"}, TraceCtx: context.Background()})
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))

	store := &fakeReviewStoreOps{review: &domain.Review{ID: "paru@A", PackageName: "paru", Status: domain.ReviewPending}}
	a.review = screens.NewReviewScreen("paru", &fakeGitProviderOps{}, store, a.deps.Reviews, a.deps.Config)
	var load tea.Cmd
	a.review, load = a.review.Update(msgs.SnapshotLoadedMsg{Pkg: "paru", Snapshot: pkgstate.Snapshot{Pkg: "paru", Review: store.review}})
	a.review, _ = a.review.Update(load())
	a.review, _ = a.review.Update(tea.KeyMsg{Type: tea.KeyEnter}) // opens the Approve modal
	var req tea.Cmd
	a.review, req = a.review.Update(tea.KeyMsg{Type: tea.KeyEnter}) // confirms it
	if req == nil || !a.review.Deciding() {
		t.Fatal("setup: the Review screen is not waiting for its decision")
	}
	a.screen = msgs.ScreenDashboard

	a, cmd := updateCmd545(t, a, req())
	a, cmd = updateCmd545(t, a, refusedOf(t, cmd))

	if a.review.Deciding() {
		t.Error("the refusal did not reach the Review screen")
	}
	for _, m := range run404(cmd) {
		switch m := m.(type) {
		case msgs.SnapshotWantedMsg:
			t.Errorf("a screen asked for %s's snapshot after the refusal", m.Pkg)
		case msgs.SnapshotLoadedMsg:
			t.Errorf("%s loaded after the refusal", m.Pkg)
		}
	}
	if !a.decision.saving || a.decision.savingPkg != "yay" {
		t.Errorf("saving=%v savingPkg=%q, want yay still saving", a.decision.saving, a.decision.savingPkg)
	}
}

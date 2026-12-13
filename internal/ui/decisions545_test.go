package ui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// #545 — one writer per package: a review decision is never saved
// alongside another write to the same package (decisions.go).

// app545 returns an App whose review engine holds a Pending review of
// "yay" with ID "yay@A", and the store behind it.
func app545(t *testing.T) (App, *fakeReviewStoreOps) {
	t.Helper()
	store := &fakeReviewStoreOps{review: &domain.Review{ID: "yay@A", PackageName: "yay", Status: domain.ReviewPending}}
	dir := t.TempDir()
	a := App{deps: Dependencies{
		Reviews: review.NewEngine(nil, store, nil, policy.NewEngine(domain.PolicyConfig{})),
		Config:  domain.WorkspaceConfig{RootPath: dir, ActivityLogPath: filepath.Join(dir, "activity.log")},
	}}
	return a, store
}

// withActive545 makes kind for pkg the active operation of a.
func withActive545(t *testing.T, a App, kind OperationKind, pkg domain.PackageName) App {
	t.Helper()
	a.ops.Enqueue(Operation{ID: string(pkg), Kind: kind, Pkg: pkg, TraceCtx: context.Background()})
	if _, ok := a.ops.Dequeue(); !ok {
		t.Fatal("setup: no active operation")
	}
	return a
}

// decide545 is a decision request for pkg on review yay@A.
func decide545(pkg domain.PackageName, status domain.ReviewStatus) msgs.DecisionRequestedMsg {
	return msgs.DecisionRequestedMsg{Pkg: pkg, ReviewID: "yay@A", Status: status, TraceCtx: context.Background()}
}

// updateCmd545 is updateApp that also returns the command.
func updateCmd545(t *testing.T, a App, msg tea.Msg) (App, tea.Cmd) {
	t.Helper()
	model, cmd := a.Update(msg)
	next, ok := model.(App)
	if !ok {
		t.Fatalf("Update returned %T, want App", model)
	}
	return next, cmd
}

// hasQuit reports whether cmd, or a command it batches, quits.
func hasQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if hasQuit(c) {
				return true
			}
		}
	}
	return false
}

// TestDecisionHeldUntilOperationEnds545: a decision whose package has the
// active operation is held, and starts when that operation ends — however
// it ends — before the next queued operation.
func TestDecisionHeldUntilOperationEnds545(t *testing.T) {
	ends := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "yay"},
		"failed":    msgs.OperationFailedMsg{OpID: "yay", Kind: "fetch", Err: errors.New("network"), TraceCtx: context.Background()},
		"cancelled": msgs.OperationCancelledMsg{OpID: "yay", TraceCtx: context.Background()},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			a, store := app545(t)
			a = withActive545(t, a, OpFetch, "yay")
			a.ops.Enqueue(Operation{ID: "paru", Kind: OpBuild, Pkg: "paru", TraceCtx: context.Background()})

			a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
			if a.decision.held == nil || a.decision.saving {
				t.Fatalf("decision held=%v saving=%v, want held, not saving", a.decision.held != nil, a.decision.saving)
			}
			if !strings.Contains(a.toast, "Saving your decision when Fetch finishes") {
				t.Errorf("toast = %q", a.toast)
			}
			if store.review.Status != domain.ReviewPending {
				t.Fatalf("held decision was saved: %s", store.review.Status)
			}

			a = updateApp(t, a, end)
			if a.decision.held != nil || !a.decision.saving {
				t.Fatalf("after the operation ended: held=%v saving=%v, want saving", a.decision.held != nil, a.decision.saving)
			}
			if a.ops.active != nil {
				t.Fatalf("operation %s started while the decision is saving", a.ops.active.Pkg)
			}

			a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
			if a.decision.busy() {
				t.Fatal("slot still busy after DecisionSavedMsg")
			}
			if a.ops.active == nil || a.ops.active.Pkg != "paru" {
				t.Fatalf("queued operation did not start after the save: %+v", a.ops.active)
			}
		})
	}
}

// TestDecisionForOtherPackageStarts545: an operation for another package
// does not hold a decision.
func TestDecisionForOtherPackageStarts545(t *testing.T) {
	a, _ := app545(t)
	a = withActive545(t, a, OpBuild, "paru")

	a, cmd := updateCmd545(t, a, decide545("yay", domain.ReviewApproved))

	if a.decision.held != nil || !a.decision.saving || cmd == nil {
		t.Fatalf("held=%v saving=%v cmd=%v, want the decision saving at once", a.decision.held != nil, a.decision.saving, cmd != nil)
	}
}

// TestQueueWaitsForDecisionSave545: no operation starts while a decision
// is being saved; the queue moves on when its result arrives.
func TestQueueWaitsForDecisionSave545(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	if !a.decision.saving {
		t.Fatal("setup: decision not saving")
	}

	a = updateApp(t, a, msgs.FetchRequestedMsg{Pkg: "paru", TraceCtx: context.Background()})
	if a.ops.active != nil || a.ops.LenPending() != 1 {
		t.Fatalf("active=%v pending=%d, want the fetch pending", a.ops.active, a.ops.LenPending())
	}

	a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	if a.ops.active == nil || a.ops.active.Pkg != "paru" {
		t.Fatalf("fetch did not start after the save: %+v", a.ops.active)
	}
}

// TestSecondDecisionRefused545: one decision at a time; a second one is
// answered with an error and leaves the slot as it was. The answer is a
// DecisionRefusedMsg (#554); decisions554_test.go feeds it back.
func TestSecondDecisionRefused545(t *testing.T) {
	for _, held := range []bool{true, false} {
		a, _ := app545(t)
		if held {
			a = withActive545(t, a, OpFetch, "yay")
		}
		a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
		before := a.decision

		a, cmd := updateCmd545(t, a, decide545("yay", domain.ReviewRejected))

		if a.decision.saving != before.saving || (a.decision.held == nil) != (before.held == nil) {
			t.Errorf("held=%v: slot changed by the second decision", held)
		}
		if cmd == nil {
			t.Fatalf("held=%v: no answer to the second decision", held)
		}
		refused, ok := cmd().(msgs.DecisionRefusedMsg)
		if !ok || refused.Err == nil || refused.Pkg != "yay" {
			t.Errorf("held=%v: answer %#v, want a DecisionRefusedMsg for yay with an error", held, refused)
		}
	}
}

// TestRefusedDecisionReleasesSlot545: a decision refused because the
// review changed (#399) still frees the slot and drains the queue.
func TestRefusedDecisionReleasesSlot545(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, msgs.FetchRequestedMsg{Pkg: "paru", TraceCtx: context.Background()})

	a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve",
		Err: &review.ReviewChangedError{Package: "yay", Expected: "yay@A"}})

	if a.decision.busy() || a.ops.active == nil {
		t.Fatalf("busy=%v active=%v, want the slot free and the fetch started", a.decision.busy(), a.ops.active)
	}
}

// TestQuitWaitsForDecisionSave545: quitting while a decision is being
// saved waits for it, without a modal, and starts nothing in between.
func TestQuitWaitsForDecisionSave545(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, msgs.FetchRequestedMsg{Pkg: "paru", TraceCtx: context.Background()})

	a, cmd := updateCmd545(t, a, msgs.QuitRequestedMsg{})
	if a.quitConfirmActive || hasQuit(cmd) || !a.decision.quitAfter {
		t.Fatalf("modal=%v quit=%v quitAfter=%v, want no modal, no quit yet, quitAfter", a.quitConfirmActive, hasQuit(cmd), a.decision.quitAfter)
	}
	if !strings.Contains(a.toast, "Quitting after your decision is saved") {
		t.Errorf("toast = %q", a.toast)
	}

	a, cmd = updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	if !hasQuit(cmd) {
		t.Fatal("no quit after the decision was saved")
	}
	if a.ops.active != nil {
		t.Fatalf("operation %s started on the way out", a.ops.active.Pkg)
	}
}

// TestQuitWhileDecisionHeld545: quitting while a decision is held opens
// the confirm-to-quit modal, which says the decision is not saved yet.
func TestQuitWhileDecisionHeld545(t *testing.T) {
	a, _ := app545(t)
	a = withActive545(t, a, OpFetch, "yay")
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))

	a, cmd := updateCmd545(t, a, msgs.QuitRequestedMsg{})

	if !a.quitConfirmActive || hasQuit(cmd) {
		t.Fatalf("modal=%v quit=%v, want the modal and no quit", a.quitConfirmActive, hasQuit(cmd))
	}
	if view := a.quitConfirmModal.View(); !strings.Contains(view, "decision on yay is not saved yet") {
		t.Errorf("modal does not warn about the held decision:\n%s", view)
	}
}

// TestRecordDecisionRefusalIsLogged399: a decision refused because the
// stored review changed records nothing and writes one activity-log and
// one error-log entry, like a refused Confirm/Publish (#399; moved from
// the Review screen with the save, #545).
func TestRecordDecisionRefusalIsLogged399(t *testing.T) {
	a, store := app545(t)
	store.review.ID = "yay@B" // a Fetch replaced the review on screen

	msg := a.recordDecisionCmd(decide545("yay", domain.ReviewApproved))()

	saved, ok := msg.(msgs.DecisionSavedMsg)
	var rce *review.ReviewChangedError
	if !ok || saved.Event != "approve" || !errors.As(saved.Err, &rce) {
		t.Fatalf("got %#v, want an approve DecisionSavedMsg with *review.ReviewChangedError", msg)
	}
	if store.review.Status != domain.ReviewPending {
		t.Fatalf("stored status = %q, want pending (nothing recorded)", store.review.Status)
	}
	const text = "review for yay changed while it was being viewed"
	if act := activityLog(t, a.deps.Config.ActivityLogPath); !strings.Contains(act, text) || !strings.Contains(act, "approve") {
		t.Fatalf("activity log = %q, want an approve entry containing %q", act, text)
	}
	found := false
	_ = filepath.WalkDir(a.deps.Config.RootPath, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path != a.deps.Config.ActivityLogPath {
			if b, rerr := os.ReadFile(path); rerr == nil && strings.Contains(string(b), text) {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Fatalf("no error-log entry containing %q", text)
	}
}

// TestRecordDecisionSuccessLogsNoRefusal399: an accepted decision is saved
// and logged, not as a refusal.
func TestRecordDecisionSuccessLogsNoRefusal399(t *testing.T) {
	a, store := app545(t)
	req := decide545("yay", domain.ReviewRejected)
	req.Rationale = "no"

	msg := a.recordDecisionCmd(req)()

	saved, ok := msg.(msgs.DecisionSavedMsg)
	if !ok || saved.Err != nil || saved.Event != "reject" || saved.Review == nil {
		t.Fatalf("got %#v, want a reject DecisionSavedMsg with the review and no error", msg)
	}
	if store.review.Status != domain.ReviewRejected {
		t.Fatalf("stored status = %q, want rejected", store.review.Status)
	}
	act := activityLog(t, a.deps.Config.ActivityLogPath)
	if strings.Contains(act, "changed while it was being viewed") || !strings.Contains(act, "no") {
		t.Fatalf("activity log = %q, want the rejection with its reason and no refusal", act)
	}
}

// TestDecisionSavedReachesReviewScreen545: the result goes to the Review
// screen that made the decision even when another screen is active.
func TestDecisionSavedReachesReviewScreen545(t *testing.T) {
	a, store := app545(t)
	a.review = screens.NewReviewScreen("yay", &fakeGitProviderOps{}, store, a.deps.Reviews, a.deps.Config)
	// The screen's load: its snapshot, then the review's diff (#404).
	var load tea.Cmd
	a.review, load = a.review.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay", Review: store.review}})
	a.review, _ = a.review.Update(load())
	a.review, _ = a.review.Update(tea.KeyMsg{Type: tea.KeyEnter}) // opens the Approve modal
	var cmd tea.Cmd
	a.review, cmd = a.review.Update(tea.KeyMsg{Type: tea.KeyEnter}) // confirms it
	if cmd == nil {
		t.Fatal("setup: no decision request")
	}
	if _, ok := cmd().(msgs.DecisionRequestedMsg); !ok {
		t.Fatal("setup: confirming did not request a decision")
	}
	if !a.review.Deciding() {
		t.Fatal("Review screen not waiting for its decision")
	}
	a.screen = msgs.ScreenDashboard

	a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve", Err: errors.New("save failed")})

	if a.review.Deciding() {
		t.Fatal("the result did not reach the Review screen")
	}
}

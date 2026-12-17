package ui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// One writer per package (#545, workflow.md note 16): a review decision
// (Approve or Reject) is never saved alongside another write to the same
// package. App.Update is the only place a writer starts, so the rule needs
// no locks:
//
//   - A decision whose package has the active operation is held, and
//     starts as soon as that operation ends, before the queue moves on
//     (drainQueueCmd).
//   - No operation starts while a decision is being saved.
//   - There is one decision at a time.
//
// A writer starts and ends in exactly four places: drainQueueCmd, the
// three operation result handlers, startDecision and onDecisionSaved. The
// two starts, drainQueueCmd and startDecision, bump the package's
// generation (#404, generations.go).

// decisionSlot is the one review decision the App holds or is saving.
// The zero value holds none. Like OperationsQueue, it is a value with a
// pointer inside: copies of App share the held request, which is safe
// because only the newest App is used.
type decisionSlot struct {
	// held is a decision waiting for its package's operation to end.
	held *msgs.DecisionRequestedMsg
	// saving is set while a decision's RecordDecision command runs.
	saving bool
	// savingPkg is the package of the decision being saved, while saving
	// is set: a writer in progress for it (#404).
	savingPkg domain.PackageName
	// quitAfter is set when a quit is waiting for the save to finish.
	quitAfter bool
}

// busy reports whether a decision is held or being saved.
func (d decisionSlot) busy() bool {
	return d.held != nil || d.saving
}

// decisionEvent is the activity-log event for a decision's status.
func decisionEvent(status domain.ReviewStatus) string {
	if status == domain.ReviewApproved {
		return "approve"
	}
	return "reject"
}

// packageBusy reports whether pkg has the active operation, and its kind.
func (a App) packageBusy(pkg domain.PackageName) (OperationKind, bool) {
	if a.ops.active == nil || a.ops.active.Pkg != pkg {
		return 0, false
	}
	return a.ops.active.Kind, true
}

// requestDecision handles a DecisionRequestedMsg: it refuses a second
// decision with a DecisionRefusedMsg (#554), holds one whose package has the active operation, and
// otherwise starts it.
func (a App) requestDecision(req msgs.DecisionRequestedMsg) (App, tea.Cmd) {
	if a.decision.busy() {
		// Not started, so nothing ends: a DecisionRefusedMsg, which never
		// reaches onDecisionSaved (#554).
		trace.Log(req.TraceCtx, "decision", "status", "refused", "reason", "busy", "pkg", req.Pkg)
		err := errors.New("another decision is still being saved; try again")
		event := decisionEvent(req.Status)
		return a, func() tea.Msg {
			return msgs.DecisionRefusedMsg{Pkg: req.Pkg, Err: err, Event: event, TraceCtx: req.TraceCtx}
		}
	}
	if kind, busy := a.packageBusy(req.Pkg); busy {
		trace.Log(req.TraceCtx, "decision", "status", "held", "pkg", req.Pkg, "op", kind.String())
		a.decision.held = &req
		return a.setToast(fmt.Sprintf("Saving your decision when %s finishes", kindTitle(kind)))
	}
	return a.startDecision(req)
}

// startDecision marks the slot saving and returns the command that saves
// req.
func (a App) startDecision(req msgs.DecisionRequestedMsg) (App, tea.Cmd) {
	a.decision.held = nil
	a.decision.saving = true
	a.decision.savingPkg = req.Pkg
	a.gens = a.gens.Bump(req.Pkg) // a writer starts (#404)
	return a, a.recordDecisionCmd(req)
}

// recordDecisionCmd saves req with RecordDecision and logs it: the activity
// log for a saved decision, and both logs for one that failed, whether
// refused because the review changed (#399) or not (#582).
func (a App) recordDecisionCmd(req msgs.DecisionRequestedMsg) tea.Cmd {
	engine := a.deps.Reviews
	cfg := a.deps.Config
	ctx := req.TraceCtx
	event := decisionEvent(req.Status)
	return func() tea.Msg {
		// failed logs a save that failed and returns its result. A refusal
		// because the review changed is logged like a refused
		// Confirm/Publish (#399); any other failure the same way (#582).
		failed := func(err error) tea.Msg {
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, event, string(req.Pkg), "status", "failed", "error", err.Error())
			_ = errorlog.Log(ctx, cfg.RootPath, event, fmt.Sprintf("%q: %s", req.Pkg, err.Error()))
			return msgs.DecisionSavedMsg{Pkg: req.Pkg, Err: err, Event: event, TraceCtx: ctx}
		}
		if engine == nil {
			return failed(errors.New("review engine unavailable"))
		}
		trace.Log(ctx, "store", "op", "RecordDecision", "status", req.Status, "pkg", req.Pkg)
		r, err := engine.RecordDecision(ctx, req.Pkg, req.Status, req.Rationale, req.ReviewerNotes, req.ReviewID)
		if err != nil {
			return failed(err)
		}
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, event, string(req.Pkg), "comment", decisionComment(r))
		return msgs.DecisionSavedMsg{Pkg: req.Pkg, Review: r, Event: event, TraceCtx: ctx}
	}
}

// onDecisionSaved frees the slot when a save's result arrives, then quits
// if a quit was waiting for it, or drains the queue.
func (a App) onDecisionSaved() (App, tea.Cmd) {
	pkg := a.decision.savingPkg
	a.decision.saving = false
	a.decision.savingPkg = ""
	if a.decision.quitAfter {
		return a, tea.Quit
	}
	a, queueCmd := a.drainQueueCmd()
	a, loadCmd := a.endWriter(pkg) // #404
	return a, tea.Batch(queueCmd, loadCmd)
}

// startHeldDecision starts the held decision if its package no longer has
// the active operation. started reports whether it did.
func (a App) startHeldDecision() (next App, cmd tea.Cmd, started bool) {
	req := a.decision.held
	if req == nil {
		return a, nil, false
	}
	if _, busy := a.packageBusy(req.Pkg); busy {
		return a, nil, false
	}
	next, cmd = a.startDecision(*req)
	return next, cmd, true
}

// decisionComment returns the free text recorded in the activity log for a
// decision: an approval's reviewer notes, or a rejection's reason. The two
// live in different fields (Review.ReviewerNotes vs Review.Rationale), so
// logging one field for both silently dropped every rejection reason.
func decisionComment(r *domain.Review) string {
	if r.Status == domain.ReviewRejected {
		return r.Rationale
	}
	return r.ReviewerNotes
}

// kindTitle is an operation kind as a toast names it: "Fetch".
func kindTitle(k OperationKind) string {
	s := k.String()
	return strings.ToUpper(s[:1]) + s[1:]
}

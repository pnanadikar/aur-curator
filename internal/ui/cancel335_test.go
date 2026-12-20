package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #335 — an OperationCancelledMsg is acted on only when it matches the
// active operation; a late or duplicate cancel must neither panic nor
// cancel a different operation.

// appWithActiveOp returns an App whose queue has op id active (Kind Build,
// Pkg "yay"), and its workspace root, where the log writer is open.
func appWithActiveOp(t *testing.T, id string) (App, string) {
	t.Helper()
	root := t.TempDir()
	applogtest.Open(t, root, false) // the writer is global: not parallel
	a := App{deps: Dependencies{Config: domain.WorkspaceConfig{RootPath: root}}}
	a.ops.Enqueue(Operation{ID: id, Kind: OpBuild, Pkg: "yay"})
	if _, ok := a.ops.Dequeue(); !ok || a.ops.active == nil {
		t.Fatal("setup: no active operation")
	}
	return a, root
}

func updateApp(t *testing.T, a App, msg tea.Msg) App {
	t.Helper()
	model, _ := a.Update(msg)
	next, ok := model.(App)
	if !ok {
		t.Fatalf("Update returned %T, want App", model)
	}
	return next
}

// activityLog is the activity record of the workspace at root, one line
// per INFO record (#601); the writer must be open on root.
func activityLog(t *testing.T, root string) string {
	t.Helper()
	return applogtest.Text(applogtest.Activity(t, root))
}

func TestOperationCancelledWithNoActiveOp(t *testing.T) {
	a := App{}

	next := updateApp(t, a, msgs.OperationCancelledMsg{OpID: "op-1"}) // panicked before #335

	if next.ops.active != nil {
		t.Fatal("no operation should become active")
	}
	if next.toast != "" {
		t.Fatalf("stale cancel must not toast, got %q", next.toast)
	}
}

func TestOperationCancelledForOtherOpIsIgnored(t *testing.T) {
	a, logPath := appWithActiveOp(t, "op-1")

	next := updateApp(t, a, msgs.OperationCancelledMsg{OpID: "op-2"})

	if next.ops.active == nil || next.ops.active.ID != "op-1" {
		t.Fatalf("active operation must stay op-1, got %+v", next.ops.active)
	}
	if next.toast != "" {
		t.Fatalf("stale cancel must not toast, got %q", next.toast)
	}
	if strings.Contains(activityLog(t, logPath), "cancelled") {
		t.Fatal("stale cancel must not be logged as a cancellation")
	}
}

func TestOperationCancelledForActiveOp(t *testing.T) {
	a, logPath := appWithActiveOp(t, "op-1")

	// With the operation's context, as executeOperation sends it: a record
	// written to it would reach the log (#609).
	next := updateApp(t, a, msgs.OperationCancelledMsg{OpID: "op-1", TraceCtx: context.Background()})

	if next.ops.active != nil {
		t.Fatalf("cancelled operation must be completed, still active: %+v", next.ops.active)
	}
	// The lane shows the cancel, not a toast (#580).
	if next.toast != "" {
		t.Fatalf("toast = %q, want none", next.toast)
	}
	if got := next.ops.LaneState(LaneBuild).Status; got != StatusCancelled {
		t.Fatalf("Build lane = %q, want cancelled", got)
	}
	// A cancel changed nothing: not activity (#609).
	if strings.Contains(activityLog(t, logPath), "cancelled") {
		t.Fatal("a cancellation is not activity (#609)")
	}
}

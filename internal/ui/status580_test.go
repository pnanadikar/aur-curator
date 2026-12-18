package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// statusLine580 is the App's last line, without styles or padding.
func statusLine580(a App) string {
	lines := strings.Split(ansi.Strip(a.View()), "\n")
	return strings.TrimRight(lines[len(lines)-1], " ")
}

// TestStatusBarAURCheck580: the status bar says "Checking the AUR…" from a
// package-list load until the check's answer, then Idle (#580).
func TestStatusBarAURCheck580(t *testing.T) {
	a := app404(t)
	a.width = 120
	if got := statusLine580(a); got != "Idle" {
		t.Fatalf("before a load: %q, want Idle", got)
	}
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}, TraceCtx: context.Background()})
	if got := statusLine580(a); got != "Checking the AUR…" {
		t.Errorf("while checking: %q, want %q", got, "Checking the AUR…")
	}
	a = updateApp(t, a, msgs.AURUpdateMsg{TraceCtx: context.Background()})
	if got := statusLine580(a); got != "Idle" {
		t.Errorf("after the answer: %q, want Idle", got)
	}
}

// TestStatusBarRunningOperation580: a running operation is in its lane,
// not the status bar: no ▶, no last result, and not Idle (#580).
func TestStatusBarRunningOperation580(t *testing.T) {
	a := app404(t)
	a.width = 120
	a.ops.Enqueue(Operation{ID: "op-1", Kind: OpFetch, Pkg: "yay"})
	a.ops.Enqueue(Operation{ID: "op-2", Kind: OpBuild, Pkg: "fd"})
	op, ok := a.ops.Dequeue()
	if !ok {
		t.Fatal("setup: nothing to dequeue")
	}
	a.ops.MarkStarted(op)
	if got := statusLine580(a); got != "1 queued" {
		t.Errorf("one running, one queued: %q, want %q", got, "1 queued")
	}
	a.ops.pending = nil
	if got := statusLine580(a); got != "" {
		t.Errorf("one running: %q, want an empty status bar", got)
	}
}

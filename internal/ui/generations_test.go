package ui

import (
	"context"
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #404 — generations: a snapshot load is accepted only if no writer for
// its package started after the load recorded its generation.

func TestGenerations(t *testing.T) {
	tests := []struct {
		name   string
		bumps  []domain.PackageName // before the load records
		after  []domain.PackageName // after the load records, before it arrives
		pkg    domain.PackageName
		accept bool
	}{
		{name: "zero value, no writer", pkg: "yay", accept: true},
		{name: "writers before the load only", bumps: []domain.PackageName{"yay", "yay"}, pkg: "yay", accept: true},
		{name: "a writer started during the load", after: []domain.PackageName{"yay"}, pkg: "yay", accept: false},
		{name: "two writers during the load", bumps: []domain.PackageName{"yay"}, after: []domain.PackageName{"yay", "yay"}, pkg: "yay", accept: false},
		{name: "a writer for another package", after: []domain.PackageName{"paru"}, pkg: "yay", accept: true},
		{name: "writers for both, yay's before the load", bumps: []domain.PackageName{"yay"}, after: []domain.PackageName{"paru"}, pkg: "yay", accept: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var g generations
			for _, p := range tt.bumps {
				g = g.Bump(p)
			}
			recorded := g.Current(tt.pkg)
			if want := uint64(countOf(tt.bumps, tt.pkg)); recorded != want {
				t.Errorf("Current = %d after %d bumps of %s", recorded, want, tt.pkg)
			}
			for _, p := range tt.after {
				g = g.Bump(p)
			}
			if got := g.Accept(tt.pkg, recorded); got != tt.accept {
				t.Errorf("Accept(%s, %d) = %v, want %v", tt.pkg, recorded, got, tt.accept)
			}
		})
	}
}

func countOf(pkgs []domain.PackageName, pkg domain.PackageName) int {
	n := 0
	for _, p := range pkgs {
		if p == pkg {
			n++
		}
	}
	return n
}

// TestGenerationsAcceptsSameGenerationInAnyOrder: two loads with no
// writer between them record the same generation, so both are accepted,
// whichever arrives first.
func TestGenerationsAcceptsSameGenerationInAnyOrder(t *testing.T) {
	g := generations{}.Bump("yay")
	first, second := g.Current("yay"), g.Current("yay")
	if !g.Accept("yay", second) || !g.Accept("yay", first) {
		t.Error("a load with no writer since it started was dropped")
	}
}

// TestGenerationsCopiesShare: like OperationsQueue, copies of App share
// the generations, so a bump in one is seen by the newest App.
func TestGenerationsCopiesShare(t *testing.T) {
	g := generations{}.Bump("yay")
	copied := g
	g.Bump("yay")
	if copied.Current("yay") != 2 {
		t.Errorf("copy's Current = %d, want 2", copied.Current("yay"))
	}
}

// TestOperationStartBumps404: drainQueueCmd bumps the generation of the
// operation it starts, and only of that package. A queued operation is
// not a writer yet.
func TestOperationStartBumps404(t *testing.T) {
	a, _ := app545(t)
	a.ops.Enqueue(Operation{ID: "yay", Kind: OpFetch, Pkg: "yay", TraceCtx: context.Background()})
	a.ops.Enqueue(Operation{ID: "paru", Kind: OpBuild, Pkg: "paru", TraceCtx: context.Background()})
	if a.gens.Current("yay") != 0 || a.gens.Current("paru") != 0 {
		t.Fatalf("queued operations bumped: yay %d, paru %d", a.gens.Current("yay"), a.gens.Current("paru"))
	}

	a, _ = a.drainQueueCmd()

	if a.ops.active == nil || a.ops.active.Pkg != "yay" {
		t.Fatalf("active = %+v, want yay", a.ops.active)
	}
	if got := a.gens.Current("yay"); got != 1 {
		t.Errorf("yay's generation = %d after its operation started, want 1", got)
	}
	if got := a.gens.Current("paru"); got != 0 {
		t.Errorf("paru's generation = %d while still queued, want 0", got)
	}
}

// TestOperationEndDoesNotBump404: an operation's result, however it ends,
// leaves its package's generation alone; the next operation's start bumps
// its own package.
func TestOperationEndDoesNotBump404(t *testing.T) {
	ends := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "yay"},
		"failed":    msgs.OperationFailedMsg{OpID: "yay", Kind: "fetch", Err: errors.New("network"), TraceCtx: context.Background()},
		"cancelled": msgs.OperationCancelledMsg{OpID: "yay", TraceCtx: context.Background()},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			a, _ := app545(t)
			a.ops.Enqueue(Operation{ID: "yay", Kind: OpFetch, Pkg: "yay", TraceCtx: context.Background()})
			a.ops.Enqueue(Operation{ID: "paru", Kind: OpBuild, Pkg: "paru", TraceCtx: context.Background()})
			a, _ = a.drainQueueCmd()

			a = updateApp(t, a, end)

			if got := a.gens.Current("yay"); got != 1 {
				t.Errorf("yay's generation = %d after its operation ended, want 1", got)
			}
			if a.ops.active == nil || a.ops.active.Pkg != "paru" {
				t.Fatalf("next operation did not start: %+v", a.ops.active)
			}
			if got := a.gens.Current("paru"); got != 1 {
				t.Errorf("paru's generation = %d after its operation started, want 1", got)
			}
		})
	}
}

// TestDecisionStartBumps404: a decision's save bumps its package's
// generation when it begins. A held decision bumps only when it starts,
// and its save's result does not bump.
func TestDecisionStartBumps404(t *testing.T) {
	t.Run("started at once", func(t *testing.T) {
		a, _ := app545(t)
		a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
		if !a.decision.saving {
			t.Fatal("decision not saving")
		}
		if got := a.gens.Current("yay"); got != 1 {
			t.Errorf("yay's generation = %d after its decision's save began, want 1", got)
		}

		a = updateApp(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
		if got := a.gens.Current("yay"); got != 1 {
			t.Errorf("yay's generation = %d after the save ended, want 1", got)
		}
	})

	t.Run("held, then started", func(t *testing.T) {
		a, _ := app545(t)
		a.ops.Enqueue(Operation{ID: "yay", Kind: OpFetch, Pkg: "yay", TraceCtx: context.Background()})
		a, _ = a.drainQueueCmd() // the operation's start: 1

		a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
		if a.decision.held == nil {
			t.Fatal("decision not held")
		}
		if got := a.gens.Current("yay"); got != 1 {
			t.Errorf("yay's generation = %d while the decision is held, want 1", got)
		}

		a = updateApp(t, a, msgs.OperationCompletedMsg{OpID: "yay"})
		if !a.decision.saving {
			t.Fatal("held decision did not start")
		}
		if got := a.gens.Current("yay"); got != 2 {
			t.Errorf("yay's generation = %d after the held decision started, want 2", got)
		}
	})

	t.Run("refused second decision", func(t *testing.T) {
		a, _ := app545(t)
		a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
		a = updateApp(t, a, decide545("paru", domain.ReviewRejected))
		if got := a.gens.Current("paru"); got != 0 {
			t.Errorf("paru's generation = %d after its decision was refused, want 0", got)
		}
	})
}

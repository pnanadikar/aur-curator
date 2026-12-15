package ui

import (
	"context"
	"strings"
	"testing"
)

// A request refused as already queued has its context cancelled; the
// queued one keeps its own (#577).
func TestAlreadyQueuedCancels577(t *testing.T) {
	var cancelled []bool
	orig := withCancel
	t.Cleanup(func() { withCancel = orig })
	withCancel = func(parent context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := orig(parent)
		i := len(cancelled)
		cancelled = append(cancelled, false)
		return ctx, func() { cancelled[i] = true; cancel() }
	}

	a := newApp532(t)
	op := Operation{ID: "fetch:foo", Kind: OpFetch, Pkg: "foo", TraceCtx: context.Background()}
	a, _ = a.enqueueRequest(op)
	a, _ = a.enqueueRequest(op)

	if len(cancelled) != 2 {
		t.Fatalf("%d contexts made, want 2", len(cancelled))
	}
	if cancelled[0] {
		t.Error("the queued request's context was cancelled")
	}
	if !cancelled[1] {
		t.Error("the refused request's context was not cancelled")
	}
	if !strings.Contains(a.toast, "Already queued: foo") {
		t.Errorf("toast %q, want the Already queued toast", a.toast)
	}
}

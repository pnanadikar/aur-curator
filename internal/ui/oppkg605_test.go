package ui

import (
	"context"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestSnapshotLoadTrace605: a snapshot load's error records carry a
// trace, its op and the package (finding 2: they had no trace). Without
// a trace the load starts its own "load" trace; under the Dashboard's
// it keeps that one and adds the package.
func TestSnapshotLoadTrace605(t *testing.T) {
	refresh := trace.Start(context.Background(), "refresh")
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		wantOp string
		sameAs context.Context
	}{
		{"no trace", context.Background(), "load", nil},
		{"nil", nil, "load", nil},
		{"the Dashboard's", refresh, "refresh", refresh},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := app404(t) // opens the log on its own root
			root := a.deps.Config.RootPath
			msg := a.loadSnapshotCmd(tc.ctx, "yay")()
			l, ok := msg.(msgs.SnapshotLoadedMsg)
			if !ok || len(l.Snapshot.Failures()) == 0 {
				t.Fatalf("load = %#v, want a snapshot with failed reads", msg)
			}
			a, _ = a.onSnapshotLoaded(l) // the App logs the failure (#607)
			recs := applogtest.Errors(t, root)
			if len(recs) == 0 {
				t.Fatal("no error record from the failed reads")
			}
			for _, r := range recs {
				if r.Str("trace") == "" || r.Str("op") != tc.wantOp || r.Str("pkg") != "yay" {
					t.Errorf("record %v: want a trace, op %q, pkg yay", r, tc.wantOp)
				}
				if id, _ := trace.IDFromContext(tc.sameAs); tc.sameAs != nil && r.Str("trace") != id {
					t.Errorf("record %v: want the Dashboard's trace %q", r, id)
				}
			}
		})
	}
}

// TestOperationPackage605: an operation's context names its package once
// queued, whichever screen started it and whether or not its context
// did.
func TestOperationPackage605(t *testing.T) {
	a := app404(t)
	a, _ = a.enqueueRequest(Operation{ID: "yay", Kind: OpFetch, Pkg: "yay",
		TraceCtx: trace.Start(context.Background(), "fetch")})
	if a.ops.active == nil {
		t.Fatal("no active operation")
	}
	if f := trace.Fields(a.ops.active.TraceCtx); f.Trace == "" || f.Op != "fetch" || f.Pkg != "yay" {
		t.Errorf("operation context = %+v, want a trace, op fetch, pkg yay", f)
	}
}

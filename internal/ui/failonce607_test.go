package ui

import (
	"context"
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestSnapshotFailureLoggedOnce607: a package's failed read is written to
// the error log when an accepted load first sees it and when it changes,
// not on every load; a clean load clears it, so the same failure after it
// is new again (finding 1 of the v2 logs, #607).
func TestSnapshotFailureLoggedOnce607(t *testing.T) {
	a := app404(t)
	root := a.deps.Config.RootPath
	boom, other := errors.New("boom"), errors.New("other")
	steps := []struct {
		name    string
		head    error
		records int // error records so far
	}{
		{"first failure", boom, 1},
		{"same failure", boom, 1},
		{"changed failure", other, 2},
		{"clean", nil, 2},
		{"failure again", other, 3},
	}
	for _, s := range steps {
		ctx := trace.WithPackage(trace.Start(context.Background(), "load"), "yay")
		snap := pkgstate.Snapshot{Pkg: "yay", HeadErr: s.head}
		a, _ = a.onSnapshotLoaded(msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: a.gens.Current("yay"), Snapshot: snap, TraceCtx: ctx})
		if n := len(applogtest.Errors(t, root)); n != s.records {
			t.Fatalf("%s: %d error records, want %d: %s", s.name, n, s.records, applogtest.Text(applogtest.Errors(t, root)))
		}
	}
	for _, r := range applogtest.Errors(t, root) {
		if r.Str("msg") != "state not read" || r.Str("pkg") != "yay" || r.Str("op") != "load" {
			t.Errorf("record %v: want \"state not read\" for yay under its load", r)
		}
	}
}

// TestDroppedLoadTraced607: a load whose generation is stale is dropped,
// and its trace record says so under the load's own trace and package
// (it was written on context.Background(), so never, #605).
func TestDroppedLoadTraced607(t *testing.T) {
	a := app404(t)
	root := a.deps.Config.RootPath
	applogtest.Open(t, root, true) // the debug log: trace records
	ctx := trace.WithPackage(trace.Start(context.Background(), "load"), "yay")
	stale := a.gens.Current("yay")
	a.gens = a.gens.Bump("yay") // a writer started: the load is stale
	a, _ = a.onSnapshotLoaded(msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: stale, TraceCtx: ctx})

	id, _ := trace.IDFromContext(ctx)
	for _, r := range applogtest.Records(t, applog.DebugPath(root)) {
		if r.Str("msg") == "snapshot" && r.Str("status") == "dropped" {
			if r.Str("trace") != id || r.Str("pkg") != "yay" {
				t.Errorf("dropped record %v: want trace %s, pkg yay", r, id)
			}
			return
		}
	}
	t.Fatal("no dropped record in the debug log")
}

package ui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The App starts every snapshot load (#404, developer-guide.md § Who
// Loads, and When). A screen asks with msgs.SnapshotWantedMsg; the App
// loads the package unless a writer for it is in progress, and forwards
// the result, msgs.SnapshotLoadedMsg, only if its generation is still
// current (generations.go).
//
// While a writer for the package is in progress, the package is marked
// wanted and loaded when the writer ends (endWriter, called where each
// writer ends). The screen meanwhile gets the package's last accepted
// snapshot, if there is one: a snapshot taken when no writer was
// changing the package, from before this writer started. So Package
// Details opened during a Build shows the package as it was, as the
// Dashboard does, rather than waiting for the Build.
//
// A dropped load is not retried here: each screen asks again after any
// result for its package.
//
// The App also remembers every accepted snapshot, so a Dashboard Refresh
// during a Build shows the building package as it was, and reloads it
// when the Build ends.

// snapshotLoads is the App's bookkeeping for snapshot loads. Like
// generations, it is a value with maps inside: copies of App share them,
// which is safe because only the newest App is used. The zero value is
// ready to use.
type snapshotLoads struct {
	// wanted holds the packages asked for while a writer for them was in
	// progress.
	wanted map[domain.PackageName]bool
	// last is each package's last accepted snapshot.
	last map[domain.PackageName]pkgstate.Snapshot
}

// markWanted records that pkg is to be loaded when its writer ends.
func (l snapshotLoads) markWanted(pkg domain.PackageName) snapshotLoads {
	if l.wanted == nil {
		l.wanted = make(map[domain.PackageName]bool)
	}
	l.wanted[pkg] = true
	return l
}

// remember records s as pkg's last accepted snapshot.
func (l snapshotLoads) remember(s pkgstate.Snapshot) snapshotLoads {
	if l.last == nil {
		l.last = make(map[domain.PackageName]pkgstate.Snapshot)
	}
	l.last[s.Pkg] = s
	return l
}

// writerInProgress reports whether a writer for pkg is in progress: its
// operation is the active one, or its decision is being saved. A queued
// operation or a held decision is not a writer yet.
func (a App) writerInProgress(pkg domain.PackageName) bool {
	if _, busy := a.packageBusy(pkg); busy {
		return true
	}
	return a.decision.saving && a.decision.savingPkg == pkg
}

// wantSnapshot handles a SnapshotWantedMsg: it starts the load, or marks
// the package wanted while a writer for it is in progress and hands the
// screens its last accepted snapshot meanwhile.
func (a App) wantSnapshot(msg msgs.SnapshotWantedMsg) (App, tea.Cmd) {
	ctx := trace.WithPackage(msg.TraceCtx, msg.Pkg) // a nil ctx becomes Background; #605
	if !a.writerInProgress(msg.Pkg) {
		return a, a.loadSnapshotCmd(ctx, msg.Pkg)
	}
	trace.Log(ctx, "snapshot", "status", "wanted")
	a.loads = a.loads.markWanted(msg.Pkg)
	if s, ok := a.loads.last[msg.Pkg]; ok {
		return a.deliverSnapshot(s)
	}
	return a, nil
}

// endWriter is called where a writer for pkg ends, after the queue has
// been drained: if pkg is wanted and no new writer for it has just
// started, its load starts now.
func (a App) endWriter(pkg domain.PackageName) (App, tea.Cmd) {
	if !a.loads.wanted[pkg] || a.writerInProgress(pkg) {
		return a, nil
	}
	delete(a.loads.wanted, pkg)
	return a, a.loadSnapshotCmd(context.Background(), pkg)
}

// loadSnapshotCmd returns the tea.Cmd that loads pkg's snapshot. It
// records the generation now, copies everything else it needs, and never
// reads the model (developer-guide.md § Generations). The load runs under
// ctx's trace, or a "load" trace of its own when ctx has none, and names
// pkg (#605: without one, its error records had no trace, finding 2).
func (a App) loadSnapshotCmd(ctx context.Context, pkg domain.PackageName) tea.Cmd {
	if ctx == nil {
		ctx = context.Background()
	}
	gen := a.gens.Current(pkg)
	src := pkgstate.Sources{
		Reviews: a.deps.ReviewDB,
		Builds:  a.deps.BuildDB,
		Git:     a.deps.Git,
	}
	return func() tea.Msg {
		ctx := ctx
		if _, ok := trace.IDFromContext(ctx); !ok {
			ctx = trace.Start(ctx, "load")
		}
		ctx = trace.WithPackage(ctx, pkg)
		return msgs.SnapshotLoadedMsg{Pkg: pkg, Gen: gen, Snapshot: pkgstate.Load(ctx, src, pkg), TraceCtx: ctx}
	}
}

// onSnapshotLoaded handles a load's result: dropped if a writer for its
// package started since the load was created, otherwise remembered and
// forwarded. This check is the only one: screens never see a dropped
// snapshot (developer-guide.md § Where the Check Happens).
func (a App) onSnapshotLoaded(msg msgs.SnapshotLoadedMsg) (App, tea.Cmd) {
	if !a.gens.Accept(msg.Pkg, msg.Gen) {
		trace.Log(msg.TraceCtx, "snapshot", "status", "dropped",
			"gen", msg.Gen, "current", a.gens.Current(msg.Pkg))
		return a, nil
	}
	// A failure is logged when it appears or changes, not on every load
	// (#607): the previous accepted snapshot's failure was logged then.
	prev := a.loads.last[msg.Pkg]
	if key := msg.Snapshot.FailureKey(); key != "" && key != prev.FailureKey() {
		pkgstate.LogFailures(msg.TraceCtx, msg.Snapshot)
	} else if key != "" {
		trace.Log(msg.TraceCtx, "snapshot", "failure", "logged-before")
	}
	a.loads = a.loads.remember(msg.Snapshot)
	return a.deliverSnapshot(msg.Snapshot)
}

// deliverSnapshot forwards an accepted snapshot to the screens that take
// snapshots, whichever screen is active; each takes only its own
// packages.
func (a App) deliverSnapshot(s pkgstate.Snapshot) (App, tea.Cmd) {
	msg := msgs.SnapshotLoadedMsg{Pkg: s.Pkg, Gen: a.gens.Current(s.Pkg), Snapshot: s}
	var dc, bc, rc tea.Cmd
	a.detail, dc = a.detail.Update(msg)
	a.dashboard, bc = a.dashboard.Update(msg)
	a.review, rc = a.review.Update(msg)
	return a, tea.Batch(dc, bc, rc)
}

// handleSnapshots is update's stage for snapshot loads (#404): it
// handles both snapshot messages, which stop here. done reports that.
func (a App) handleSnapshots(msg tea.Msg) (App, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case msgs.SnapshotWantedMsg:
		next, cmd := a.wantSnapshot(msg)
		return next, cmd, true
	case msgs.SnapshotLoadedMsg:
		next, cmd := a.onSnapshotLoaded(msg)
		return next, cmd, true
	}
	return a, nil, false
}

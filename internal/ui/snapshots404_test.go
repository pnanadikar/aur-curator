package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// #404 — the App starts every snapshot load: it loads a wanted package
// unless a writer for it is in progress, loads it when the writer ends,
// and forwards a result only if its generation is still current
// (snapshots.go).

// app404 is app545's App with a Dashboard, Package Details showing "yay",
// and no toast timers, so every command a test runs returns at once.
func app404(t *testing.T) App {
	t.Helper()
	a, _ := app545(t)
	a.after = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }
	a.dashboard = screens.NewDashboardModel(a.deps)
	a.detail = screens.NewPackageDetailModel(a.deps)
	a.detail, _ = a.detail.Update(screens.PackageSelectedMsg{Pkg: "yay"})
	return a
}

// run404 runs cmd, and every command it batches, and returns their
// messages. Snapshot loads read through the App's dependencies, which in
// these tests have no stores: they finish at once.
func run404(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, run404(c)...)
		}
		return out
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

// loaded404 returns the SnapshotLoadedMsgs among msgs.
func loaded404(ms []tea.Msg) []msgs.SnapshotLoadedMsg {
	var out []msgs.SnapshotLoadedMsg
	for _, m := range ms {
		if l, ok := m.(msgs.SnapshotLoadedMsg); ok {
			out = append(out, l)
		}
	}
	return out
}

func want404(pkg domain.PackageName) msgs.SnapshotWantedMsg {
	return msgs.SnapshotWantedMsg{Pkg: pkg, TraceCtx: context.Background()}
}

// start404 makes an operation of kind for pkg the active one, as
// drainQueueCmd starts it (bumping the generation).
func start404(t *testing.T, a App, kind OperationKind, pkg domain.PackageName) App {
	t.Helper()
	a.ops.Enqueue(Operation{ID: string(pkg), Kind: kind, Pkg: pkg, TraceCtx: context.Background()})
	a, _ = a.drainQueueCmd()
	if !a.writerInProgress(pkg) {
		t.Fatalf("setup: no writer for %s", pkg)
	}
	return a
}

func TestSnapshotWantedLoads404(t *testing.T) {
	a := app404(t)
	a.gens = a.gens.Bump("yay").Bump("yay")

	a, cmd := updateCmd545(t, a, want404("yay"))

	got := loaded404(run404(cmd))
	if len(got) != 1 || got[0].Pkg != "yay" || got[0].Gen != 2 {
		t.Fatalf("loads = %+v, want one load of yay recording generation 2", got)
	}
	if a.loads.wanted["yay"] {
		t.Error("yay marked wanted with no writer in progress")
	}
}

// TestSnapshotWantedDuringWriter404: while a writer for the package runs,
// nothing is loaded; the package is wanted and loaded when the writer
// ends, however it ends.
func TestSnapshotWantedDuringWriter404(t *testing.T) {
	ends := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "yay"},
		"failed":    msgs.OperationFailedMsg{OpID: "yay", Kind: "build", Err: errors.New("makepkg"), TraceCtx: context.Background()},
		"cancelled": msgs.OperationCancelledMsg{OpID: "yay", TraceCtx: context.Background()},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			a := start404(t, app404(t), OpBuild, "yay")

			a, cmd := updateCmd545(t, a, want404("yay"))
			if got := loaded404(run404(cmd)); len(got) != 0 {
				t.Fatalf("loaded during the writer: %+v", got)
			}
			if !a.loads.wanted["yay"] {
				t.Fatal("yay not marked wanted")
			}

			a, cmd = updateCmd545(t, a, end)

			got := loaded404(run404(cmd))
			var yay []msgs.SnapshotLoadedMsg
			for _, l := range got {
				if l.Pkg == "yay" {
					yay = append(yay, l)
				}
			}
			if len(yay) == 0 {
				t.Fatal("yay not loaded when its writer ended")
			}
			for _, l := range yay {
				if !a.gens.Accept("yay", l.Gen) {
					t.Errorf("the writer-end load recorded a stale generation %d", l.Gen)
				}
			}
			if a.loads.wanted["yay"] {
				t.Error("yay still wanted after its load started")
			}
		})
	}
}

// TestSnapshotWantedOtherPackage404: a writer for another package does not
// hold a load back.
func TestSnapshotWantedOtherPackage404(t *testing.T) {
	a := start404(t, app404(t), OpBuild, "paru")
	_, cmd := updateCmd545(t, a, want404("yay"))
	if got := loaded404(run404(cmd)); len(got) != 1 || got[0].Pkg != "yay" {
		t.Fatalf("loads = %+v, want one load of yay", got)
	}
}

// TestSnapshotWantedHeldDecision404: when the operation ends and the held
// decision for the same package starts, the package stays wanted, and is
// loaded when the decision is saved.
func TestSnapshotWantedHeldDecision404(t *testing.T) {
	a := start404(t, app404(t), OpFetch, "yay")
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a = updateApp(t, a, want404("yay"))

	a, cmd := updateCmd545(t, a, msgs.OperationCompletedMsg{OpID: "yay"})
	if !a.decision.saving {
		t.Fatal("setup: held decision did not start")
	}
	for _, l := range loaded404(runLoads404(cmd)) {
		if l.Pkg == "yay" {
			t.Fatalf("yay loaded while its decision is saving")
		}
	}
	if !a.loads.wanted["yay"] {
		t.Fatal("yay no longer wanted while its decision is saving")
	}

	a, cmd = updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	got := loaded404(runLoads404(cmd))
	if len(got) == 0 || got[0].Pkg != "yay" || !a.gens.Accept("yay", got[0].Gen) {
		t.Fatalf("loads after the save = %+v, want a current load of yay", got)
	}
}

// runLoads404 runs only the snapshot loads in cmd. The commands from an
// operation result also save the decision (RecordDecision), which these
// tests do not need run.
func runLoads404(cmd tea.Cmd) []tea.Msg {
	var out []tea.Msg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		switch m := msg.(type) {
		case tea.BatchMsg:
			for _, cc := range m {
				walk(cc)
			}
		case msgs.SnapshotLoadedMsg:
			out = append(out, m)
		}
	}
	walk(cmd)
	return out
}

// TestSnapshotWantedDuringDecision404: a decision being saved is a writer.
func TestSnapshotWantedDuringDecision404(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	a, cmd := updateCmd545(t, a, want404("yay"))
	if got := loaded404(run404(cmd)); len(got) != 0 {
		t.Fatalf("loaded while the decision is saving: %+v", got)
	}
	if !a.loads.wanted["yay"] {
		t.Fatal("yay not wanted while its decision is saving")
	}
}

// TestSnapshotLastAcceptedDuringWriter404: while a writer runs, Package
// Details gets the package's last accepted snapshot at once.
func TestSnapshotLastAcceptedDuringWriter404(t *testing.T) {
	a := app404(t)
	old := pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{Status: domain.ReviewApproved}, IsMerged: true, Head: "h"}
	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: a.gens.Current("yay"), Snapshot: old})
	a.detail, _ = a.detail.Update(screens.PackageSelectedMsg{Pkg: "yay"}) // arrive again: no snapshot shown
	a = start404(t, a, OpBuild, "yay")

	a = updateApp(t, a, want404("yay"))

	if !a.loads.wanted["yay"] {
		t.Fatal("yay not wanted")
	}
	if got := a.detail.Snapshot(); got.Pkg != "yay" || got.Head != "h" {
		t.Fatalf("Package Details snapshot = %+v, want the last accepted one", got)
	}
}

// TestSnapshotGenerationCheck404: a result whose generation is current is
// forwarded and remembered; one recorded before a writer started is
// dropped, and no screen sees it.
func TestSnapshotGenerationCheck404(t *testing.T) {
	a := app404(t)
	stale := a.gens.Current("yay")
	a = start404(t, a, OpBuild, "yay")
	a = updateApp(t, a, msgs.OperationCompletedMsg{OpID: "yay"})

	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: stale, Snapshot: pkgstate.Snapshot{Pkg: "yay", Head: "stale"}})
	if got := a.detail.Snapshot(); got.Head == "stale" {
		t.Fatal("a stale snapshot reached Package Details")
	}
	if _, ok := a.loads.last["yay"]; ok {
		t.Fatal("a stale snapshot was remembered")
	}

	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: a.gens.Current("yay"), Snapshot: pkgstate.Snapshot{Pkg: "yay", Head: "fresh"}})
	if got := a.detail.Snapshot(); got.Head != "fresh" {
		t.Fatalf("Package Details snapshot = %+v, want the current one", got)
	}
	if a.loads.last["yay"].Head != "fresh" {
		t.Error("the accepted snapshot was not remembered")
	}
}

// TestSnapshotLoadCapturesRace404: a load's command captures what it
// needs when it is created, so running it while Update handles messages
// is race-free (run with -race).
func TestSnapshotLoadCapturesRace404(t *testing.T) {
	a := app404(t)
	cmd := a.loadSnapshotCmd(context.Background(), "yay")

	var wg sync.WaitGroup
	wg.Add(1)
	var msg tea.Msg
	go func() {
		defer wg.Done()
		msg = cmd()
	}()
	for i := 0; i < 50; i++ {
		a = start404(t, a, OpFetch, "yay")
		a = updateApp(t, a, msgs.OperationCompletedMsg{OpID: "yay"})
		a = updateApp(t, a, want404("yay"))
	}
	wg.Wait()

	l, ok := msg.(msgs.SnapshotLoadedMsg)
	if !ok || l.Gen != 0 {
		t.Fatalf("load result = %#v, want generation 0", msg)
	}
	if a.gens.Accept("yay", l.Gen) {
		t.Error("a load that overlapped 50 writers was accepted")
	}
}

// TestDecisionSavedReloadsDetail404: a decision's result reaches Package
// Details, which asks for its package's snapshot again.
func TestDecisionSavedReloadsDetail404(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	_, cmd := updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"})
	for _, m := range run404(cmd) {
		if w, ok := m.(msgs.SnapshotWantedMsg); ok && w.Pkg == "yay" {
			return
		}
	}
	t.Error("Package Details did not ask for yay's snapshot after the decision")
}

// TestStatusWarning404: the status bar names packages whose last
// snapshot had a failed read, beside the skipped ones, as one warning
// (tui-dashboard-wireframe.md § 7).
func TestStatusWarning404(t *testing.T) {
	tests := []struct {
		name            string
		skipped, failed []domain.PackageName
		want            string
	}{
		{"neither", nil, nil, ""},
		{"skipped only", []domain.PackageName{"x"}, nil, "1 package not loaded (see the error log): x"},
		{"failed only", nil, []domain.PackageName{"a", "b"}, "Could not read: a, b (see the error log)"},
		{"failed, more than three", nil, []domain.PackageName{"a", "b", "c", "d"}, "Could not read: a, b, c, +1 more (see the error log)"},
		{"both", []domain.PackageName{"x"}, []domain.PackageName{"a"}, "1 package not loaded (see the error log): x; could not read: a (see the error log)"},
	}
	for _, tt := range tests {
		if got := statusWarning(tt.skipped, tt.failed, false, nil); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestStatusBarNamesFailedReads404: a package's failed read reaches the
// status bar on any screen, and leaves it when a later snapshot reads
// everything.
func TestStatusBarNamesFailedReads404(t *testing.T) {
	a := app404(t)
	a.width = 200
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"units", "yay"}, TraceCtx: context.Background()})
	broken := pkgstate.Snapshot{Pkg: "units", Review: &domain.Review{Status: domain.ReviewPending}, HeadErr: errors.New("not a git repository")}
	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "units", Snapshot: broken})
	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay"}})
	lastLine := func() string {
		lines := strings.Split(a.View(), "\n")
		return lines[len(lines)-1]
	}
	if got, want := lastLine(), "⚠ Could not read: units (see the error log)"; !strings.Contains(got, want) {
		t.Errorf("status bar = %q, want %q", got, want)
	}
	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "units", Snapshot: pkgstate.Snapshot{Pkg: "units"}})
	if got := lastLine(); strings.Contains(got, "Could not read") {
		t.Errorf("status bar = %q after units read cleanly", got)
	}
}

// TestDecisionSavedReloadsDashboard404: a decision's result reaches the
// Dashboard, which asks for the package's snapshot again.
func TestDecisionSavedReloadsDashboard404(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"paru"}, TraceCtx: context.Background()})
	a = updateApp(t, a, decide545("paru", domain.ReviewApproved))
	_, cmd := updateCmd545(t, a, msgs.DecisionSavedMsg{Pkg: "paru", Event: "approve"})
	for _, m := range run404(cmd) {
		if w, ok := m.(msgs.SnapshotWantedMsg); ok && w.Pkg == "paru" {
			return
		}
	}
	t.Error("the Dashboard did not ask for paru's snapshot after the decision")
}

// TestRefreshDuringWriter404: Refresh during a Build gives the Dashboard
// the building package's last accepted snapshot at once, and reloads the
// package when the Build ends.
func TestRefreshDuringWriter404(t *testing.T) {
	a := app404(t)
	a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}, TraceCtx: context.Background()})
	before := pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{Status: domain.ReviewApproved}, IsMerged: true, Head: "h"}
	a = updateApp(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: before})
	a = start404(t, a, OpBuild, "yay")

	a, cmd := updateCmd545(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}, TraceCtx: context.Background()})
	for _, m := range run404(cmd) {
		if w, ok := m.(msgs.SnapshotWantedMsg); ok {
			a = updateApp(t, a, w)
		}
	}
	if !a.loads.wanted["yay"] {
		t.Fatal("yay not wanted during its Build")
	}
	if !strings.Contains(a.dashboard.View(), "Merged") {
		t.Errorf("Dashboard during the Build:\n%s", a.dashboard.View())
	}
	_, cmd = updateCmd545(t, a, msgs.OperationCompletedMsg{OpID: "yay"})
	if got := loaded404(runLoads404(cmd)); len(got) == 0 || got[0].Pkg != "yay" {
		t.Errorf("loads at the Build's end = %+v, want yay", got)
	}
}

// TestSnapshotReachesReviewScreen404: an accepted snapshot reaches the
// Review screen, which loads its review's diff.
func TestSnapshotReachesReviewScreen404(t *testing.T) {
	a := app404(t)
	a.review = screens.NewReviewScreen("yay", a.deps.Git, a.deps.ReviewDB, a.deps.Reviews, a.deps.Config)
	snap := pkgstate.Snapshot{Pkg: "yay", Review: &domain.Review{ID: "yay@1", Status: domain.ReviewPending}}
	_, cmd := updateCmd545(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Gen: a.gens.Current("yay"), Snapshot: snap})
	for _, m := range run404(cmd) {
		if fmt.Sprintf("%T", m) == "screens.reviewLoadedMsg" {
			return
		}
	}
	t.Error("the Review screen did not load the snapshot's review")
}

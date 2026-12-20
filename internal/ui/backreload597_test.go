package ui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// detail597 is a Package Details for "foo" in one of three states.
// "loading": its load has not come back. "failed": no Git, so its load
// fails. "loaded": its load and snapshot are in.
func detail597(t *testing.T, state string) screens.PackageDetailModel {
	t.Helper()
	d := Dependencies{}
	d.Config.RootPath = t.TempDir()
	if state == "loaded" {
		d.Git = &fakeGitProviderOps{}
	}
	m, _ := screens.NewPackageDetailModel(d).Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m, cmd := m.Update(screens.PackageSelectedMsg{Pkg: "foo"})
	if state == "loading" {
		return m
	}
	for _, msg := range drain590(cmd) {
		if _, ok := msg.(msgs.SnapshotWantedMsg); ok {
			continue
		}
		m, _ = m.Update(msg)
	}
	if state == "loaded" {
		m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "foo", Snapshot: pkgstate.Snapshot{Pkg: "foo"}})
	}
	if got, want := m.Loaded(), state == "loaded"; got != want {
		t.Fatalf("%s: Loaded() = %v", state, got)
	}
	return m
}

// back597 puts d behind Repository Status in the history and sends Back.
func back597(t *testing.T, d screens.PackageDetailModel, changed bool) (App, []tea.Msg) {
	t.Helper()
	a := newApp532(t)
	a.detail = d
	a.screen = msgs.ScreenRepositoryStatus
	a.history = []msgs.Screen{msgs.ScreenDashboard, msgs.ScreenPackageDetail}
	m, cmd := a.Update(msgs.BackMsg{Changed: changed})
	a = m.(App)
	if a.screen != msgs.ScreenPackageDetail || !slices.Equal(a.history, []msgs.Screen{msgs.ScreenDashboard}) {
		t.Fatalf("screen %v history %v", a.screen, a.history)
	}
	return a, drain590(cmd)
}

// Back to a Package Details left while loading, or after a failed load,
// loads it again: its own load and its snapshot (#597).
func TestBackReloadsUnloadedDetail597(t *testing.T) {
	for _, state := range []string{"loading", "failed"} {
		a, out := back597(t, detail597(t, state), false)
		// One "load" trace for the screen's load and its snapshot (#605).
		if !slices.ContainsFunc(out, func(m tea.Msg) bool {
			w, ok := m.(msgs.SnapshotWantedMsg)
			f := trace.Fields(w.TraceCtx)
			return ok && w.Pkg == "foo" && f.Trace != "" && f.Op == "load" && f.Pkg == "foo"
		}) {
			t.Errorf("%s: no load started: %#v", state, out)
		}
		if a.detail.Loaded() || !strings.Contains(a.detail.View(), "Loading foo…") {
			t.Errorf("%s: not loading again:\n%s", state, a.detail.View())
		}
	}
}

// The reload keeps a change reported by the screen left, so Package
// Details still reports it on its own Back (#597).
func TestBackReloadKeepsChanged597(t *testing.T) {
	a, _ := back597(t, detail597(t, "loading"), true)
	_, cmd := a.detail.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil || cmd() != (msgs.BackMsg{Changed: true}) {
		t.Fatal("Changed lost by the reload")
	}
}

// A loaded Package Details is not reloaded by Back: unchanged (#597).
func TestBackKeepsLoadedDetail597(t *testing.T) {
	a, out := back597(t, detail597(t, "loaded"), false)
	if slices.Contains(out, tea.Msg(msgs.SnapshotWantedMsg{Pkg: "foo"})) {
		t.Errorf("reloaded: %#v", out)
	}
	if !a.detail.Loaded() {
		t.Error("no longer loaded")
	}
}

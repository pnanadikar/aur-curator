package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// TestLeavingAbandonsGates658: Enter, then b: the check starts before the
// navigation arrives, and its result goes to the new screen. Back on the
// first one, the gate must not wait for it, holding every key. A key that
// acts returns a command; a held one returns none.
func TestLeavingAbandonsGates658(t *testing.T) {
	key := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	// Built at HEAD: both b and c are available.
	snap := pkgstate.Snapshot{
		Pkg:         "yay",
		Review:      &domain.Review{PackageName: "yay", Status: domain.ReviewApproved, UpstreamCommit: "A"},
		IsMerged:    true,
		Head:        "A",
		LastSuccess: &domain.Build{ID: "b1", PackageName: "yay", Status: domain.BuildSuccess, ReviewedCommit: "A"},
	}
	send := func(t *testing.T, a App, msg tea.Msg) (App, tea.Cmd) {
		t.Helper()
		m, cmd := a.Update(msg)
		return m.(App), cmd
	}

	for name, screen := range map[string]msgs.Screen{"Dashboard": msgs.ScreenDashboard, "Package Details": msgs.ScreenPackageDetail} {
		for _, k := range []string{"b", "c"} {
			t.Run(name+" "+k, func(t *testing.T) {
				a := app658(t)
				a, _ = send(t, a, tea.WindowSizeMsg{Width: 200, Height: 50})
				a, _ = send(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}})
				a, _ = send(t, a, msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: snap})
				a.screen = msgs.ScreenDashboard
				a.history = nil
				if screen == msgs.ScreenPackageDetail {
					a, _ = send(t, a, msgs.NavigateMsg{To: screen, Package: "yay"})
					a.detail = loadedDetail658(t, a, snap)
				}
				a, cmd := send(t, a, key(k))
				if cmd == nil {
					t.Fatalf("%s did not start", k)
				}
				if _, cmd := send(t, a, key(k)); cmd != nil {
					t.Fatalf("a second %s acted while the check runs", k)
				}
				a, _ = send(t, a, msgs.NavigateMsg{To: msgs.ScreenRepositoryStatus, FromMenu: true})
				a, _ = send(t, a, msgs.BackMsg{})
				if a.screen != screen {
					t.Fatalf("back on %v", a.screen)
				}
				if _, cmd := send(t, a, key(k)); cmd == nil {
					t.Fatalf("%s is dead after leaving and coming back", k)
				}
			})
		}
	}
}

// TestBackAbandonsGates658: Esc, then b, on Package Details: the App
// leaves the screen by Back.
func TestBackAbandonsGates658(t *testing.T) {
	a := app658(t)
	m, _ := a.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	a = m.(App)
	a.screen = msgs.ScreenPackageDetail
	a.history = []msgs.Screen{msgs.ScreenDashboard}
	snap := pkgstate.Snapshot{
		Pkg:      "yay",
		Review:   &domain.Review{PackageName: "yay", Status: domain.ReviewApproved, UpstreamCommit: "A"},
		IsMerged: true,
		Head:     "A",
	}
	a.detail = loadedDetail658(t, a, snap)
	b := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")}
	m, cmd := a.Update(b)
	a = m.(App)
	if cmd == nil {
		t.Fatal("b did not start")
	}
	if _, cmd := a.detail.Update(b); cmd != nil {
		t.Fatal("a second b acted while the check runs")
	}
	m, _ = a.Update(msgs.BackMsg{})
	a = m.(App)
	if _, cmd := a.detail.Update(b); cmd == nil {
		t.Fatal("the gate still waits after Back")
	}
}

// app658 is app404's App with a Git provider: without one, Build does not
// start and Package Details does not load.
func app658(t *testing.T) App {
	t.Helper()
	a := app404(t)
	a.deps.Git = &fakeGitProviderOps{}
	a.dashboard = screens.NewDashboardModel(a.deps)
	a.detail = screens.NewPackageDetailModel(a.deps)
	return a
}

// loadedDetail658 is a's Package Details with its load and snapshot in.
func loadedDetail658(t *testing.T, a App, snap pkgstate.Snapshot) screens.PackageDetailModel {
	t.Helper()
	d, cmd := a.detail.Update(screens.PackageSelectedMsg{Pkg: "yay"})
	for _, msg := range drain590(cmd) {
		if _, ok := msg.(msgs.SnapshotWantedMsg); ok {
			continue
		}
		d, _ = d.Update(msg)
	}
	d, _ = d.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: snap})
	if !d.Loaded() {
		t.Fatal("Package Details not loaded")
	}
	return d
}

package screens

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/widgets"
)

// #457 — the Dashboard gives the package table the screen box's content
// width, and keeps it when the list is rebuilt.
func TestDashboardTableWidth457(t *testing.T) {
	m := NewDashboardModel(deps.Dependencies{Policy: testPolicyEngine(t), Git: &mockGitProvider{}})
	if got := m.pkgList.Width(); got != 0 {
		t.Fatalf("before any size: width %d, want 0 (no limit)", got)
	}
	// A load before any size: still no limit.
	if got := loadSnaps(m, snapInState("a", lifecycle.Merged)).pkgList.Width(); got != 0 {
		t.Fatalf("load before any size: width %d, want 0", got)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 150, Height: 50})
	if got, want := m.pkgList.Width(), 150-widgets.ScreenBodyMargin; got != want {
		t.Fatalf("after a size: width %d, want %d", got, want)
	}
	// Loading rebuilds the list (buildEntries): the width stays.
	m = loadSnaps(m, snapInState("a", lifecycle.Merged), snapInState("b", lifecycle.ReviewPending))
	if got, want := m.pkgList.Width(), 150-widgets.ScreenBodyMargin; got != want {
		t.Fatalf("after a load: width %d, want %d", got, want)
	}
	// A terminal narrower than the box: the box's minimum.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 50})
	if got := m.pkgList.Width(); got != theme.MinScreenWidth {
		t.Fatalf("narrow terminal: width %d, want %d", got, theme.MinScreenWidth)
	}
}

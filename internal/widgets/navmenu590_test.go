package widgets

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The Nav Menu has the two log entries, live, before Quit; Settings stays
// dimmed; the row is 103 cells, well inside the narrowest screen (#590).
func TestNavMenuLogEntries590(t *testing.T) {
	want := []NavItem{
		{"1", "Packages", true}, {"2", "Repository", true}, {"3", "Settings", false}, {"4", "Help", true},
		{"5", "Error Log", true}, {"6", "Activity Log", true}, {"q", "Quit", true},
	}
	got := DefaultNavItems()
	if len(got) != len(want) {
		t.Fatalf("items = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	row := RenderNavMenu(got)
	if w := lipgloss.Width(row); w != 103 {
		t.Errorf("width = %d, want 103", w)
	}
	if plain := ansi.Strip(row); plain != " [1] Packages   [2] Repository   [3] Settings   [4] Help   [5] Error Log   [6] Activity Log   [q] Quit " {
		t.Errorf("row = %q", plain)
	}
}

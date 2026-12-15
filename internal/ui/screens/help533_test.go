package screens

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// Help's action bar is Esc Back alone, without "? more": Help is reached
// only through the Nav Menu, whose jumps go into the back history, and
// has no full help (#533).
func TestHelpActionBar533(t *testing.T) {
	m := NewHelpModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: theme.MinScreenWidth, Height: 30})
	view := m.View()
	if !strings.Contains(view, "Esc Back") || strings.Contains(view, "? more") {
		t.Fatalf("want an Esc Back bar without ? more:\n%s", view)
	}
	if h := lipgloss.Height(view); h != 30 {
		t.Fatalf("screen is %d rows, want the 30 it was given: the bar is not measured", h)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("Esc returned no command")
	}
	if _, ok := cmd().(msgs.BackMsg); !ok {
		t.Fatal("Esc did not go back")
	}
}

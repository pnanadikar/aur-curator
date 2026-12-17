package screens

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestRefreshClearsLoadError582: re-entering Review for the same package
// does not show the last load's error while the reload runs (#582).
func TestRefreshClearsLoadError582(t *testing.T) {
	screen, _ := newTestReviewScreen(t)
	screen = reloadFromStore(screen)
	screen, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	screen.err = errors.New("review.json: permission denied")
	if !strings.Contains(screen.View(), "permission denied") {
		t.Fatal("setup: the load error is not shown")
	}

	screen = screen.Refresh()

	if view := screen.View(); strings.Contains(view, "permission denied") {
		t.Fatalf("Refresh kept the load error:\n%s", view)
	}
}

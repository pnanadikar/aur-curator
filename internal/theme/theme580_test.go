package theme

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// TestToastStyle580: the toast is bold cream (230) on deep blue (24)
// (messages.md P5, #580).
func TestToastStyle580(t *testing.T) {
	s := ToastStyle()
	if got := s.GetForeground(); got != lipgloss.Color("230") {
		t.Errorf("foreground = %v, want 230", got)
	}
	if got := s.GetBackground(); got != lipgloss.Color("24") {
		t.Errorf("background = %v, want 24", got)
	}
	if !s.GetBold() {
		t.Error("not bold")
	}
}

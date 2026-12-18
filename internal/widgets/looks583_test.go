package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/pramod/aur-curator/internal/lifecycle"
)

// TestDashboardLooks583: the Dashboard's problem cells take messages.md
// P5's two looks: HIGH in the error style (203, bold); MEDIUM, a pending
// review, Published Older and the Local count in the caution
// style (214, bold). Before they were inline yellow 220, HIGH an unbolded
// 203 (#583). Not parallel: it draws in colour, and parallel tests wait
// until it ends.
func TestDashboardLooks583(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	const (
		errorLook   = "\x1b[1;38;5;203m"
		cautionLook = "\x1b[1;38;5;214m"
	)
	l := NewLifecycleList([]LifecycleEntry{
		{Name: "a", Lifecycle: lifecycle.ReviewPending, Risk: "HIGH", ConfirmedPublished: "No", LocalCommits: 3},
		{Name: "b", Lifecycle: lifecycle.Confirmed, Risk: "MEDIUM", ConfirmedPublished: "Older"},
	})
	l.SetWidth(200)
	out := l.Render()
	for _, tt := range []struct{ name, look, text string }{
		{"HIGH", errorLook, "HIGH"},
		{"MEDIUM", cautionLook, "MEDIUM"},
		{"Review Pending", cautionLook, "Review Pending"},
		{"Published Older", cautionLook, "Older"},
		{"Local", cautionLook, "3"},
	} {
		if !strings.Contains(out, tt.look+tt.text) {
			t.Errorf("%s: no %q drawn in its look\n%q", tt.name, tt.text, out)
		}
	}
	if strings.Contains(out, "38;5;220") {
		t.Errorf("yellow 220 still drawn:\n%q", ansi.Strip(out))
	}
}

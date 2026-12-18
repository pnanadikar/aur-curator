package widgets

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/theme"
)

// StatusBarState holds the data needed to render the status bar.
// It does not name the running operation: its lane does (#580).
type StatusBarState struct {
	// Running is true while an operation runs. It only decides whether
	// "Idle" may be shown.
	Running bool
	Pending int // total pending across all lanes
	// AURChecking is true while the Dashboard's AUR check runs: the one
	// running thing the status bar names, because it has no lane (#580).
	AURChecking bool
	// Warning is a standing problem shown after the other parts, such as
	// packages the Dashboard could not load (#513). Empty: none.
	Warning string
	// Pointer ends the warning and says where the whole text is, such as
	// " (see the error log)". When the bar is too narrow the warning is
	// cut before it, and it stays (messages.md P3, #581).
	Pointer string
}

// RenderStatusBar renders one line, width wide: the pending count,
// "Checking the AUR…" while the AUR check runs, and any warning, joined
// with "  |  ". "Idle" when nothing is running or pending, no check runs
// and there is no warning; empty while only an operation runs
// (messages.md § 1, #580). It never wraps: a long warning is cut with
// "…" before its pointer (#581).
func RenderStatusBar(width int, state StatusBarState) string {
	width = max(width, 10)
	const sep = "  |  "
	var parts []string // styled
	used := 0          // cells taken by parts and their separators

	add := func(style lipgloss.Style, text string) {
		if len(parts) > 0 {
			used += ansi.StringWidth(sep)
		}
		parts = append(parts, style.Render(text))
		used += ansi.StringWidth(text)
	}

	if state.Pending > 0 {
		add(theme.SubtleStyle(), fmt.Sprintf("%d queued", state.Pending))
	}

	if state.AURChecking {
		add(theme.DimmedStyle(), "Checking the AUR…")
	}

	if state.Warning != "" {
		avail := width - used
		if len(parts) > 0 {
			avail -= ansi.StringWidth(sep)
		}
		add(theme.ErrorStyle(), FitLine(max(avail, 1), "⚠ "+state.Warning, state.Pointer))
	}

	if len(parts) == 0 && !state.Running {
		add(theme.DimmedStyle(), "Idle")
	}

	// The caller gives the width to use; it is not reduced again (#580).
	// The last cut keeps the bar one row however narrow it is.
	return lipgloss.NewStyle().
		Width(width).
		Align(lipgloss.Left).
		Render(ansi.Truncate(strings.Join(parts, sep), width, "…"))
}

package widgets

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/pramod/aur-curator/internal/theme"
)

// NavItem represents a single navigation menu entry.
type NavItem struct {
	Key   string
	Label string
	Live  bool
}

// DefaultNavItems returns the standard navigation menu items. 4, 5 and 6
// open the guide and the logs in the pager rather than a screen (#590,
// #661).
func DefaultNavItems() []NavItem {
	return []NavItem{
		{Key: "1", Label: "Packages", Live: true},
		{Key: "2", Label: "Repository", Live: true},
		{Key: "3", Label: "Settings", Live: false},
		{Key: "4", Label: "Help", Live: true},
		{Key: "5", Label: "Error Log", Live: true},
		{Key: "6", Label: "Activity Log", Live: true},
		{Key: "q", Label: "Quit", Live: true},
	}
}

// ScreenBodyMargin is how much narrower than the terminal WrapScreenBody
// makes a screen's content: content up to the terminal width minus this
// is drawn uncut.
const ScreenBodyMargin = 6

// ScreenContentWidth is the width WrapScreenBody gives a screen's content
// on a terminal width cells wide: the terminal less ScreenBodyMargin, but
// never less than theme.MinScreenWidth. Wider lines are cut.
func ScreenContentWidth(width int) int {
	return max(width-ScreenBodyMargin, theme.MinScreenWidth)
}

// WrapScreenBody draws content in the screen's section box. Lines wider
// than the box are truncated, never wrapped: one content line is always
// one row, so heights measured with lipgloss.Height (FlexHeight) match
// what is drawn (#329). Wrapping here used to add rows nobody measured,
// pushing App's top rows — the toast — off-screen.
func WrapScreenBody(width int, content string) string {
	w := ScreenContentWidth(width)
	content = lipgloss.NewStyle().MaxWidth(w).Render(content)
	return theme.SectionBorderStyle().Width(w).Render(content)
}

// RenderNavMenu renders the navigation menu bar: [1] Packages,
// [2] Repository, [3] Settings, [4] Help, [5] Error Log, [6] Activity Log,
// [q] Quit.
// The caller determines which chips are live/dimmed based on the current screen.
func RenderNavMenu(items []NavItem) string {
	var parts []string
	for _, item := range items {
		chip := fmt.Sprintf("[%s] %s", item.Key, item.Label)
		if item.Live {
			parts = append(parts, theme.NavChipEnabledStyle().Render(chip))
		} else {
			parts = append(parts, theme.NavChipDimmedStyle().Render(chip))
		}
	}
	return strings.Join(parts, " ")
}

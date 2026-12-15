package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// The header's first line (#533): title and version, workspace, last
// refresh, separated by gaps of headerMaxGap cells that shrink to
// headerMinGap before the path is shortened.
const (
	headerMaxGap = 10
	headerMinGap = 2
)

// headerWidth is the width the header is laid out for: the terminal's,
// but at least the narrowest supported terminal, as for the screens'
// box (theme.MinScreenWidth plus its margin, 128). A narrower terminal
// cuts the header on the right, like the box (#533).
func headerWidth(width int) int {
	return max(width, theme.MinScreenWidth+widgets.ScreenBodyMargin)
}

// headerFirstLine lays out the header's first line for width cells:
// "aur-curator <version>", "Workspace: <path>" and "Last Refresh:
// <refresh>", with equal gaps of up to headerMaxGap cells. When the
// parts do not fit with gaps of headerMinGap, the path is shortened in
// the middle (#533).
func headerFirstLine(version, path, refresh string, width int) string {
	title := "aur-curator "
	ws := "Workspace: "
	rf := "Last Refresh: " + refresh
	fixed := ansi.StringWidth(title+version) + ansi.StringWidth(ws) + ansi.StringWidth(rf)

	spare := width - fixed - ansi.StringWidth(path)
	gap := min(headerMaxGap, spare/2)
	if gap < headerMinGap {
		gap = headerMinGap
		path = truncateMiddle(path, width-fixed-2*headerMinGap)
	}
	sp := strings.Repeat(" ", gap)
	return theme.HeaderStyle().Render("aur-curator") + " " + theme.DimmedStyle().Render(version) +
		sp + theme.SubtleStyle().Render(ws+path) +
		sp + theme.SubtleStyle().Render(rf)
}

// truncateMiddle shortens s to at most width cells by replacing its
// middle with "…", keeping its start and end: "/home/…/aur".
func truncateMiddle(s string, width int) string {
	if ansi.StringWidth(s) <= width {
		return s
	}
	if width < 1 {
		return ""
	}
	keep := width - 1
	head := keep / 2
	tail := keep - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, ansi.StringWidth(s)-tail, "")
}

// breadcrumbLabel is how the breadcrumb names a screen: the Nav Menu's
// label, the package's name for Package Details, and Review (#533).
func breadcrumbLabel(s msgs.Screen, pkg string) string {
	switch s {
	case msgs.ScreenDashboard:
		return "Packages"
	case msgs.ScreenPackageDetail:
		if pkg == "" {
			return "Package Details"
		}
		return pkg
	case msgs.ScreenReview:
		return "Review"
	case msgs.ScreenRepositoryStatus:
		return "Repository"
	case msgs.ScreenSettings:
		return "Settings"
	case msgs.ScreenHelp:
		return "Help"
	}
	return "?"
}

// breadcrumb is the header's second line: the screens Esc goes back
// through, then the current one, separated by " › ". Wider than width,
// it is cut from the left with "…", so the current screen shows (#533).
func breadcrumb(history []msgs.Screen, current msgs.Screen, pkg string, width int) string {
	labels := make([]string, 0, len(history)+1)
	for _, s := range append(append([]msgs.Screen(nil), history...), current) {
		labels = append(labels, breadcrumbLabel(s, pkg))
	}
	line := strings.Join(labels, " › ")
	if w := ansi.StringWidth(line); w > width {
		line = ansi.TruncateLeft(line, w-width+1, "…")
	}
	return theme.SubtleStyle().Render(line)
}

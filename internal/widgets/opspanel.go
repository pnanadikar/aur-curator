package widgets

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/theme"
)

// LaneStatus represents the visible status of a single lane.
type LaneStatus struct {
	Name     string
	Status   string
	LastLine string
	Pkg      domain.PackageName
	Kind     string // operation kind display label; empty when idle (falls back to Name)
	// Reason is a failed lane's reason in parts, from FailureReason, cut
	// by FitLine first to last; nil: LastLine is the reason (#581).
	Reason []string
}

// laneVerbs maps an operation kind label to its present-participle verb form
// for use in the running state. Keys are lowercase operation kind strings.
var laneVerbs = map[string]string{
	"fetch":   "fetching",
	"analyze": "analyzing",
	"build":   "building",
	"publish": "publishing",
	"merge":   "merging",
	"confirm": "confirming", // #582: a running Confirm read "[pkg] …"
}

// formatLaneState produces the uniform display text for a lane state, at
// most width cells: "[<pkg>] <state text>" where state text varies by
// status. A failed lane's reason is cut before its head (FitAfter).
// Package name appears exactly once, in brackets, at the start of the line.
// LastLine is a failed lane's reason ("merge failed: <reason>", #581)
// and a completed lane's result ("fetch: up to date", #580); a lane
// without one says "<kind> failed" or "<kind> succeeded".
// When an operation has run on the lane, the display label is derived from
// that operation's kind (e.g. "merge") rather than the lane's generic name
// (e.g. "Fetch"), resolving the ambiguity when multiple operation kinds
// share a lane (OpMerge and OpFetch both map to LaneFetch).
func formatLaneState(ls LaneStatus, width int) string {
	if ls.Pkg == "" {
		return ""
	}
	label := ls.Name
	if ls.Kind != "" {
		label = ls.Kind
	}
	head := fmt.Sprintf("[%s] ", ls.Pkg)
	var stateText string
	switch ls.Status {
	case "running":
		stateText = laneVerbs[label] + "\xe2\x80\xa6"
	case "completed":
		if ls.LastLine != "" {
			stateText = label + ": " + ls.LastLine
		} else {
			stateText = label + " succeeded"
		}
	case "failed":
		// The lane names the kind; the reason under it does not (P4,
		// #581).
		reason := ls.Reason
		if len(reason) == 0 && ls.LastLine != "" {
			reason = []string{ls.LastLine}
		}
		if len(reason) == 0 {
			return FitLine(width, head+label+" failed")
		}
		return FitAfter(width, head+label+" failed: ", reason...)
	case "cancelled":
		stateText = label + " cancelled"
	default:
		// idle — no text (caller omits the line)
		return ""
	}
	return FitLine(width, head+stateText)
}

// RenderOperationsPanel renders a 4-lane operations panel (Fetch/Analyze/
// Build/Publish). Each row shows one lane with its current status and the
// most recent log line, cut to one row with FitLine (#581). Only the most recent Log entry per lane is shown —
// scrollable history is a follow-up (CMD-056 follow-up).
//
// All four lanes are always rendered, even when Idle. If footer is
// non-empty, it is rendered as a dimmed hint line below the lanes
// (e.g. "^T Cancel" when an operation is active).
func RenderOperationsPanel(lanes [4]LaneStatus, width int, footer string) string {
	var lines []string
	lines = append(lines, theme.HeaderStyle().Render("Operations"))
	lines = append(lines, theme.DimmedStyle().Render(strings.Repeat("─", width-2)))

	for _, ls := range lanes {
		var statusColor lipgloss.Style
		switch ls.Status {
		case "running":
			statusColor = theme.FocusedButtonStyle()
		case "completed":
			statusColor = theme.SubtleStyle()
		case "failed":
			statusColor = theme.ErrorStyle()
		default:
			statusColor = theme.DimmedStyle()
		}

		row := fmt.Sprintf("  %-12s", ls.Name)
		// One row inside the border and its padding (#581).
		avail := width - 2 - ansi.StringWidth(row+" — ")
		if stateText := formatLaneState(ls, max(avail, 1)); stateText != "" {
			row += " — " + statusColor.Render(stateText)
		}
		lines = append(lines, row)
	}

	if footer != "" {
		lines = append(lines, theme.DimmedStyle().Render(" "+footer))
	}

	return theme.SectionBorderStyle().
		Width(width).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
}

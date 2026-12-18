package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestRenderStatusBar580: the status bar shows the queue, the AUR check
// and the warning, in that order; Idle only when there is nothing else
// and nothing runs; never the running operation (messages.md § 1, #580).
func TestRenderStatusBar580(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		state StatusBarState
		want  string
	}{
		{"nothing", StatusBarState{}, "Idle"},
		{"an operation runs", StatusBarState{Running: true}, ""},
		{"queued", StatusBarState{Running: true, Pending: 2}, "2 queued"},
		{"checking", StatusBarState{AURChecking: true}, "Checking the AUR…"},
		{"warning", StatusBarState{Warning: "w"}, "⚠ w"},
		{"all", StatusBarState{Running: true, Pending: 1, AURChecking: true, Warning: "w"},
			"1 queued  |  Checking the AUR…  |  ⚠ w"},
	}
	for _, tt := range tests {
		got := strings.TrimRight(ansi.Strip(RenderStatusBar(60, tt.state)), " ")
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestRenderStatusBarWidth580: the bar is as wide as the width it is
// given, not 6 narrower (515's F4).
func TestRenderStatusBarWidth580(t *testing.T) {
	t.Parallel()
	for _, width := range []int{40, 80, 133} {
		got := RenderStatusBar(width, StatusBarState{})
		if w := ansi.StringWidth(got); w != width {
			t.Errorf("width %d: rendered %d wide", width, w)
		}
	}
}

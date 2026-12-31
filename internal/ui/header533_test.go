package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The header's first line holds title and version, workspace and last
// refresh, laid out for at least 128 columns: gaps of 10 cells shrink to
// 2, then the path is shortened in the middle (#533).
func TestHeaderFirstLine533(t *testing.T) {
	const dev = "v1.10.0-3-g9a4bf31-dirty"
	path50 := "/home/pramod/repos/" + strings.Repeat("a", 31) // 50 cells
	long := "/home/pramod/" + strings.Repeat("x", 80) + "/aur"
	tests := []struct {
		name, version, path string
		width               int
		want                string
	}{
		{"wide: gaps of 10", "v1.10.0", "/home/pramod/repos/aur", 128,
			"aur-curator v1.10.0          Workspace: /home/pramod/repos/aur          Last Refresh: 11:34"},
		{"gaps shrink first", dev, path50, 128,
			"aur-curator " + dev + "      Workspace: " + path50 + "      Last Refresh: 11:34"},
		{"then the path is shortened in the middle", dev, long, 128,
			"aur-curator " + dev + "  Workspace: /home/pramod/xxxxxxxxxxxxxxx…xxxxxxxxxxxxxxxxxxxxxxxxx/aur  Last Refresh: 11:34"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ansi.Strip(headerFirstLine(tt.version, tt.path, "11:34", tt.width))
			if got != tt.want {
				t.Fatalf("got\n%q\nwant\n%q", got, tt.want)
			}
			if w := ansi.StringWidth(got); w > tt.width {
				t.Fatalf("%d cells, wider than %d", w, tt.width)
			}
		})
	}
}

// A long path fills the line exactly: shortened just enough, not more.
func TestHeaderPathShortenedJustEnough533(t *testing.T) {
	long := "/home/pramod/" + strings.Repeat("x", 80) + "/aur"
	got := ansi.Strip(headerFirstLine("v1.10.0", long, "11:34", 128))
	if w := ansi.StringWidth(got); w != 128 {
		t.Fatalf("%d cells, want 128:\n%s", w, got)
	}
}

// The header is laid out for 128 columns on a narrower terminal, and
// for the terminal's width on a wider one (#533).
func TestHeaderWidth533(t *testing.T) {
	for _, c := range []struct{ width, want int }{{0, 128}, {80, 128}, {128, 128}, {200, 200}} {
		if got := headerWidth(c.width); got != c.want {
			t.Errorf("headerWidth(%d) = %d, want %d", c.width, got, c.want)
		}
	}
}

// The breadcrumb names the history and the current screen; too wide, it
// is cut from the left (#533).
func TestBreadcrumb533(t *testing.T) {
	const (
		dash     = msgs.ScreenDashboard
		detail   = msgs.ScreenPackageDetail
		review   = msgs.ScreenReview
		repo     = msgs.ScreenRepositoryStatus
		settings = msgs.ScreenSettings
	)
	tests := []struct {
		name    string
		history []msgs.Screen
		current msgs.Screen
		width   int
		want    string
	}{
		{"Dashboard", nil, dash, 128, "Packages"},
		{"Review", []msgs.Screen{dash, detail}, review, 128, "Packages › yay › Review"},
		{"menu jumps", []msgs.Screen{dash, detail, repo}, settings, 128, "Packages › yay › Repository › Settings"},
		{"cut from the left", []msgs.Screen{dash, detail, repo}, settings, 24, "…› Repository › Settings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ansi.Strip(breadcrumb(tt.history, tt.current, "yay", tt.width))
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Through the App: the refresh time is on the first line, the
// breadcrumb on the second, so the header keeps its two lines.
func TestViewHeaderTwoLines533(t *testing.T) {
	a := newApp532(t)
	a = update532(t, a, msgs.NavigateMsg{To: msgs.ScreenPackageDetail, Package: "yay"})
	a = update532(t, a, msgs.NavigateMsg{To: msgs.ScreenSettings, FromMenu: true})
	lines := strings.Split(ansi.Strip(a.viewHeader()), "\n")
	if len(lines) != 2 {
		t.Fatalf("header has %d lines, want 2:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.HasPrefix(lines[0], "aur-curator ") || !strings.HasSuffix(lines[0], "Last Refresh: —") {
		t.Errorf("first line: %q", lines[0])
	}
	if lines[1] != "Packages › yay › Settings" {
		t.Errorf("breadcrumb: %q", lines[1])
	}
}

package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/domain"
)

// TestFitLine581: a line that fits is unchanged; a long one is cut with
// "…", first part first, the last part (a pointer) only when nothing else
// is left; newlines become spaces (messages.md P3, #581).
func TestFitLine581(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		width int
		parts []string
		want  string
	}{
		{"fits", 20, []string{"abc", " (see x)"}, "abc (see x)"},
		{"exactly", 11, []string{"abc", " (see x)"}, "abc (see x)"},
		{"one part, cut at its end", 6, []string{"abcdefgh"}, "abcde…"},
		{"first part cut, pointer kept", 10, []string{"abcdefgh", " (see x)"}, "a… (see x)"},
		{"first part dropped, second cut", 14, []string{"abcdefgh", "; hint text", " (see x)"}, "…; hi… (see x)"},
		{"first two dropped, one mark", 9, []string{"abcdefgh", "; hint", " (see x)"}, "… (see x)"},
		{"too narrow even for the pointer", 5, []string{"abcdefgh", " (see x)"}, "… (s…"},
		{"newline becomes a space", 20, []string{"a\nb", "\r\nc"}, "a b c"},
		{"width unknown: uncut", 0, []string{"abcdefgh", " (see x)"}, "abcdefgh (see x)"},
		{"wide runes counted as cells", 6, []string{"漢漢漢漢漢"}, "漢漢…"},
	}
	for _, tt := range tests {
		got := FitLine(tt.width, tt.parts...)
		if got != tt.want {
			t.Errorf("%s: FitLine(%d, %q) = %q, want %q", tt.name, tt.width, tt.parts, got, tt.want)
		}
		if tt.width > 0 && ansi.StringWidth(got) > tt.width {
			t.Errorf("%s: %q is %d cells, wider than %d", tt.name, got, ansi.StringWidth(got), tt.width)
		}
	}
}

// TestOperationsPanelOneRow581: a long lane text, newlines included, is
// cut to its row; the panel keeps its height (515's F4, #581).
func TestOperationsPanelOneRow581(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("master has 1 local commit(s) not in reviewed commit; ", 6) + "\nsecond line"
	lanes := [4]LaneStatus{
		{Name: "Fetch", Status: "failed", LastLine: long, Pkg: domain.PackageName("yay"), Kind: "merge"},
		{Name: "Analyze"}, {Name: "Build"}, {Name: "Publish"},
	}
	for _, width := range []int{40, 80, 120} {
		short := lanes
		short[0].LastLine = "boom"
		want := lipgloss.Height(RenderOperationsPanel(short, width, ""))
		got := RenderOperationsPanel(lanes, width, "")
		if h := lipgloss.Height(got); h != want {
			t.Errorf("width %d: panel %d rows, want %d\n%s", width, h, want, got)
		}
		if !strings.Contains(ansi.Strip(got), "…") {
			t.Errorf("width %d: the cut lane has no \"…\"\n%s", width, got)
		}
		if w := lipgloss.Width(got); w != width+2 {
			t.Errorf("width %d: panel %d wide, want %d", width, w, width+2)
		}
	}
}

// TestStatusBarOneRow581: a long warning is cut before its pointer, which
// stays; the bar is one row, as wide as given (messages.md P3, #581).
func TestStatusBarOneRow581(t *testing.T) {
	t.Parallel()
	state := StatusBarState{
		Pending:     2,
		AURChecking: true,
		Warning:     "5 packages not loaded: a, b, c, +2 more; could not read: d, e, f, +4 more; AUR check failed",
		Pointer:     " (see the error log)",
	}
	got := RenderStatusBar(80, state)
	plain := strings.TrimRight(ansi.Strip(got), " ")
	if h := lipgloss.Height(got); h != 1 {
		t.Fatalf("status bar %d rows, want 1: %q", h, plain)
	}
	if w := ansi.StringWidth(got); w != 80 {
		t.Errorf("status bar %d wide, want 80", w)
	}
	if !strings.HasPrefix(plain, "2 queued  |  Checking the AUR…  |  ⚠ 5 packages") {
		t.Errorf("status bar = %q: the parts before the warning changed", plain)
	}
	if !strings.HasSuffix(plain, "… (see the error log)") {
		t.Errorf("status bar = %q, want the warning cut before its pointer", plain)
	}
	// A warning that fits keeps all of it.
	state.Warning = "AUR check failed"
	if got := strings.TrimRight(ansi.Strip(RenderStatusBar(80, state)), " "); got != "2 queued  |  Checking the AUR…  |  ⚠ AUR check failed (see the error log)" {
		t.Errorf("status bar = %q", got)
	}
}

// TestStatusBarNarrow581: parts that alone are wider than the bar are cut
// too: one row however narrow (#581).
func TestStatusBarNarrow581(t *testing.T) {
	t.Parallel()
	got := RenderStatusBar(20, StatusBarState{Pending: 2, AURChecking: true})
	if h := lipgloss.Height(got); h != 1 {
		t.Fatalf("status bar %d rows: %q", h, ansi.Strip(got))
	}
	if plain := ansi.Strip(got); plain != "2 queued  |  Checki…" {
		t.Errorf("status bar = %q", plain)
	}
}

package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestToastRowOneLine580: a toast wider than the row is cut with "…" to
// one row: it never wraps, so the screen below it does not move
// (messages.md P3, #580).
func TestToastRowOneLine580(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("queued ", 30)
	short := App{width: 60, toast: "x"}
	a := App{width: 60, toast: long}

	row := ansi.Strip(a.viewToast())
	if strings.Contains(row, "\n") {
		t.Fatalf("toast row wraps: %q", row)
	}
	if w := ansi.StringWidth(row); w != 60 {
		t.Errorf("toast row is %d wide, want 60", w)
	}
	if !strings.HasSuffix(row, "…") {
		t.Errorf("toast row = %q, want it cut with …", row)
	}
	if got, want := a.topHeight(), short.topHeight(); got != want {
		t.Errorf("topHeight with a long toast = %d, want %d (as with a short one)", got, want)
	}
	if got := ansi.Strip(App{width: 60}.viewToast()); got != "" {
		t.Errorf("no toast: row = %q, want empty", got)
	}
}

// TestToastNewline581: a toast with a newline in it is still one row
// (messages.md P3, #581).
func TestToastNewline581(t *testing.T) {
	t.Parallel()
	a := App{width: 60, toast: "first\nsecond"}
	row := ansi.Strip(a.viewToast())
	if strings.Contains(row, "\n") {
		t.Fatalf("toast row wraps: %q", row)
	}
	if got := strings.TrimRight(row, " "); got != "first second" {
		t.Errorf("toast row = %q, want %q", got, "first second")
	}
}

package screens

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The loading and failed screens show the Nav Menu, the message and
// Esc Back; a long error is wrapped in full, never cut (#597).
func TestUnloadedDetailView597(t *testing.T) {
	long := "git diff: " + strings.Repeat("word ", 60) + "END"
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"loading", nil, "Loading test-pkg…"},
		{"failed", errors.New(long), "END"},
	} {
		m := newTestDetailModel()
		m.loading = tt.err == nil
		m.err = tt.err
		view := ansi.Strip(m.View())
		for _, want := range []string{"[1] Packages", "[5] Error Log", "[q] Quit", tt.want, "Esc Back"} {
			if !strings.Contains(view, want) {
				t.Errorf("%s: no %q in\n%s", tt.name, want, view)
			}
		}
		if strings.Index(view, "[1] Packages") > strings.Index(view, tt.want) {
			t.Errorf("%s: the Nav Menu is not first:\n%s", tt.name, view)
		}
		if tt.err != nil && strings.Count(view, "word") != 60 {
			t.Errorf("%s: %d of 60 words shown:\n%s", tt.name, strings.Count(view, "word"), view)
		}
	}
}

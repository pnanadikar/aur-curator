package screens

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/widgets"
)

// TestDashboardModalCentred658: the Build and Confirm modals are in the
// middle of the Dashboard's box, also when a line of the Dashboard is wider
// than the box and is cut. The App draws the box (renderDashboardBox).
func TestDashboardModalCentred658(t *testing.T) {
	for _, width := range []int{130, 150, 200} {
		for _, key := range []string{"b", "c"} {
			r := &timers658{}
			m := dashboard404(t, snapInState("yay", lifecycle.Built))
			m.gate.wait.after, m.confirmGate.wait.after = r.after, r.after
			m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: 50})
			m, _ = m.Update(keyRune(key))
			m, _ = m.Update(r.msgs[0])
			found := false
			for _, line := range strings.Split(ansi.Strip(widgets.WrapScreenBody(width, m.View())), "\n") {
				before, rest, ok := strings.Cut(line, "╭")
				if !ok {
					continue
				}
				found = true
				_, after, _ := strings.Cut(rest, "╮")
				left, right := ansi.StringWidth(before), ansi.StringWidth(after)
				if d := left - right; d < -1 || d > 1 {
					t.Errorf("width %d, %s: %d columns left of the modal, %d right", width, key, left, right)
				}
			}
			if !found {
				t.Errorf("width %d, %s: no modal", width, key)
			}
		}
	}
}

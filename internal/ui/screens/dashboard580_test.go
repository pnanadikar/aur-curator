package screens

import (
	"context"
	"errors"
	"testing"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestAURChecking580: the AUR check runs from each package-list load to
// its AURUpdateMsg; two loads close together stay checking until both
// are answered, and an unasked answer never makes the count negative.
func TestAURChecking580(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loaded := PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}, TraceCtx: ctx}
	answer := msgs.AURUpdateMsg{TraceCtx: ctx}

	m := NewDashboardModel(deps.Dependencies{})
	step := func(msg any, want bool, what string) {
		t.Helper()
		m, _ = m.Update(msg)
		if got := m.AURChecking(); got != want {
			t.Fatalf("after %s: AURChecking() = %v, want %v", what, got, want)
		}
	}
	if m.AURChecking() {
		t.Fatal("a new Dashboard is checking")
	}
	step(PackagesLoadedMsg{Err: errors.New("catalog"), TraceCtx: ctx}, false, "a failed load")
	step(loaded, true, "a load")
	step(loaded, true, "a second load (r)")
	step(answer, true, "the first answer")
	step(answer, false, "the second answer")
	step(answer, false, "an unasked answer")
	step(loaded, true, "the next load")
	step(answer, false, "its answer")
}

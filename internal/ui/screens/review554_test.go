package screens

import (
	"context"
	"errors"
	"reflect"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #554 — a decision the App refused to start (DecisionRefusedMsg) ends
// the Review screen's decision exactly as a save that failed does.

// decidingScreen554 is a loaded Review screen of yay waiting for its
// confirmed Approve.
func decidingScreen554(t *testing.T) ReviewScreen {
	t.Helper()
	screen, _ := newTestReviewScreen(t)
	screen = reloadFromStore(screen)
	screen, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEnter}) // opens the Approve modal
	screen, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !screen.Deciding() {
		t.Fatalf("setup: cmd=%v deciding=%v, want a request and deciding", cmd != nil, screen.Deciding())
	}
	return screen
}

// sequence554 runs cmd and, if it is a tea.Sequence, each command in it,
// and returns their messages in order.
func sequence554(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice {
		return []tea.Msg{msg}
	}
	var out []tea.Msg
	for i := range v.Len() {
		if c, ok := v.Index(i).Interface().(tea.Cmd); ok && c != nil {
			out = append(out, c())
		}
	}
	return out
}

func TestReviewRefusedLikeFailedSave554(t *testing.T) {
	err := errors.New("another decision is still being saved; try again")
	ctx := context.Background()

	saved, savedCmd := decidingScreen554(t).Update(msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve", Err: err, TraceCtx: ctx})
	refused, refusedCmd := decidingScreen554(t).Update(msgs.DecisionRefusedMsg{Pkg: "yay", Err: err, TraceCtx: ctx})

	if saved.Deciding() || refused.Deciding() {
		t.Fatalf("deciding: saved=%v refused=%v, want both cleared", saved.Deciding(), refused.Deciding())
	}
	if refused.err == nil || saved.err == nil || refused.err.Error() != saved.err.Error() {
		t.Errorf("err: refused=%v saved=%v, want the same", refused.err, saved.err)
	}
	if refused.View() != saved.View() {
		t.Errorf("views differ:\nrefused:\n%s\nsaved:\n%s", refused.View(), saved.View())
	}
	want := sequence554(savedCmd)
	got := sequence554(refusedCmd)
	if len(want) != 2 {
		t.Fatalf("setup: a failed save gave %#v, want a toast and a Back", want)
	}
	if toast, ok := want[0].(msgs.ToastMsg); !ok || toast.Text != err.Error() {
		t.Fatalf("setup: a failed save's first message = %#v", want[0])
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("refused gave %#v, want %#v", got, want)
	}
}

// TestReviewRefusedOtherPackage554: a refusal for another package leaves
// the screen waiting.
func TestReviewRefusedOtherPackage554(t *testing.T) {
	screen, cmd := decidingScreen554(t).Update(msgs.DecisionRefusedMsg{Pkg: "paru", Err: errors.New("busy"), TraceCtx: context.Background()})
	if !screen.Deciding() || cmd != nil || screen.err != nil {
		t.Fatalf("deciding=%v cmd=%v err=%v, want still waiting, nothing done", screen.Deciding(), cmd != nil, screen.err)
	}
}

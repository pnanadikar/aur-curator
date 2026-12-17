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
	refused, refusedCmd := decidingScreen554(t).Update(msgs.DecisionRefusedMsg{Pkg: "yay", Event: "approve", Err: err, TraceCtx: ctx})

	if saved.Deciding() || refused.Deciding() {
		t.Fatalf("deciding: saved=%v refused=%v, want both cleared", saved.Deciding(), refused.Deciding())
	}
	// Both stay with the banner (#582).
	if refused.opFailure == nil || saved.opFailure == nil || *refused.opFailure != *saved.opFailure {
		t.Errorf("banner: refused=%+v saved=%+v, want the same", refused.opFailure, saved.opFailure)
	}
	if refused.View() != saved.View() {
		t.Errorf("views differ:\nrefused:\n%s\nsaved:\n%s", refused.View(), saved.View())
	}
	if got, want := sequence554(refusedCmd), sequence554(savedCmd); !reflect.DeepEqual(got, want) || len(want) != 0 {
		t.Errorf("refused gave %#v, saved %#v, want nothing from either", got, want)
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

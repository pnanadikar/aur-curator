package widgets

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// #658: Esc alone acts on a wait modal, as Cancelled.
func TestWaitModalKeys658(t *testing.T) {
	for _, tc := range []struct {
		key  tea.KeyMsg
		want ModalResult
	}{
		{tea.KeyMsg{Type: tea.KeyEsc}, ModalResult{Cancelled: true}},
		{tea.KeyMsg{Type: tea.KeyEnter}, ModalResult{}},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}}, ModalResult{}},
	} {
		m := NewWaitModal("Checking")
		if got, _ := m.Update(tc.key); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.key, got, tc.want)
		}
	}
}

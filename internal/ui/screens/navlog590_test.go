package screens

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// Package Details, loaded: 5 and 6 send the open-log messages (#590).
func TestDetailLogKeys590(t *testing.T) {
	for key, want := range map[string]tea.Msg{"5": msgs.OpenErrorLogMsg{}, "6": msgs.OpenActivityLogMsg{}} {
		m := newTestDetailModel()
		got, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if cmd == nil {
			t.Fatalf("key %s: no command", key)
		}
		if msg := cmd(); msg != want {
			t.Errorf("key %s: %#v, want %#v", key, msg, want)
		}
		if got.tab != m.tab || got.pkgName != m.pkgName {
			t.Errorf("key %s changed the screen", key)
		}
	}
}

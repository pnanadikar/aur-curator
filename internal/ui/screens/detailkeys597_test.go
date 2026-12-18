package screens

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// unloaded597 is a Package Details that has not loaded: still loading,
// or its load failed. It has a Git dependency, so f would fire if the
// loaded screen's keys were reached.
func unloaded597(failed bool) PackageDetailModel {
	m := newTestDetailModel()
	m.deps.Git = fakeGitProvider{}
	m.changed = true
	if failed {
		m.err = errors.New("git diff: not a git repository")
	} else {
		m.loading = true
	}
	return m
}

func runes597(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// While loading and after a failed load, Esc goes back and the Nav Menu
// works (#597).
func TestUnloadedDetailKeysThatAct597(t *testing.T) {
	for _, failed := range []bool{false, true} {
		for _, tt := range []struct {
			key  tea.KeyMsg
			want tea.Msg
		}{
			{tea.KeyMsg{Type: tea.KeyEsc}, msgs.BackMsg{Changed: true}},
			{runes597("1"), msgs.NavigateMsg{To: msgs.ScreenDashboard, FromMenu: true}},
			{runes597("2"), msgs.NavigateMsg{To: msgs.ScreenRepositoryStatus, FromMenu: true}},
			{runes597("4"), msgs.NavigateMsg{To: msgs.ScreenHelp, FromMenu: true}},
			{runes597("5"), msgs.OpenErrorLogMsg{}},
			{runes597("6"), msgs.OpenActivityLogMsg{}},
			{runes597("q"), msgs.QuitRequestedMsg{}},
		} {
			_, cmd := unloaded597(failed).Update(tt.key)
			if cmd == nil {
				t.Errorf("failed=%v, %s: no command", failed, tt.key)
				continue
			}
			if got := cmd(); got != tt.want {
				t.Errorf("failed=%v, %s: %#v, want %#v", failed, tt.key, got, tt.want)
			}
		}
	}
}

// Every other key acts on the package, so does nothing yet: no command,
// no help, no tab change (#597).
func TestUnloadedDetailKeysThatDoNot597(t *testing.T) {
	for _, failed := range []bool{false, true} {
		for _, k := range []tea.KeyMsg{
			runes597("f"), runes597("b"), runes597("m"), runes597("c"), runes597("p"), runes597("v"),
			runes597("3"), runes597("?"), runes597("j"),
			{Type: tea.KeyEnter}, {Type: tea.KeyCtrlPgDown}, {Type: tea.KeyEnd},
		} {
			m := unloaded597(failed)
			got, cmd := m.Update(k)
			if cmd != nil {
				t.Errorf("failed=%v, %s: a command (%#v)", failed, k, cmd())
			}
			if got.helpOpen || got.tab != m.tab {
				t.Errorf("failed=%v, %s: helpOpen %v, tab %v", failed, k, got.helpOpen, got.tab)
			}
		}
	}
}

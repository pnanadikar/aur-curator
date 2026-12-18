package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// drain590 runs cmd and every command a tea.BatchMsg holds, and returns
// the messages they give, nil ones left out.
func drain590(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, drain590(c)...)
		}
		return out
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

// Keys 5 and 6 on every screen with the Nav Menu send the open-log
// messages and change neither the screen nor the history (#590). Package
// Details, which takes no key while it loads, is tested loaded in
// screens (TestDetailLogKeys590).
func TestNavMenuLogKeys590(t *testing.T) {
	for _, tt := range []struct {
		name string
		nav  []msgs.NavigateMsg
	}{
		{"Dashboard", nil},
		{"Repository Status", []msgs.NavigateMsg{{To: msgs.ScreenRepositoryStatus, FromMenu: true}}},
		{"Help", []msgs.NavigateMsg{{To: msgs.ScreenPackageDetail, Package: "foo"}, {To: msgs.ScreenHelp, FromMenu: true}}},
	} {
		for key, want := range map[string]tea.Msg{"5": msgs.OpenErrorLogMsg{}, "6": msgs.OpenActivityLogMsg{}} {
			a := newApp532(t)
			for _, n := range tt.nav {
				a = update532(t, a, n)
			}
			screen, history := a.screen, slices.Clone(a.history)

			m, cmd := a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
			a = m.(App)
			if !slices.Contains(drain590(cmd), want) {
				t.Errorf("%s, key %s: no %T", tt.name, key, want)
			}
			if a.screen != screen || !slices.Equal(a.history, history) {
				t.Errorf("%s, key %s: screen %v history %v, want %v %v", tt.name, key, a.screen, a.history, screen, history)
			}
		}
	}
}

// App opens the error log at <rootPath>/.aur-curator/errors.log and the
// activity log at activityLogPath; the screen and history stay (#590).
func TestOpenLogPaths590(t *testing.T) {
	root := t.TempDir()
	d := Dependencies{}
	d.Config = domain.WorkspaceConfig{RootPath: root, ActivityLogPath: filepath.Join(t.TempDir(), "act.log")}
	a := NewApp(d)
	a = update532(t, a, msgs.NavigateMsg{To: msgs.ScreenRepositoryStatus, FromMenu: true})

	// Neither log exists yet: each toast names its log.
	for msg, want := range map[tea.Msg]string{
		msgs.OpenErrorLogMsg{}:    "The error log is empty",
		msgs.OpenActivityLogMsg{}: "The activity log is empty",
	} {
		m, cmd := a.Update(msg)
		got := m.(App)
		if got.screen != msgs.ScreenRepositoryStatus || !slices.Equal(got.history, a.history) {
			t.Errorf("%T moved the App: screen %v history %v", msg, got.screen, got.history)
		}
		if out := drain590(cmd); len(out) != 1 || out[0] != (msgs.ToastMsg{Text: want}) {
			t.Errorf("%T: %#v, want the toast %q", msg, out, want)
		}
	}

	// The error log cannot be read (a directory), the activity log is
	// still missing: each message shows which path was read.
	if err := os.MkdirAll(filepath.Join(root, ".aur-curator", "errors.log"), 0o750); err != nil {
		t.Fatal(err)
	}
	_, cmd := a.Update(msgs.OpenErrorLogMsg{})
	out := drain590(cmd)
	if done, ok := one590(t, out).(msgs.ToolDoneMsg); !ok || done.What != "Opening the error log" || done.Err == nil {
		t.Errorf("error log: %#v, want a failed \"Opening the error log\"", out)
	}
	_, cmd = a.Update(msgs.OpenActivityLogMsg{})
	if out := drain590(cmd); one590(t, out) != (msgs.ToastMsg{Text: "The activity log is empty"}) {
		t.Errorf("activity log: %#v, want its empty toast", out)
	}

	// And the other way round.
	if err := os.Remove(filepath.Join(root, ".aur-curator", "errors.log")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d.Config.ActivityLogPath, 0o750); err != nil {
		t.Fatal(err)
	}
	_, cmd = a.Update(msgs.OpenErrorLogMsg{})
	if out := drain590(cmd); one590(t, out) != (msgs.ToastMsg{Text: "The error log is empty"}) {
		t.Errorf("error log: %#v, want its empty toast", out)
	}
	_, cmd = a.Update(msgs.OpenActivityLogMsg{})
	out = drain590(cmd)
	if done, ok := one590(t, out).(msgs.ToolDoneMsg); !ok || done.What != "Opening the activity log" || done.Err == nil {
		t.Errorf("activity log: %#v, want a failed \"Opening the activity log\"", out)
	}
}

// one590 is the only message in out.
func one590(t *testing.T, out []tea.Msg) tea.Msg {
	t.Helper()
	if len(out) != 1 {
		t.Fatalf("messages %#v, want one", out)
	}
	return out[0]
}

package screens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/help"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestOpenGuide661: the pager gets the guide with its colours, in a private
// file that is removed when it exits. A text from a package, opened with v,
// still has none.
func TestOpenGuide661(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PAGER", "less")
	t.Setenv("LESS", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	f := useFakeExec(t)

	cmd := OpenGuide(90)
	if f.cmd != nil {
		t.Fatal("the pager started before the command ran")
	}
	cmd()
	if f.cmd == nil || len(f.cmd.Args) != 2 || f.cmd.Args[0] != "less" {
		t.Fatalf("command %+v", f.cmd)
	}
	path := f.cmd.Args[1]
	got, err := os.ReadFile(path) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	want, err := help.ForPager(90)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want || !strings.Contains(want, "\x1b[") {
		t.Errorf("the file is not the coloured guide:\n%.200q", got)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, err %v; want 0600", info.Mode(), err)
	}
	if !strings.HasSuffix(filepath.Base(path), "-guide.txt") {
		t.Errorf("name %q", filepath.Base(path))
	}
	if env := strings.Join(f.cmd.Env, "\n"); !strings.Contains(env, "\nLESS=R") {
		t.Error("no LESS=R for the guide")
	}
	if msg, ok := f.fn(nil).(msgs.ToolDoneMsg); !ok || msg.Err != nil {
		t.Errorf("after the pager: %+v", msg)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is still there")
	}

	openPager("foo", "x.txt", "\x1b[31mred\x1b[0m")()
	got, err = os.ReadFile(f.cmd.Args[1])
	if err != nil || string(got) != "red" {
		t.Errorf("a package's text reached the pager as %q (%v)", got, err)
	}
	for _, kv := range f.cmd.Env {
		if kv == "LESS=R" {
			t.Error("LESS=R for a package's text")
		}
	}
	f.fn(nil)
}

// TestRepoStatusGuideKey661: 4 opens the guide, also with the full help open.
func TestRepoStatusGuideKey661(t *testing.T) {
	m := RepositoryStatusModel{}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")})
	if cmd == nil || cmd() != (msgs.OpenGuideMsg{}) {
		t.Fatal("4 did not open the guide")
	}
}

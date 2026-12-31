package ui

import (
	"os"
	"slices"
	"testing"

	"github.com/pramod/aur-curator/internal/help"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestOpenGuideStays661: the App opens the guide without changing the screen
// or the Back history, wrapped at its own width. $PAGER names a program that
// does not exist, so nothing takes the terminal.
func TestOpenGuideStays661(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("PAGER", "/nonexistent/pager")
	a := newApp532(t)
	a.width = 60
	a = update532(t, a, msgs.NavigateMsg{To: msgs.ScreenPackageDetail, Package: "foo"})
	screen, history := a.screen, slices.Clone(a.history)

	m, cmd := a.Update(msgs.OpenGuideMsg{})
	a = m.(App)
	if a.screen != screen || !slices.Equal(a.history, history) {
		t.Fatalf("screen %v history %v, want %v %v", a.screen, a.history, screen, history)
	}
	if cmd == nil {
		t.Fatal("no command")
	}
	cmd() // writes the file; the program would then start the pager

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("%d files (%v), want the guide's", len(files), err)
	}
	text, err := os.ReadFile(dir + "/" + files[0].Name())
	if err != nil {
		t.Fatal(err)
	}
	want, err := help.ForPager(60)
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != want {
		t.Errorf("not the guide wrapped at 60:\n%.200q", text)
	}
}

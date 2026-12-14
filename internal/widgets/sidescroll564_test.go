package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/git"
)

// #564 — the content and diff panes scroll sideways by half their width,
// as far as the longest line goes; Home and GotoLeft return to the left
// edge; new content or a wider pane re-clamp the position.

// sideLong is 20 columns: a pane 10 wide scrolls to at most 10.
const sideLong = "0123456789abcdefghij"

// firstLine is the pane's first visible line, without styling or the
// padding to the pane's width.
func firstLine(view string) string {
	line, _, _ := strings.Cut(ansi.Strip(view), "\n")
	return strings.TrimRight(line, " ")
}

// sidePane is the part of both panes the tests drive.
type sidePane interface {
	ScrollLeft()
	ScrollRight()
	GotoTop()
	View() string
}

// sidePanes builds each pane 10 wide showing lines: a ContentPane, and a
// DiffPane whose patch is those lines.
func sidePanes(lines string) map[string]func() sidePane {
	return map[string]func() sidePane{
		"ContentPane": func() sidePane {
			c := NewContentPane()
			c.SetSize(10, 3)
			c.SetContent(lines)
			return &c
		},
		"DiffPane": func() sidePane {
			d := NewDiffPane()
			d.SetSize(10, 3)
			d.SetFiles([]git.FileDiff{{Path: "PKGBUILD", Patch: lines}})
			return &d
		},
	}
}

func TestSideScroll564(t *testing.T) {
	steps := []struct {
		name  string
		press func(sidePane)
		want  string
	}{
		{"start", func(sidePane) {}, "0123456789"},
		{"right: half the width", sidePane.ScrollRight, "56789abcde"},
		{"right: to the end of the longest line", sidePane.ScrollRight, "abcdefghij"},
		{"right: no further", sidePane.ScrollRight, "abcdefghij"},
		{"left", sidePane.ScrollLeft, "56789abcde"},
		{"left: to the edge", sidePane.ScrollLeft, "0123456789"},
		{"left: no further", sidePane.ScrollLeft, "0123456789"},
		{"right, then Home", func(p sidePane) { p.ScrollRight(); p.GotoTop() }, "0123456789"},
	}
	for name, build := range sidePanes(sideLong + "\nshort") {
		t.Run(name, func(t *testing.T) {
			p := build()
			for _, s := range steps {
				s.press(p)
				if got := firstLine(p.View()); got != s.want {
					t.Fatalf("%s: first line %q, want %q", s.name, got, s.want)
				}
			}
		})
	}
}

// TestSideScrollFits564: a pane whose lines fit does not move.
func TestSideScrollFits564(t *testing.T) {
	for name, build := range sidePanes("abc\nde") {
		t.Run(name, func(t *testing.T) {
			p := build()
			p.ScrollRight()
			if got := firstLine(p.View()); got != "abc" {
				t.Fatalf("first line %q after Right, want %q", got, "abc")
			}
		})
	}
}

// TestContentPaneSideReclamp564: shorter content and a wider pane keep
// the position only as far as the longest line needs; other content
// keeps it.
func TestContentPaneSideReclamp564(t *testing.T) {
	scrolled := func() ContentPane {
		c := NewContentPane()
		c.SetSize(10, 3)
		c.SetContent(sideLong)
		c.ScrollRight()
		c.ScrollRight() // at 10, the end
		return c
	}

	c := scrolled()
	c.SetContent("0123456789ab") // the end is now 2
	if got := firstLine(c.View()); got != "23456789ab" {
		t.Errorf("shorter content: first line %q, want %q", got, "23456789ab")
	}

	c = scrolled()
	c.SetContent(sideLong + "klmno") // a reload: same start, longer
	if got := firstLine(c.View()); got != "abcdefghij" {
		t.Errorf("reloaded content: first line %q, want the position kept", got)
	}

	c = scrolled()
	c.SetSize(15, 3) // the end is now 5
	if got := firstLine(c.View()); got != "56789abcdefghij" {
		t.Errorf("wider pane: first line %q, want %q", got, "56789abcdefghij")
	}

	c = scrolled()
	c.GotoLeft()
	if got := firstLine(c.View()); got != "0123456789" {
		t.Errorf("GotoLeft: first line %q, want the left edge", got)
	}
}

// TestDiffPaneSideReclamp564: new files and a wider pane re-clamp.
func TestDiffPaneSideReclamp564(t *testing.T) {
	scrolled := func() DiffPane {
		d := NewDiffPane()
		d.SetSize(10, 3)
		d.SetFiles([]git.FileDiff{{Path: "PKGBUILD", Patch: sideLong}})
		d.ScrollRight()
		d.ScrollRight()
		return d
	}

	d := scrolled()
	d.SetFiles([]git.FileDiff{{Path: "PKGBUILD", Patch: "0123456789ab"}})
	if got := firstLine(d.View()); got != "23456789ab" {
		t.Errorf("shorter files: first line %q, want %q", got, "23456789ab")
	}

	d = scrolled()
	d.SetSize(15, 3)
	if got := firstLine(d.View()); got != "56789abcdefghij" {
		t.Errorf("wider pane: first line %q, want %q", got, "56789abcdefghij")
	}
}

// TestContentPaneTabs564: a tab takes four columns, as Lip Gloss draws
// it, so a scrolled line is cut where it is shown; Content keeps the
// tab.
func TestContentPaneTabs564(t *testing.T) {
	const text = "\tabcdefghijkl" // shown as 16 columns
	c := NewContentPane()
	c.SetSize(10, 3)
	c.SetContent(text)
	c.ScrollRight()
	if got := firstLine(c.View()); got != "bcdefghijk" {
		t.Errorf("first line %q after Right, want %q", got, "bcdefghijk")
	}
	if got := c.Content(); got != text {
		t.Errorf("Content = %q, want %q", got, text)
	}
}

func TestSideStep564(t *testing.T) {
	for _, tc := range []struct{ width, want int }{{0, 1}, {1, 1}, {2, 1}, {10, 5}, {11, 5}, {80, 40}} {
		if got := sideStep(tc.width); got != tc.want {
			t.Errorf("sideStep(%d) = %d, want %d", tc.width, got, tc.want)
		}
	}
}

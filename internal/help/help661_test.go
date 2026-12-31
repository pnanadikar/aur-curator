package help

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// words are s's words without colours and table borders, so the same text
// wrapped at two widths gives the same words.
func words(s string) string {
	s = strings.NewReplacer("│", " ", "─", " ", "┼", " ", "|", " ", "-", "").Replace(ansi.Strip(s))
	return strings.Join(strings.Fields(s), "")
}

func widest(s string) int {
	w := 0
	for _, l := range strings.Split(s, "\n") {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

// TestForPagerFits661: the guide fits the terminal, at most 100 columns, so
// no table row is cut. The Help screen it replaces cut them.
func TestForPagerFits661(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	for _, tc := range []struct{ terminal, most, least int }{
		{200, 100, 90}, {100, 100, 90}, {70, 70, 60}, {0, 80, 70}, {10, 45, 30},
	} {
		s, err := ForPager(tc.terminal)
		if err != nil {
			t.Fatal(err)
		}
		if w := widest(s); w > tc.most || w < tc.least {
			t.Errorf("terminal %d: widest line %d, want %d to %d", tc.terminal, w, tc.least, tc.most)
		}
		// The end of the widest table's last cells is there, in one piece
		// or wrapped.
		for _, end := range []string{"step-by-step trace of each operation included.", "print it as plain text."} {
			last := end[strings.LastIndex(end, " ")+1:]
			if !strings.Contains(ansi.Strip(s), last) {
				t.Errorf("terminal %d: %q is cut", tc.terminal, end)
			}
		}
	}
}

// TestForPagerLeastWidth661: a terminal narrower than 40 columns gets the
// guide wrapped at 40: narrower, its tables cannot be read.
func TestForPagerLeastWidth661(t *testing.T) {
	at40, err := ForPager(40)
	if err != nil {
		t.Fatal(err)
	}
	for _, terminal := range []int{39, 10} {
		if s, err := ForPager(terminal); err != nil || s != at40 {
			t.Errorf("terminal %d: not the guide at 40 columns (%v)", terminal, err)
		}
	}
	if s, err := ForPager(41); err != nil || s == at40 {
		t.Errorf("terminal 41: the guide at 40 columns (%v)", err)
	}
}

// TestForPagerColours661: headings and code have colours, ordinary text has
// the terminal's own: not the dark style's 252, a light grey. NO_COLOR, when
// not empty, and TERM=dumb give plain text.
func TestForPagerColours661(t *testing.T) {
	for _, tc := range []struct {
		noColor, term string
		colour        bool
	}{
		{"", "xterm-256color", true},
		{"1", "xterm-256color", false},
		{"", "dumb", false},
	} {
		t.Setenv("NO_COLOR", tc.noColor)
		t.Setenv("TERM", tc.term)
		s, err := ForPager(100)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(s, "\x1b["); got != tc.colour {
			t.Errorf("NO_COLOR=%q TERM=%q: colours %v, want %v", tc.noColor, tc.term, got, tc.colour)
		}
		if strings.Contains(s, "38;5;252") {
			t.Errorf("NO_COLOR=%q TERM=%q: ordinary text has the colour 252", tc.noColor, tc.term)
		}
	}
}

// TestPlain661: no colour whatever the environment, 80 columns, and the same
// words as in the pager.
func TestPlain661(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	s, err := Plain()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "\x1b") {
		t.Error("escapes in the plain guide")
	}
	if w := widest(s); w > 80 || w < 70 {
		t.Errorf("widest line %d, want at most 80", w)
	}
	if !strings.Contains(s, "aur-curator") || !strings.Contains(words(s), "AUR_CURATOR_DEBUG") {
		t.Errorf("not the guide:\n%.200s", s)
	}
}

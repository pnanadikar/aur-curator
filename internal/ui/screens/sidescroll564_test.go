package screens

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/theme"
)

// #564 — Left/Right and h/l scroll the active pane sideways on Package
// Details and Review; Package Details' tab switch starts at the left edge.

var (
	leftKeyMsg  = tea.KeyMsg{Type: tea.KeyLeft}
	rightKeyMsg = tea.KeyMsg{Type: tea.KeyRight}
	hKeyMsg     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}
	lKeyMsg     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}
)

// wideLine is far wider than any pane: "c000 c001 … c099 ".
func wideLine() string {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "c%03d ", i)
	}
	return b.String()
}

// paneFirstLine is a pane view's first line, without styling or padding.
func paneFirstLine(view string) string {
	line, _, _ := strings.Cut(ansi.Strip(view), "\n")
	return strings.TrimRight(line, " ")
}

// assertSideways checks that right moves the pane's first line to a
// later part of wideLine and left brings it back to the start.
func assertSideways(t *testing.T, view func() string, right, left func()) {
	t.Helper()
	start := paneFirstLine(view())
	if !strings.HasPrefix(start, "c000") {
		t.Fatalf("setup: first line %q", start)
	}
	right()
	moved := paneFirstLine(view())
	if i := strings.Index(wideLine(), moved); moved == start || i <= 0 {
		t.Fatalf("after right: first line %q, want a later part of the line", moved)
	}
	left()
	if got := paneFirstLine(view()); got != start {
		t.Fatalf("after left: first line %q, want %q", got, start)
	}
}

func detailWithWideContent() PackageDetailModel {
	m := detailAt(nil, "A")
	m, _ = m.Update(tea.WindowSizeMsg{Width: theme.MinScreenWidth, Height: 40})
	m.contentPane.SetContent(wideLine() + "\n" + manyLines(5))
	return m
}

func TestDetailSideScroll564(t *testing.T) {
	for _, keys := range [][2]tea.KeyMsg{{rightKeyMsg, leftKeyMsg}, {lKeyMsg, hKeyMsg}} {
		t.Run(keys[0].String(), func(t *testing.T) {
			m := detailWithWideContent()
			assertSideways(t, func() string { return m.contentPane.View() },
				func() { m = pressDetail(m, keys[0]) },
				func() { m = pressDetail(m, keys[1]) })
		})
	}
}

// TestDetailSideScrollTabSwitch564: a new tab starts at the left edge,
// even when its content is as wide.
func TestDetailSideScrollTabSwitch564(t *testing.T) {
	m := detailWithWideContent()
	m.tab = TabSummary
	m.diff.Commits = []git.Commit{{Hash: "abcdef1234", Author: "a", Subject: wideLine(), Date: "d"}}
	m = pressDetail(m, rightKeyMsg)
	if strings.HasPrefix(paneFirstLine(m.contentPane.View()), "c000") {
		t.Fatal("setup: Right did not scroll")
	}
	m = pressDetail(m, tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	if m.tab != TabCommits {
		t.Fatalf("setup: tab %d, want Commits", m.tab)
	}
	if got := paneFirstLine(m.contentPane.View()); !strings.HasPrefix(got, "  abcdef1  a") {
		t.Fatalf("Commits after the switch: first line %q, want it from the left edge", got)
	}
}

func TestReviewSideScroll564(t *testing.T) {
	for _, tc := range []struct {
		name     string
		findings bool
	}{{"Diff", false}, {"Findings", true}} {
		t.Run(tc.name, func(t *testing.T) {
			model := reviewWithLongPanes(t)
			model.diffPane.SetFiles([]git.FileDiff{{Patch: wideLine()}})
			model.findingsPane.SetContent(wideLine())
			if tc.findings {
				model.tabs.SetActive(4)
			}
			// Each reads the model as it is after the presses.
			active := func() string { return model.diffPane.View() }
			inactive := func() string { return model.findingsPane.View() }
			if tc.findings {
				active, inactive = inactive, active
			}

			assertSideways(t, active,
				func() { model = pressReview(t, model, rightKeyMsg, lKeyMsg) },
				func() { model = pressReview(t, model, leftKeyMsg, hKeyMsg) })

			model = pressReview(t, model, rightKeyMsg)
			if got := paneFirstLine(inactive()); !strings.HasPrefix(got, "c000") {
				t.Fatalf("the inactive pane moved: first line %q", got)
			}
		})
	}
}

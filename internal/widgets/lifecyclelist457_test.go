package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/lifecycle"
)

// #457 — the package table adapts to its width: State, then Available,
// then Package give up space, then Local, Published, Risk and Available
// are hidden in that order; the header follows the rows.

// widePage is a page wider than the narrowest box: a long name, VCS
// versions in State, a long Available, every optional column filled.
func widePage() []LifecycleEntry {
	return []LifecycleEntry{
		{
			Name: "microsoft-edge-beta-bin", Lifecycle: lifecycle.ReviewPending, Warning: true,
			Versions:   StateVersions{Base: "r1340.e18a0951-1", Reviewed: "r1345.abc12345-1"},
			NextAction: "Act", Available: "r1350.0123456789abcdef-1",
			ConfirmedPublished: "Older", Risk: "No review", LocalCommitsUnknown: true, Updates: 123,
		},
		{
			Name: "yay", Lifecycle: lifecycle.Published, Versions: StateVersions{Head: "12.4.2-1"},
			NextAction: "—", Available: "—", ConfirmedPublished: "Yes", Risk: "NONE",
		},
	}
}

func listAt(entries []LifecycleEntry, width int) LifecycleList {
	l := NewLifecycleList(entries)
	l.SetWidth(width)
	return l
}

// tableLines is the header and the rows, without styling.
func tableLines(l LifecycleList) []string {
	rows := strings.Split(strings.TrimRight(ansi.Strip(l.Render()), "\n"), "\n")
	return append([]string{ansi.Strip(l.HeaderRow())}, rows...)
}

// TestTableFitsWidth457: no line is wider than the width, down to the
// narrowest a page can be with every optional column hidden.
func TestTableFitsWidth457(t *testing.T) {
	entries := widePage()
	narrowest := fitLayout(entries, 1, hideLevels).total()
	for w := 200; w >= narrowest; w-- {
		for _, line := range tableLines(listAt(entries, w)) {
			if got := lipgloss.Width(line); got > w {
				t.Fatalf("width %d: a line is %d cells:\n%q", w, got, line)
			}
		}
	}
}

// TestTableHeaderFollowsLayout457: at every width the labels sit over
// their columns, and a hidden column's label is hidden.
func TestTableHeaderFollowsLayout457(t *testing.T) {
	entries := widePage()
	cells := map[string]string{
		"Next Action": "Act", "Available": "r1350", "Published": "Older",
		"Risk": "No review", "Local": "?", "Behind": "↑123",
	}
	for _, w := range []int{0, 160, 140, 122, 110, 100, 90, 80} {
		lines := tableLines(listAt(entries, w))
		header, row := lines[0], lines[1]
		for label, cell := range cells {
			inHeader, inRow := strings.Contains(header, label), strings.Contains(row, cell)
			if inHeader != inRow {
				t.Fatalf("width %d: label %q shown %v, cell %q shown %v\n%s\n%s", w, label, inHeader, cell, inRow, header, row)
			}
			if inHeader {
				if h, r := cellStart(t, header, label), cellStart(t, row, cell); h != r {
					t.Errorf("width %d: %s label at %d, cell at %d\n%s\n%s", w, label, h, r, header, row)
				}
			}
		}
	}
}

// TestTableGivesUpSpaceInOrder457: State gives up space before Available,
// Available before Package, and a column is hidden only when shrinking
// cannot make the page fit; columns go Local, Published, Risk, Available.
func TestTableGivesUpSpaceInOrder457(t *testing.T) {
	entries := widePage()
	full := fitLayout(entries, 0, 0)
	if full.state <= stateLabelWidth(entries) || full.total() <= 122 {
		t.Fatalf("setup: the page must not fit 122 cells: %+v", full)
	}
	hiddenAt := func(tl tableLayout) int {
		n := 0
		for _, shown := range []bool{tl.showLocal, tl.showPub, tl.showRisk, tl.showAvail} {
			if !shown {
				n++
			}
		}
		return n
	}
	prevHidden := 0
	for w := full.total(); w >= 60; w-- {
		tl := listAt(entries, w).layout(entries)
		h := hiddenAt(tl)
		// Hidden in order: Local first, Available last.
		order := []bool{tl.showLocal, tl.showPub, tl.showRisk, tl.showAvail}
		for i := range order {
			if order[i] != (i >= h) {
				t.Fatalf("width %d: hidden %d, shown %v: not in order", w, h, order)
			}
		}
		if h < prevHidden {
			t.Fatalf("width %d: %d hidden after %d at a wider width", w, h, prevHidden)
		}
		prevHidden = h
		if h > 0 && fitLayout(entries, w, h-1).total() <= w {
			t.Fatalf("width %d: %d hidden though %d fit", w, h, h-1)
		}
		if tl.avail < full.avail && tl.state > stateLabelWidth(entries) {
			t.Fatalf("width %d: Available shrank (%d) before State (%d)", w, tl.avail, tl.state)
		}
		if tl.name < nameColWidth && tl.showAvail && tl.avail > availableMinWidth {
			t.Fatalf("width %d: Package shrank (%d) before Available (%d)", w, tl.name, tl.avail)
		}
		if tl.showAvail && tl.avail < availableMinWidth {
			t.Fatalf("width %d: Available %d, under its minimum", w, tl.avail)
		}
		if tl.name < longestName(entries) {
			t.Fatalf("width %d: Package %d, narrower than the longest name", w, tl.name)
		}
	}
	if prevHidden != hideLevels {
		t.Fatalf("at 60 cells %d columns hidden, want all %d", prevHidden, hideLevels)
	}
}

// TestTableNamesNotCut457: a name is never cut below the page's longest
// name, so microsoft-edge-beta-bin shows whole at every width.
func TestTableNamesNotCut457(t *testing.T) {
	for w := 160; w >= 60; w-- {
		row := tableLines(listAt(widePage(), w))[1]
		if !strings.Contains(row, "microsoft-edge-beta-bin ") {
			t.Fatalf("width %d: name cut: %q", w, row)
		}
	}
}

// TestTablePreferredWidths457: with room, or no width set, every column
// is at its preferred width and nothing is hidden.
func TestTablePreferredWidths457(t *testing.T) {
	entries := widePage()
	want := fitLayout(entries, 0, 0)
	for _, w := range []int{0, want.total(), want.total() + 50} {
		got := listAt(entries, w).layout(entries)
		if got.name != nameColWidth || got.avail != want.avail || got.state != want.state ||
			!got.showAvail || !got.showPub || !got.showRisk || !got.showLocal {
			t.Errorf("width %d: %+v, want preferred %+v", w, got, want)
		}
	}
}

// TestStateLayoutMax457: a narrower State drops the bases, then cuts the
// versions, never the state.
func TestStateLayoutMax457(t *testing.T) {
	entries := widePage()
	label := stateLabelWidth(entries)
	for maxW := StateColMaxWidth; maxW >= 1; maxW-- {
		cells, w := stateLayoutMax(entries, maxW)
		if w > max(maxW, label) {
			t.Fatalf("max %d: width %d", maxW, w)
		}
		for i, c := range cells {
			label := entries[i].stateLabel()
			if !strings.HasPrefix(c, label) {
				t.Fatalf("max %d: state cut: %q", maxW, c)
			}
			// Versions cut away entirely leave the state alone, not a
			// lone "…".
			if rest := strings.TrimSpace(c[len(label):]); rest == "…" {
				t.Fatalf("max %d: a lone mark: %q", maxW, c)
			}
		}
	}
}

// TestAvailableWidth457: Available is as wide as its page's longest
// value, between its label and 25 cells, so a page of "—" leaves the
// room to State (found in the manual check).
func TestAvailableWidth457(t *testing.T) {
	for _, tc := range []struct {
		values []string
		want   int
	}{
		{[]string{"—", "—"}, len(availableLabel)},
		{[]string{"—", "?", "not on AUR"}, 10},
		{[]string{"1.2.3-1", "r1350.0123456789abcdef-1"}, 24},
		{[]string{strings.Repeat("9", 40)}, AvailableColWidth},
		{nil, len(availableLabel)},
	} {
		var entries []LifecycleEntry
		for _, v := range tc.values {
			entries = append(entries, LifecycleEntry{Name: "p", Lifecycle: lifecycle.Merged, Available: v})
		}
		if got := availableWidth(entries); got != tc.want {
			t.Errorf("%q: width %d, want %d", tc.values, got, tc.want)
		}
	}

	// Dan's page at a 122-cell box: State keeps its versions whole.
	page := []LifecycleEntry{
		{Name: "duplicati-bin", Lifecycle: lifecycle.Approved, Versions: StateVersions{Base: "2.4.0.1-2", Reviewed: "2.4.1.0-1"}, NextAction: "Merge", Available: "—", ConfirmedPublished: "No", Risk: "HIGH", Updates: 21},
		{Name: "microsoft-edge-beta-bin", Lifecycle: lifecycle.Published, Versions: StateVersions{Head: "160.0.3712.12-1"}, NextAction: "—", Available: "—", ConfirmedPublished: "Yes", Risk: "HIGH"},
		{Name: "visual-studio-code-bin", Lifecycle: lifecycle.Approved, Versions: StateVersions{Base: "1.149.0-1", Reviewed: "1.150.1-1"}, NextAction: "Merge", Available: "—", ConfirmedPublished: "No", Risk: "HIGH", Updates: 376},
	}
	rows := tableLines(listAt(page, 122))
	for _, want := range []string{"→ 2.4.1.0-1", "160.0.3712.12-1", "→ 1.150.1-1"} {
		if !strings.Contains(strings.Join(rows, "\n"), want) {
			t.Errorf("a version cut, %q missing:\n%s", want, strings.Join(rows, "\n"))
		}
	}
}

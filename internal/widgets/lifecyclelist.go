package widgets

import (
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/theme"
)

// AvailableColWidth is the Available column's greatest width in cells: a
// version longer than it is cut with "…" (#331). A page whose values are
// shorter takes only what they need (availableWidth, #457).
const AvailableColWidth = 25

// Column widths in cells. The table's layout (tableLayout) shares them
// between HeaderRow and Render, so the header's labels sit over their
// columns (#448). State has no constant: its width depends on the page
// (stateLayout). Published, Risk and Local are as wide as their label or
// longest value (#457).
const (
	nameColWidth       = 24
	nextActionColWidth = 12
	publishedColWidth  = 9 // "Published"
	riskColWidth       = 9 // "No review"
	localColWidth      = 5 // "Local"
)

// The narrowest the shrinking columns get before columns are hidden
// (#457): Available's versions are cut with "…" down to availableMinWidth
// (or the page's own width when that is less); Package is never cut
// below its page's longest name (nor its label).
const (
	availableMinWidth = 10
	packageLabel      = "Package"
	availableLabel    = "Available"
	behindLabel       = "Behind"
	columnGap         = "  "
)

// stateHeader is the State column's header label. The column is never
// narrower than it.
const stateHeader = "State"

// StateColMaxWidth is the State column's greatest width in cells, versions
// included (tui-dashboard-wireframe.md § State, #428).
const StateColMaxWidth = 34

// StateVersions are the versions the State column shows after the state
// (tui-dashboard-wireframe.md § State, #428). Each is the PKGBUILD's
// "[epoch:]pkgver-pkgrel" at a commit, or "" when it was not read or
// could not be.
type StateVersions struct {
	Base     string // at the review's base commit
	Reviewed string // at the review's reviewed commit (UpstreamCommit)
	Head     string // at local master HEAD

	// FirstReview: the review has no base commit, so Base is "" by
	// design, not because its read failed.
	FirstReview bool
}

// stateParts splits what the State cell shows after the state: base is
// the version before the arrow, arrow says whether there is an arrow, and
// target is the version the row is about. Review Pending and Approved show
// base → reviewed ("→ reviewed" on a first review); Rejected shows the
// reviewed version; Merged to Published show the version at master HEAD.
// All are empty when there is nothing to show, including when a version
// could not be read: never half a pair.
func stateParts(state lifecycle.State, v StateVersions) (base string, arrow bool, target string) {
	switch state {
	case lifecycle.ReviewPending, lifecycle.Approved:
		switch {
		case v.Reviewed == "":
			return "", false, ""
		case v.FirstReview:
			return "", true, v.Reviewed
		case v.Base == "":
			return "", false, ""
		}
		return v.Base, true, v.Reviewed
	case lifecycle.Rejected:
		return "", false, v.Reviewed
	case lifecycle.Merged, lifecycle.Built, lifecycle.Confirmed, lifecycle.Published:
		return "", false, v.Head
	default:
		return "", false, ""
	}
}

// stateLayout returns each row's State cell text for a page, and the
// column's width (tui-dashboard-wireframe.md § State, #428).
//
// The versions line up across the page: the state names are padded to
// the longest one, what comes before the target version ("base → " or
// "→ ") is right-aligned, so arrows sit in one column and every target
// version starts in the same column. A row with no versions shows its
// state alone.
//
// The column is at most StateColMaxWidth cells. When the page does not
// fit, the pairs drop their base version; a cell still too long is cut
// with "…". The state itself is never cut. The width is never less than
// the header label, and with no rows it is the label's width.
func stateLayout(entries []LifecycleEntry) (cells []string, width int) {
	return stateLayoutMax(entries, StateColMaxWidth)
}

// stateLabelWidth is the narrowest the State column can be on a page: its
// longest state label, never cut, or the header label (#457).
func stateLabelWidth(entries []LifecycleEntry) int {
	w := len(stateHeader)
	for _, e := range entries {
		w = max(w, lipgloss.Width(e.stateLabel()))
	}
	return w
}

// stateLayoutMax is stateLayout with the column at most maxW cells, for a
// table short of space (#457); maxW is raised to stateLabelWidth, so the
// state itself is never cut.
func stateLayoutMax(entries []LifecycleEntry, maxW int) (cells []string, width int) {
	maxW = max(maxW, stateLabelWidth(entries))
	build := func(dropBase bool) ([]string, int) {
		prefixes := make([]string, len(entries))
		targets := make([]string, len(entries))
		nameW, prefixW := 0, 0
		for i, e := range entries {
			base, arrow, target := stateParts(e.Lifecycle, e.Versions)
			if target == "" {
				continue
			}
			switch {
			case arrow && base != "" && !dropBase:
				prefixes[i] = base + " → "
			case arrow:
				prefixes[i] = "→ "
			}
			targets[i] = target
			nameW = max(nameW, lipgloss.Width(e.stateLabel()))
			prefixW = max(prefixW, lipgloss.Width(prefixes[i]))
		}
		out := make([]string, len(entries))
		w := len(stateHeader)
		for i, e := range entries {
			if targets[i] == "" {
				out[i] = e.stateLabel()
			} else {
				out[i] = padRight(e.stateLabel(), nameW) + " " +
					strings.Repeat(" ", prefixW-lipgloss.Width(prefixes[i])) + prefixes[i] + targets[i]
			}
			w = max(w, lipgloss.Width(out[i]))
		}
		return out, w
	}

	cells, width = build(false)
	if width > maxW {
		cells, width = build(true)
	}
	if width > maxW {
		for i, c := range cells {
			if lipgloss.Width(c) <= maxW {
				continue
			}
			// Cut the versions, never the state. When no version
			// character is left, the state alone, not the state and a
			// lone "…" (#457).
			label := entries[i].stateLabel()
			if maxW <= lipgloss.Width(label) {
				cells[i] = label
				continue
			}
			cut := ansi.Truncate(c, maxW, "…")
			if strings.TrimSpace(strings.TrimSuffix(cut, "…")[len(label):]) == "" {
				cut = label
			}
			cells[i] = cut
		}
		width = maxW
	}
	return cells, width
}

// stateText returns one row's State cell as it would show on a page of its
// own.
func stateText(state lifecycle.State, v StateVersions) string {
	cells, _ := stateLayout([]LifecycleEntry{{Lifecycle: state, Versions: v}})
	return cells[0]
}

// padRight pads s with spaces to w display cells. "…", "—" and "→" are
// several bytes but one cell (#325).
func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
}

// LifecycleEntry holds one package's name and its computed lifecycle state.
type LifecycleEntry struct {
	Name               domain.PackageName
	Lifecycle          lifecycle.State
	Updates            int
	NextAction         string
	Available          string
	ConfirmedPublished string // the Published column: "Yes", "Older", "No"
	Risk               string

	// LocalCommits is the number of commits on local master that are not
	// on upstream (workflow.md § Local Commits Not on Upstream).
	// LocalCommitsUnknown means that check failed: the column shows "? local",
	// never blank, so a failed check is not mistaken for "none".
	LocalCommits        int
	LocalCommitsUnknown bool

	// Versions are shown after the state in the State column (#428).
	// Lifecycle stays the bare state: sorting and filtering use it.
	Versions StateVersions

	// Unknown: a read the state depends on failed, so there is no state
	// (Lifecycle is "", which shows no versions); State shows "unknown"
	// (#404).
	Unknown bool
	// Warning: the row's last load had a failed read, whether or not the
	// state depends on it; State starts with "⚠ " (#404).
	Warning bool
}

// stateLabel is the start of the State cell: the state, or "unknown",
// after "⚠ " when the row has a failed read
// (tui-dashboard-wireframe.md § State).
func (e LifecycleEntry) stateLabel() string {
	label := string(e.Lifecycle)
	if e.Unknown {
		label = stateUnknownLabel
	}
	if e.Warning {
		label = stateWarningMark + label
	}
	return label
}

// stateUnknownLabel and stateWarningMark are how State shows an unknown
// state and a row with a failed read (#404).
const (
	stateUnknownLabel = "unknown"
	stateWarningMark  = "⚠ "
)

// LifecycleList renders a scrollable package list with lifecycle status,
// cursor navigation, search filtering, lifecycle state filtering, and
// sorting.
type LifecycleList struct {
	entries  []LifecycleEntry
	cursor   int
	page     int // 0-based page index for pagination
	pageSize int
	filter   lifecycle.State // zero value means "all"
	sortBy   string          // "name" or "updates"
	search   string
	// width is the cells the table may take; 0 means no limit (#457).
	width int
}

// NewLifecycleList creates a LifecycleList from a set of lifecycle entries.
func NewLifecycleList(entries []LifecycleEntry) LifecycleList {
	return LifecycleList{
		entries:  entries,
		pageSize: 20,
		filter:   "",
		sortBy:   "name",
	}
}

// SetWidth sets the cells the table may take, header and rows alike; 0
// means no limit. When a page does not fit, its columns shrink and then
// the lowest-priority ones are hidden (tableLayout, #457).
func (l *LifecycleList) SetWidth(w int) {
	l.width = max(w, 0)
}

// Width returns the width set by SetWidth; 0 means no limit.
func (l LifecycleList) Width() int { return l.width }

// SetPageSize sets the number of rows per page. The cursor stays on the
// same row of the whole list: its page and position are worked out again
// for the new size (#616). A resize, such as the
// operations panel growing when an operation starts, must not move it.
func (l *LifecycleList) SetPageSize(n int) {
	pos := l.page*l.pageSize + l.cursor
	l.pageSize = n
	if n <= 0 {
		l.page, l.cursor = 0, 0
		return
	}
	l.setPosition(pos)
}

// Select moves the cursor to the package named name, on whatever page of
// the filtered, sorted list it is, and reports whether it is there. When
// it is not, the cursor does not move (#616).
func (l *LifecycleList) Select(name domain.PackageName) bool {
	for i, e := range l.sorted(l.filtered()) {
		if e.Name == name {
			l.setPosition(i)
			return true
		}
	}
	return false
}

// setPosition puts the cursor on row pos of the filtered, sorted list.
// The page size must be positive.
func (l *LifecycleList) setPosition(pos int) {
	l.page = pos / l.pageSize
	l.cursor = pos % l.pageSize
}

// PageSize returns the current page size.
func (l LifecycleList) PageSize() int {
	return l.pageSize
}

// SetFilter sets the lifecycle filter. Pass zero value for "all".
func (l *LifecycleList) SetFilter(f lifecycle.State) {
	l.filter = f
	l.cursor = 0
	l.page = 0
}

// SetSearch sets the search text for name filtering.
func (l *LifecycleList) SetSearch(s string) {
	l.search = s
	l.cursor = 0
	l.page = 0
}

// SetSort sets the sort mode ("name" or "updates").
func (l *LifecycleList) SetSort(s string) {
	l.sortBy = s
}

// VisibleEntries returns the entries for the current page, already
// filtered and sorted.
func (l LifecycleList) VisibleEntries() []LifecycleEntry {
	filtered := l.filtered()
	sorted := l.sorted(filtered)
	start := l.page * l.pageSize
	if start >= len(sorted) {
		return nil
	}
	end := start + l.pageSize
	if end > len(sorted) {
		end = len(sorted)
	}
	result := make([]LifecycleEntry, end-start)
	copy(result, sorted[start:end])
	return result
}

// TotalPages returns the number of pages.
func (l LifecycleList) TotalPages() int {
	filtered := l.filtered()
	sorted := l.sorted(filtered)
	if len(sorted) == 0 {
		return 1
	}
	return (len(sorted) + l.pageSize - 1) / l.pageSize
}

// Cursor returns the current cursor position within the visible page.
func (l LifecycleList) Cursor() int {
	return l.cursor
}

// SetCursor sets the cursor position, clamping to the current page.
func (l *LifecycleList) SetCursor(c int) {
	visible := l.VisibleEntries()
	if len(visible) == 0 {
		l.cursor = 0
		return
	}
	if c < 0 {
		l.cursor = 0
		return
	}
	if c >= len(visible) {
		l.cursor = len(visible) - 1
		return
	}
	l.cursor = c
}

// CursorUp moves the cursor up one row. On the first row of any page but
// the first, it moves to the previous page with the cursor on its last
// row, the mirror of CursorDown (#447).
func (l *LifecycleList) CursorUp() {
	if l.cursor > 0 {
		l.cursor--
		return
	}
	if l.page == 0 {
		return
	}
	l.page--
	l.cursor = max(len(l.VisibleEntries())-1, 0)
}

// CursorDown moves the cursor down one row. On the last row of a full
// page, it moves to the next page with the cursor on its first row.
func (l *LifecycleList) CursorDown() {
	visible := l.VisibleEntries()
	if l.cursor < len(visible)-1 {
		l.cursor++
		return
	}
	if len(visible) == l.pageSize {
		l.NextPage()
	}
}

// NextPage moves to the next page if available.
func (l *LifecycleList) NextPage() {
	if l.page < l.TotalPages()-1 {
		l.page++
		l.cursor = 0
	}
}

// PrevPage moves to the previous page if available.
func (l *LifecycleList) PrevPage() {
	if l.page > 0 {
		l.page--
		l.cursor = 0
	}
}

// Filter returns the current lifecycle filter.
func (l LifecycleList) Filter() lifecycle.State {
	return l.filter
}

// filtered returns entries matching the current search and lifecycle filter.
func (l LifecycleList) filtered() []LifecycleEntry {
	var result []LifecycleEntry
	for _, e := range l.entries {
		if l.filter != "" && e.Lifecycle != l.filter {
			continue
		}
		if l.search != "" && !strings.Contains(strings.ToLower(string(e.Name)), strings.ToLower(l.search)) {
			continue
		}
		result = append(result, e)
	}
	return result
}

// lifecycleOrder returns the sort priority for a lifecycle state.
// Lower values sort first.
func lifecycleOrder(s lifecycle.State) int {
	switch s {
	case lifecycle.NotReviewed:
		return 0
	case lifecycle.ReviewPending:
		return 1
	case lifecycle.Approved:
		return 2
	case lifecycle.Merged:
		return 3
	case lifecycle.Built:
		return 4
	case lifecycle.Confirmed:
		return 5
	case lifecycle.Published:
		return 6
	case lifecycle.Rejected:
		return 7
	default:
		return 8
	}
}

// sorted returns entries sorted by the current sort mode.
func (l LifecycleList) sorted(entries []LifecycleEntry) []LifecycleEntry {
	sorted := make([]LifecycleEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		switch l.sortBy {
		case "lifecycle":
			oi := lifecycleOrder(sorted[i].Lifecycle)
			oj := lifecycleOrder(sorted[j].Lifecycle)
			if oi != oj {
				return oi < oj
			}
			return strings.ToLower(string(sorted[i].Name)) < strings.ToLower(string(sorted[j].Name))
		case "updates":
			return sorted[i].Updates > sorted[j].Updates
		default:
			return strings.ToLower(string(sorted[i].Name)) < strings.ToLower(string(sorted[j].Name))
		}
	})
	return sorted
}

// tableLayout is one page's columns: each width, which optional columns
// are shown, and the State cells (#457). HeaderRow and Render both use
// it, so the labels stay over their columns.
type tableLayout struct {
	name, state, avail int
	stateCells         []string
	behind             int // the Behind label or the widest ↑N

	showAvail, showPub, showRisk, showLocal bool
}

// hideLevels is how many optional columns can be hidden: Local, then
// Published, then Risk, then Available (#457). Package, State, Next Action
// and Behind are never hidden.
const hideLevels = 4

// total is the widest line the layout draws: the header, or a row with
// the widest ↑N.
func (t tableLayout) total() int {
	w := 2 + t.name + len(columnGap) + t.state + len(columnGap) + nextActionColWidth
	for _, c := range []struct {
		shown bool
		width int
	}{{t.showAvail, t.avail}, {t.showPub, publishedColWidth}, {t.showRisk, riskColWidth}, {t.showLocal, localColWidth}} {
		if c.shown {
			w += len(columnGap) + c.width
		}
	}
	return w + len(columnGap) + t.behind
}

// layout lays out a page within the list's width (tui-dashboard-wireframe.md
// § Column Widths, #457): with the fewest columns hidden that lets the
// page fit, or all four hidden when nothing else does. With no width set,
// every column is at its preferred width.
func (l LifecycleList) layout(entries []LifecycleEntry) tableLayout {
	for hidden := 0; ; hidden++ {
		t := fitLayout(entries, l.width, hidden)
		if l.width == 0 || t.total() <= l.width || hidden == hideLevels {
			return t
		}
	}
}

// fitLayout lays out a page with hidden optional columns hidden, then
// gives up space in order until it fits in width: State drops its base
// versions and then cuts them (stateLayoutMax), Available cuts its
// versions down to availableMinWidth, Package cuts names down to the
// page's longest one. 0 means no limit.
func fitLayout(entries []LifecycleEntry, width, hidden int) tableLayout {
	t := tableLayout{
		name:      nameColWidth,
		avail:     availableWidth(entries),
		behind:    len(behindLabel),
		showLocal: hidden < 1,
		showPub:   hidden < 2,
		showRisk:  hidden < 3,
		showAvail: hidden < 4,
	}
	for _, e := range entries {
		if e.Updates > 0 {
			t.behind = max(t.behind, lipgloss.Width(behindText(e.Updates)))
		}
	}
	t.stateCells, t.state = stateLayout(entries)
	if width == 0 {
		return t
	}
	if over := t.total() - width; over > 0 {
		t.stateCells, t.state = stateLayoutMax(entries, t.state-over)
	}
	if over := t.total() - width; over > 0 && t.showAvail {
		t.avail = max(min(availableMinWidth, t.avail), t.avail-over)
	}
	if over := t.total() - width; over > 0 {
		t.name = max(longestName(entries), t.name-over)
	}
	return t
}

// availableWidth is the Available column's width on a page: its longest
// value, at least the label, at most AvailableColWidth. A page of "—"
// takes 9 cells, not 25 (#457).
func availableWidth(entries []LifecycleEntry) int {
	w := len(availableLabel)
	for _, e := range entries {
		w = max(w, lipgloss.Width(e.Available))
	}
	return min(w, AvailableColWidth)
}

// longestName is the narrowest the Package column gets on a page: its
// longest name, at most nameColWidth, or the label.
func longestName(entries []LifecycleEntry) int {
	w := len(packageLabel)
	for _, e := range entries {
		w = max(w, min(lipgloss.Width(string(e.Name)), nameColWidth))
	}
	return w
}

// behindText is the Behind cell for n commits behind.
func behindText(n int) string { return "↑" + strconv.Itoa(n) }

// cutTo cuts s to w cells, marking the cut with "…", and pads it to w.
// By characters, never bytes: "→", "…" and "—" are several bytes but one
// cell (#325, #331, #351).
func cutTo(s string, w int) string {
	if lipgloss.Width(s) > w {
		r := []rune(s)
		s = string(r[:max(w-1, 0)]) + "…"
	}
	return padRight(s, w)
}

// Render renders the package list with cursor, lifecycle status, and
// upstream update count columns, laid out to the list's width (#457).
func (l LifecycleList) Render() string {
	entries := l.VisibleEntries()
	if len(entries) == 0 {
		return theme.SubtleStyle().Render("No packages match the current filter.")
	}

	t := l.layout(entries)

	var b strings.Builder
	for i, e := range entries {
		var prefix string
		if i == l.cursor {
			prefix = "> "
		} else {
			prefix = "  "
		}

		// Name column: always exactly t.name cells, cut with "…". AUR names
		// are ASCII, so cutting by characters is cutting by cells (#325).
		name := cutTo(string(e.Name), t.name)
		trimmed := strings.TrimRight(name, " ")
		nameCol := prefix + theme.HeaderStyle().Render(trimmed) + name[len(trimmed):]

		lifecycleStyle := lifecycleStyle(e.Lifecycle)
		// The warning mark in the error colour, the state in its colour,
		// then its versions unstyled (#428, #404).
		st := t.stateCells[i]
		label := e.stateLabel()
		var lifecycleCol string
		if e.Warning {
			lifecycleCol = theme.ErrorStyle().Render(strings.TrimSpace(stateWarningMark)) + " " +
				lifecycleStyle.Render(label[len(stateWarningMark):])
		} else {
			lifecycleCol = lifecycleStyle.Render(label)
		}
		lifecycleCol += st[len(label):]
		lifecycleCol += strings.Repeat(" ", max(t.state-lipgloss.Width(st), 0))

		// Next Action values fit the column; cut without a mark, as
		// before (#351).
		na := e.NextAction
		if r := []rune(na); len(r) > nextActionColWidth {
			na = string(r[:nextActionColWidth])
		}
		cols := []string{nameCol, lifecycleCol, padRight(na, nextActionColWidth)}

		if t.showAvail {
			cols = append(cols, cutTo(e.Available, t.avail))
		}

		if t.showPub {
			var confPubStyle lipgloss.Style
			switch e.ConfirmedPublished {
			case "Yes":
				confPubStyle = theme.SubtleStyle().Foreground(lipgloss.Color("42"))
			case "Older":
				// Published, but a merged update is not built and
				// published yet: worth a look (P5, #583), like Package
				// Details' "An update merged since … is not built yet".
				confPubStyle = theme.CautionStyle()
			default:
				confPubStyle = theme.DimmedStyle()
			}
			cols = append(cols, confPubStyle.Render(cutTo(e.ConfirmedPublished, publishedColWidth)))
		}

		if t.showRisk {
			var riskStyle lipgloss.Style
			switch e.Risk {
			// Problems take messages.md P5's two looks (#583).
			case "HIGH":
				riskStyle = theme.ErrorStyle()
			case "MEDIUM":
				riskStyle = theme.CautionStyle()
			case "LOW", "NONE":
				riskStyle = theme.SubtleStyle().Foreground(lipgloss.Color("34"))
			default:
				riskStyle = theme.DimmedStyle()
			}
			cols = append(cols, riskStyle.Render(cutTo(e.Risk, riskColWidth)))
		}

		if t.showLocal {
			// Local: commits on master not on upstream. The header names
			// the column (#448): blank when none, the count when some, "?"
			// when the check failed.
			localText := ""
			switch {
			case e.LocalCommitsUnknown:
				localText = "?"
			case e.LocalCommits > 0:
				localText = strconv.Itoa(e.LocalCommits)
			}
			cols = append(cols, theme.CautionStyle().Render(cutTo(localText, localColWidth)))
		}

		b.WriteString(strings.Join(cols, columnGap))
		if e.Updates > 0 {
			b.WriteString(columnGap + theme.SubtleStyle().Render(behindText(e.Updates)))
		}
		b.WriteString("\n")
	}
	if pad := l.pageSize - len(entries); pad > 0 {
		b.WriteString(strings.Repeat("\n", pad))
	}
	return b.String()
}

// HeaderRow returns the row that names the columns, for the current page
// (tui-dashboard-wireframe.md § Header Row, #448). Each label starts where
// its column starts: Package after the two-cell cursor prefix, the others
// at the page's layout (#457), hidden columns' labels hidden. Behind
// labels the trailing ↑N count, which has no fixed width because it is
// last. The header is returned even when no rows match the filter, so the
// layout does not move.
func (l LifecycleList) HeaderRow() string {
	t := l.layout(l.VisibleEntries())
	labels := []string{
		"  " + padRight(packageLabel, t.name),
		padRight(stateHeader, t.state),
		padRight("Next Action", nextActionColWidth),
	}
	if t.showAvail {
		labels = append(labels, padRight(availableLabel, t.avail))
	}
	if t.showPub {
		labels = append(labels, padRight("Published", publishedColWidth))
	}
	if t.showRisk {
		labels = append(labels, padRight("Risk", riskColWidth))
	}
	if t.showLocal {
		labels = append(labels, padRight("Local", localColWidth))
	}
	labels = append(labels, behindLabel)
	return theme.SubtleStyle().Render(strings.Join(labels, columnGap))
}

func lifecycleStyle(s lifecycle.State) lipgloss.Style {
	switch s {
	case lifecycle.Approved:
		return theme.SubtleStyle().Foreground(lipgloss.Color("78"))
	case lifecycle.ReviewPending:
		// A review waiting for you: worth a look (P5, #583).
		return theme.CautionStyle()
	case lifecycle.Rejected:
		return theme.ErrorStyle()
	default:
		return theme.DimmedStyle()
	}
}

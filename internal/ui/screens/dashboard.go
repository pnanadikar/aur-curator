package screens

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/debug"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/overlay"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// PackagesLoadedMsg carries the result of a catalog.Packages() call —
// the curated package set discovered by a live filesystem scan.
//
// Skipped contains packages that were discovered but excluded from display
// because an origin or upstream remote is missing (i.e., they were not
// added through the Import flow), or because the directory's name is not
// a valid package name (#504). A clone git cannot read is not skipped: it
// is listed, with its failed reads shown (#404). Each skipped package has
// already had its reason written to the persistent error log.
//
// Err ends the load: the catalog could not be read, git could not be
// started, or the load was cancelled or timed out (#513). Packages and
// Skipped are then empty.
type PackagesLoadedMsg struct {
	Packages []domain.PackageName
	Skipped  []domain.PackageName
	Err      error
	TraceCtx context.Context
}

// CardID identifies a summary card by name rather than positional index.
// Each constant corresponds to one card in the dashboard's SummaryCard row.
type CardID string

// The summary cards; dashboardCards gives their row order.
const (
	CardPackages  CardID = "packages"
	CardAUR       CardID = "aur"
	CardFetched   CardID = "fetched"
	CardToReview  CardID = "to_review"
	CardApproved  CardID = "approved"
	CardBuilt     CardID = "built"
	CardFailed    CardID = "failed"
	CardConfirmed CardID = "confirmed"
	CardMerged    CardID = "merged"
)

// cardDef describes one summary card: its ID, the short label shown on
// the card, and the descriptive text shown in the toolbar's Filter: line
// while the card is selected.
type cardDef struct {
	ID     CardID
	Label  string
	Filter string
}

// dashboardCards defines the summary cards in display order. It is the
// only place card order, labels and filter text are set
// (tui-dashboard-wireframe.md § 2).
var dashboardCards = []cardDef{
	{ID: CardPackages, Label: "Packages", Filter: "Packages"},
	{ID: CardAUR, Label: "AUR", Filter: "AUR fetch pending"},
	{ID: CardFetched, Label: "Fetched", Filter: "Fetched (not merged)"},
	{ID: CardToReview, Label: "To review", Filter: "Review Pending"},
	{ID: CardApproved, Label: "Approved", Filter: "Approved (not merged)"},
	{ID: CardMerged, Label: "Merged", Filter: "Merged (not built)"},
	{ID: CardBuilt, Label: "Built", Filter: "Built (not confirmed)"},
	{ID: CardConfirmed, Label: "Confirmed", Filter: "Confirmed (unpublished)"},
	{ID: CardFailed, Label: "Failed", Filter: "Last build failed"},
}

// CardFilter is a predicate that determines whether a package matches
// the filter semantics of a given summary card.
type CardFilter func(r cardRow) bool

// cardRow is what a card predicate sees of one package, all from its
// snapshot and the AUR check. A predicate is a pure function of it: it
// never reads the model, so copies of the model cannot disagree.
type cardRow struct {
	Pkg   domain.PackageName
	State lifecycle.State // "" when unknown
	// Latest is the latest build attempt (or nil) — the record that says
	// how the most recent build went. The last success is not here: the
	// state already reflects it (#309).
	Latest        *domain.Build
	CommitsBehind int
	AURStale      bool
}

// DashboardModel is the Dashboard screen: one row per curated package,
// the summary cards, and the package actions.
type DashboardModel struct {
	deps     deps.Dependencies
	packages []domain.PackageName
	// snaps holds each package's last snapshot, from the App (#404). The
	// rows, the cards and the actions all read it, and nothing else about
	// the package.
	snaps         map[domain.PackageName]pkgstate.Snapshot
	aurUpdates    []aurinfo.VersionPair // bulk AUR update check results
	aurStaleByPkg map[domain.PackageName]bool
	aurChecked    bool  // an AUR check result has arrived (#331)
	aurCheckErr   error // non-nil: the last AUR check failed as a whole
	loadErr       error
	// skipped are the packages the last load left out (PackagesLoadedMsg.
	// Skipped). The App's status bar names them (#513).
	skipped     []domain.PackageName
	loading     bool
	allData     bool
	lastRefresh time.Time // the last successful package-list load (#532)
	// aurInFlight counts AUR checks started and not yet answered: two
	// quick r presses stay "checking" until both are back (#580).
	aurInFlight int
	lastHeight  int
	width       int

	// helpOpen shows the full action help in place of the compact bar
	// (tui-package-details.md § Action Bar Convention).
	helpOpen bool

	// gate runs the Build confirmation flow (workflow.md § Build
	// Confirmation), shared with Package Details (#320).
	gate BuildGate
	// confirmGate runs the Confirm flow (workflow.md § Confirm
	// Confirmation, #525).
	confirmGate ConfirmGate

	summary    map[CardID]widgets.Card
	cards      []widgets.SummaryCard
	cardSel    int // index into dashboardCards (-1 = none)
	cardID     CardID
	cardFilter CardFilter

	cardFilterMap map[CardID]CardFilter

	toolbar widgets.DashboardToolbar
	pkgList widgets.LifecycleList
	keys    dashboardKeys
}

type dashboardKeys struct {
	nextCardKey key.Binding
	prevCardKey key.Binding
	fetchKey    key.Binding
	mergeKey    key.Binding
	buildKey    key.Binding
	confirmKey  key.Binding
	publishKey  key.Binding
	refreshKey  key.Binding
	sortKey     key.Binding
	helpKey     key.Binding
}

func newDashboardKeys() dashboardKeys {
	return dashboardKeys{
		nextCardKey: key.NewBinding(
			key.WithKeys("ctrl+pgdown"),
			key.WithHelp("^pgdn", "Next Card"),
		),
		prevCardKey: key.NewBinding(
			key.WithKeys("ctrl+pgup"),
			key.WithHelp("^pgup", "Prev Card"),
		),
		fetchKey: key.NewBinding(
			key.WithKeys("f", "F"),
			key.WithHelp("f", "Fetch"),
		),
		mergeKey: key.NewBinding(
			key.WithKeys("m", "M"),
			key.WithHelp("m", "Merge"),
		),
		buildKey: key.NewBinding(
			key.WithKeys("b", "B"),
			key.WithHelp("b", "Build"),
		),
		confirmKey: key.NewBinding(
			key.WithKeys("c", "C"),
			key.WithHelp("c", "Confirm"),
		),
		publishKey: key.NewBinding(
			key.WithKeys("p", "P"),
			key.WithHelp("p", "Publish"),
		),
		refreshKey: key.NewBinding(
			key.WithKeys("r", "R"),
			key.WithHelp("r", "Refresh"),
		),
		sortKey: key.NewBinding(
			key.WithKeys("ctrl+o"),
			key.WithHelp("^O", "Sort"),
		),
		helpKey: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "Help"),
		),
	}
}

// NewDashboardModel constructs a new DashboardModel.
func NewDashboardModel(d deps.Dependencies) (m DashboardModel) {
	m = DashboardModel{
		deps:        d,
		loading:     true,
		cardSel:     0,
		cardID:      CardPackages,
		keys:        newDashboardKeys(),
		gate:        NewBuildGate(d),
		confirmGate: NewConfirmGate(d),
		snaps:       make(map[domain.PackageName]pkgstate.Snapshot),
		// The predicates see only their cardRow. They used to close over
		// the constructor's model, so the AUR card read a map that
		// AURUpdateMsg had since replaced on a copy, and always counted 0
		// (found in #404).
		cardFilterMap: map[CardID]CardFilter{
			CardPackages:  func(cardRow) bool { return true },
			CardAUR:       func(r cardRow) bool { return r.AURStale },
			CardFetched:   func(r cardRow) bool { return r.CommitsBehind > 0 },
			CardToReview:  func(r cardRow) bool { return r.State == lifecycle.ReviewPending },
			CardApproved:  func(r cardRow) bool { return r.State == lifecycle.Approved },
			CardMerged:    func(r cardRow) bool { return r.State == lifecycle.Merged },
			CardBuilt:     func(r cardRow) bool { return r.State == lifecycle.Built },
			CardConfirmed: func(r cardRow) bool { return r.State == lifecycle.Confirmed },
			CardFailed: func(r cardRow) bool {
				return inBuildFlow(r.State) && r.Latest != nil && r.Latest.Status == domain.BuildFailed
			},
		},
		aurStaleByPkg: make(map[domain.PackageName]bool),
	}
	m.toolbar = widgets.NewDashboardToolbar()
	m.cardFilter = m.cardFilterMap[CardPackages]
	m.toolbar.SetFilter(cardFilterText(CardPackages))
	m.toolbar.SetSortEnabled(true)
	return
}

// isApprovedOrMerged reports whether the lifecycle state is one that
// actively participates in the build flow (Approved, Merged, Built, or Confirmed).
func isApprovedOrMerged(lc lifecycle.State) bool {
	return lc == lifecycle.Approved || lc == lifecycle.Merged || lc == lifecycle.Built || lc == lifecycle.Confirmed
}

// inBuildFlow reports whether a package has an approved review and may
// therefore have build attempts worth reporting: the isApprovedOrMerged
// states plus Published, which a failed rebuild no longer leaves (#309).
func inBuildFlow(lc lifecycle.State) bool {
	return isApprovedOrMerged(lc) || lc == lifecycle.Published
}

// cardFilterText returns the descriptive text shown in the toolbar's
// Filter: line for a card, or "" for an unknown ID.
func cardFilterText(id CardID) string {
	for _, def := range dashboardCards {
		if def.ID == id {
			return def.Filter
		}
	}
	return ""
}

// cardIDs returns the card IDs in dashboard rendering order.
func cardIDs() []CardID {
	ids := make([]CardID, len(dashboardCards))
	for i, def := range dashboardCards {
		ids[i] = def.ID
	}
	return ids
}

// cardIDFromIndex returns the CardID for a given 0-based card index.
func cardIDFromIndex(i int) CardID {
	ids := cardIDs()
	if i < 0 || i >= len(ids) {
		return ""
	}
	return ids[i]
}

// Init kicks off the initial package-list load.
func (m DashboardModel) Init() tea.Cmd {
	ctx := trace.Start(context.Background(), "startup")
	return m.loadPackagesCmd(ctx)
}

func (m DashboardModel) loadPackagesCmd(ctx context.Context) tea.Cmd {
	catalog := m.deps.Catalog
	return func() tea.Msg {
		trace.Log(ctx, "loadPackagesCmd", "state", "entered")
		failed := func(err error) tea.Msg {
			trace.Log(ctx, "loadPackagesCmd", "state", "failed", "error", err.Error())
			errorlog.Error(ctx, "catalog", "package list not loaded", err)
			return PackagesLoadedMsg{Err: err, TraceCtx: ctx}
		}
		pkgs, rejected, err := catalog.Packages(ctx)
		if err != nil {
			return failed(err)
		}
		var skipped []domain.PackageName
		var valid []domain.PackageName
		// A directory whose name is not a package name is left out like a
		// package with bad remotes, and named the same way (#504, #513).
		for _, r := range rejected {
			ctx := trace.WithPackage(ctx, domain.PackageName(r.Name)) // #605
			skipped = append(skipped, domain.PackageName(r.Name))
			trace.Log(ctx, "loadPackagesCmd", "validated", "no", "reason", "invalid-name")
			errorlog.Warn(ctx, "catalog", "package skipped", r.Err) // degraded: the rest load (#607)
		}
		for _, pkg := range pkgs {
			ctx := trace.WithPackage(ctx, pkg) // #605
			meta, metaErr := m.deps.Git.Metadata(ctx, pkg)
			// Git not starting, or the load's context ending, would fail
			// every package the same way: end the load with that one
			// cause instead of skipping each package (#513).
			if metaErr != nil && (git.CannotStart(metaErr) || ctx.Err() != nil) {
				return failed(metaErr)
			}
			if metaErr != nil && !git.NoSuchRemote(metaErr) {
				// The clone could not be read, so whether its remotes are
				// right is unknown, and a failed read is never a fact: the
				// package is listed, and its own snapshot shows its failed
				// reads (#404, Decision 15).
				trace.Log(ctx, "loadPackagesCmd", "validated", "unknown", "error", metaErr.Error())
				errorlog.Error(ctx, "catalog", "remotes not checked", metaErr)
				valid = append(valid, pkg)
				continue
			}
			if metaErr != nil || meta == nil || !git.HasExpectedRemotes(*meta) {
				// A remote is missing: the clone is not a curated one.
				skipped = append(skipped, pkg)
				trace.Log(ctx, "loadPackagesCmd", "validated", "no")
				reason := "no origin/upstream remotes found"
				if metaErr != nil {
					reason = metaErr.Error()
				}
				errorlog.Warn(ctx, "catalog", "package skipped", nil, "reason", reason) // #607
				continue
			}
			// Loading only reads: a missing review is created at
			// startup, before the program starts, or by Fetch (#547).
			trace.Log(ctx, "loadPackagesCmd", "validated", "yes")
			valid = append(valid, pkg)
		}
		return PackagesLoadedMsg{Packages: valid, Skipped: skipped, TraceCtx: ctx}
	}
}

// AbandonGates ends a Build or Confirm flow in progress: the screen is
// being left (#658).
func (m DashboardModel) AbandonGates() DashboardModel {
	m.gate, m.confirmGate = m.gate.Reset(), m.confirmGate.Reset()
	return m
}

// Update processes messages for the dashboard screen.
func (m DashboardModel) Update(msg tea.Msg) (DashboardModel, tea.Cmd) {
	gate, gateCmd, handled := m.gate.Update(msg)
	m.gate = gate
	if handled {
		return m, gateCmd
	}
	cgate, cgateCmd, chandled := m.confirmGate.Update(msg)
	m.confirmGate = cgate
	if pkg, wanted := m.confirmGate.ArtifactsWanted(); wanted {
		// `a` in the Confirm modal: Package Details on the Artifacts tab
		// (#525).
		m.confirmGate = m.confirmGate.Reset()
		return m, tea.Batch(cgateCmd, func() tea.Msg {
			return msgs.NavigateMsg{To: msgs.ScreenPackageDetail, Package: pkg, ShowArtifacts: true}
		})
	}
	if chandled {
		return m, cgateCmd
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.toolbar.SetWidth(msg.Width)
		m.width = msg.Width
		m.gate.SetWidth(msg.Width)
		m.confirmGate.SetWidth(msg.Width)
		m.lastHeight = msg.Height
		m.pkgList.SetWidth(m.tableWidth())
		if m.allData {
			m.pkgList.SetPageSize(m.listPageSize(msg.Height))
		}
		return m, nil

	case PackagesLoadedMsg:
		m.loading = false
		oldPackages := m.packages
		m.packages = msg.Packages
		m.skipped = msg.Skipped
		m.loadErr = msg.Err
		if err := msg.Err; err != nil {
			return m, nil
		}
		m.lastRefresh = time.Now()

		// Forget packages no longer on disk.
		pkgSet := make(map[domain.PackageName]struct{}, len(msg.Packages))
		for _, pkg := range msg.Packages {
			pkgSet[pkg] = struct{}{}
		}
		for _, oldPkg := range oldPackages {
			if _, found := pkgSet[oldPkg]; !found {
				delete(m.snaps, oldPkg)
			}
		}
		m.allData = m.hasAllSnapshots()

		// Ask the App for every package's snapshot (#404).
		traceCtx := msg.TraceCtx
		cmds := make([]tea.Cmd, 0, len(msg.Packages)+1)
		for _, pkg := range msg.Packages {
			cmds = append(cmds, wantSnapshotCmd(traceCtx, pkg))
		}
		cmds = append(cmds, m.loadAURUpdatesCmd(traceCtx, msg.Packages))
		m.aurInFlight++ // #580: every check answers with one AURUpdateMsg
		return m, tea.Batch(cmds...)

	case msgs.SnapshotLoadedMsg:
		// Only accepted snapshots reach a screen (#404).
		if !m.hasPackage(msg.Pkg) {
			return m, nil
		}
		if m.snaps == nil {
			m.snaps = make(map[domain.PackageName]pkgstate.Snapshot)
		}
		m.snaps[msg.Pkg] = msg.Snapshot
		m.followReview(msg.Snapshot)
		m.allData = m.allData || m.hasAllSnapshots()
		m.rebuild(context.Background(), "SnapshotLoadedMsg")
		return m, nil

	case msgs.AURUpdateMsg:
		trace.Log(msg.TraceCtx, "msg", "type", "AURUpdateMsg", "pairCount", len(msg.Pairs))
		if m.aurInFlight > 0 {
			m.aurInFlight--
		}
		m.aurChecked = true
		m.aurCheckErr = msg.Err
		m.aurUpdates = msg.Pairs
		// Rebuild, never merge: a failed check (no pairs) must not keep
		// the previous check's staleness in the card count (#331).
		m.aurStaleByPkg = make(map[domain.PackageName]bool)
		for _, pair := range msg.Pairs {
			m.aurStaleByPkg[pair.Pkg] = pair.AURStale
		}
		m.rebuild(msg.TraceCtx, "AURUpdateMsg")
		return m, nil

	// Any result for a package, and a decision on it, reloads its
	// snapshot (#404).
	case msgs.OperationCompletedMsg:
		return m, m.reloadForOp(msg.TraceCtx, msg.OpID)
	case msgs.OperationFailedMsg:
		return m, m.reloadForOp(msg.TraceCtx, msg.OpID)
	case msgs.OperationCancelledMsg:
		return m, m.reloadForOp(msg.TraceCtx, msg.OpID)
	case msgs.DecisionSavedMsg:
		return m, m.WantSnapshotCmd(msg.Pkg)
	}
	if keyMsg, ok := msg.(tea.KeyMsg); ok {
		if key.Matches(keyMsg, m.keys.helpKey) || (m.helpOpen && keyMsg.String() == "esc") {
			m.helpOpen = !m.helpOpen
			m.pkgList.SetPageSize(m.listPageSize(m.lastHeight))
			return m, nil
		}
		if key.Matches(keyMsg, m.keys.nextCardKey) {
			// Every card has a predicate (cardFilterMap), so the next
			// card is always the next one, wrapping to the first.
			m.cardSel = (m.cardSel + 1) % len(cardIDs())
			ctx := trace.Start(context.Background(), "next_card")
			m.applyCardFilter()
			m.buildEntries(ctx, "next_card")
			m.pkgList.SetCursor(0)
			return m, nil
		}
		if key.Matches(keyMsg, m.keys.prevCardKey) {
			m.cardSel = (m.cardSel - 1 + len(cardIDs())) % len(cardIDs())
			ctx := trace.Start(context.Background(), "prev_card")
			m.applyCardFilter()
			m.buildEntries(ctx, "prev_card")
			m.pkgList.SetCursor(0)
			return m, nil
		}
		if key.Matches(keyMsg, m.keys.fetchKey) {
			entries := m.pkgList.VisibleEntries()
			if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
				pkg := entries[m.pkgList.Cursor()].Name
				ctx := trace.WithPackage(trace.Start(context.Background(), "fetch"), pkg) // #605
				trace.Log(ctx, "key", "action", "fired")
				return m, func() tea.Msg {
					return msgs.FetchRequestedMsg{Pkg: pkg, TraceCtx: ctx}
				}
			}
		}
		if key.Matches(keyMsg, m.keys.buildKey) {
			entries := m.pkgList.VisibleEntries()
			if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
				entry := entries[m.pkgList.Cursor()]
				if m.rowAvailability(entry.Name).Build.Enabled {
					var cmd tea.Cmd
					m.gate, cmd = m.gate.Start(entry.Name)
					return m, cmd
				}
			}
		}
		if key.Matches(keyMsg, m.keys.confirmKey) {
			entries := m.pkgList.VisibleEntries()
			if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
				pkg := entries[m.pkgList.Cursor()].Name
				if m.rowAvailability(pkg).Confirm.Enabled {
					var cmd tea.Cmd
					m.confirmGate, cmd = m.confirmGate.Start(pkg, false)
					return m, cmd
				}
			}
		}
		if key.Matches(keyMsg, m.keys.publishKey) {
			entries := m.pkgList.VisibleEntries()
			if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
				pkg := entries[m.pkgList.Cursor()].Name
				if m.rowAvailability(pkg).Publish.Enabled {
					ctx := trace.WithPackage(trace.Start(context.Background(), "publish"), pkg) // #605
					trace.Log(ctx, "key", "action", "fired")
					return m, func() tea.Msg {
						return msgs.PublishRequestedMsg{Pkg: pkg, TraceCtx: ctx}
					}
				}
			}
		}
		if key.Matches(keyMsg, m.keys.mergeKey) {
			entries := m.pkgList.VisibleEntries()
			if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
				pkg := entries[m.pkgList.Cursor()].Name
				if m.rowAvailability(pkg).Merge.Enabled {
					ctx := trace.WithPackage(trace.Start(context.Background(), "merge"), pkg) // #605
					trace.Log(ctx, "key", "action", "fired")
					return m, func() tea.Msg {
						return msgs.MergeRequestedMsg{Pkg: pkg, TraceCtx: ctx}
					}
				}
			}
		}
		if key.Matches(keyMsg, m.keys.refreshKey) {
			// Always re-fire the catalog load, even when the package list is
			// currently empty — an empty list can mean a genuine startup
			// failure (#287), and this is the only in-app way to retry it.
			// Show the loading state only in that case: a normal refresh of
			// an already-populated dashboard keeps today's no-flicker,
			// update-in-place behavior.
			if len(m.packages) == 0 {
				m.loading = true
			}
			tracedCtx := trace.Start(context.Background(), "refresh")
			trace.Log(tracedCtx, "key", "action", "refresh")
			ctx, _ := git.GitTimeoutCtx(tracedCtx) // cancel discarded — this ctx escapes into PackagesLoadedMsg.TraceCtx for later async reuse
			return m, m.loadPackagesCmd(ctx)
		}
		if key.Matches(keyMsg, m.keys.sortKey) && m.cardID == CardPackages {
			m.toolbar.ToggleSort()
			if m.allData {
				ctx := trace.Start(context.Background(), "toggle_sort")
				m.buildEntries(ctx, "toggle_sort")
			}
			return m, nil
		}
		switch keyMsg.String() {
		case "1":
			return m, nil
		case "2":
			return m, func() tea.Msg { return msgs.NavigateMsg{To: msgs.ScreenRepositoryStatus, FromMenu: true} }
		case "3":
			return m, nil
		case "4":
			return m, func() tea.Msg { return msgs.OpenGuideMsg{} }
		case "5":
			return m, func() tea.Msg { return msgs.OpenErrorLogMsg{} }
		case "6":
			return m, func() tea.Msg { return msgs.OpenActivityLogMsg{} }
		case "q", "Q":
			ctx := trace.Start(context.Background(), "nav_quit")
			trace.Log(ctx, "key", "action", "nav", "target", "quit")
			return m, func() tea.Msg { return msgs.QuitRequestedMsg{} }
		}
	}

	// Forward to toolbar
	cmd := m.toolbar.Update(msg)

	// Forward to package list (only when not searching)
	if m.toolbar.Value() == "" && m.allData {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "up", "k":
				m.pkgList.CursorUp()
			case "down", "j":
				m.pkgList.CursorDown()
			case "enter":
				entries := m.pkgList.VisibleEntries()
				if len(entries) > 0 && m.pkgList.Cursor() < len(entries) {
					pkg := entries[m.pkgList.Cursor()].Name
					return m, func() tea.Msg {
						return msgs.NavigateMsg{
							To:      msgs.ScreenPackageDetail,
							Package: pkg,
						}
					}
				}
			}
		}
		// pkgList is read-only; no Update method needed
	}

	return m, cmd
}

// fixedPartsAboveList returns the parts rendered above the package list,
// in render order: nav menu, summary cards, toolbar, and the table's
// header row (#448).
func (m DashboardModel) fixedPartsAboveList() []string {
	return []string{m.renderNavMenu(), m.renderSummaryCards(), m.toolbar.View(), m.pkgList.HeaderRow()}
}

// listRowsLeft returns the rows left for the package list after the
// screen's own chrome — the nav menu, summary cards, toolbar, header row
// and action bar, plus the section-box frame the App wraps around this
// screen — with no floor (widgets.FlexRows). The App has already
// subtracted its own chrome from height before it reaches here.
func (m DashboardModel) listRowsLeft(height int) int {
	parts := append(m.fixedPartsAboveList(), m.renderActionBar())
	return widgets.FlexRows(height, parts...)
}

// listPageSize returns the page size for height: every row left, down to
// one, so the page always fits and the selected row is never cut off
// (tui-dashboard-wireframe.md § Page Size, #450). Other screens keep
// FlexHeight's floor. Before the first window size arrives (height 0) the
// height is unknown, not small, so the page gets FlexHeight's floor until
// it does.
func (m DashboardModel) listPageSize(height int) int {
	if height <= 0 {
		return widgets.MinFlexHeight
	}
	return max(m.listRowsLeft(height), 1)
}

// Skipped returns the packages the last load left out because their
// remotes could not be read; each reason is in the error log
// (tui-dashboard-wireframe.md § 4, #513).
func (m DashboardModel) Skipped() []domain.PackageName {
	return m.skipped
}

// TooSmall reports whether not even one package row fits, so the App
// shows the "terminal too small" line instead of the Dashboard
// (tui-dashboard-wireframe.md § 6, #450). It is false until the package
// table is shown and the height is known.
func (m DashboardModel) TooSmall() bool {
	return m.allData && m.lastHeight > 0 && m.listRowsLeft(m.lastHeight) < 1
}

// RecommendedSize returns the terminal size the "terminal too small" line
// recommends, given the terminal's height: lines at which a page holds
// widgets.MinFlexHeight rows, and columns at which the Dashboard's widest
// line is not cut (App.renderDashboardBox, widgets.WrapScreenBody).
func (m DashboardModel) RecommendedSize(terminalHeight int) (lines, cols int) {
	lines = terminalHeight + max(widgets.MinFlexHeight-m.listRowsLeft(m.lastHeight), 0)
	cols = max(lipgloss.Width(m.View()), theme.MinScreenWidth) + widgets.ScreenBodyMargin
	return lines, cols
}

// AURChecking reports whether an AUR check is running: started after a
// package-list load (at start and on r) and not yet answered. The status
// bar shows "Checking the AUR…" while it is true (#580).
func (m DashboardModel) AURChecking() bool {
	return m.aurInFlight > 0
}

// LastRefresh is when the package list last loaded successfully, at start
// or on R; zero before the first load (#532).
func (m DashboardModel) LastRefresh() time.Time {
	return m.lastRefresh
}

// View renders the dashboard screen.
func (m DashboardModel) View() string {
	if m.loading {
		return "Loading packages...\n"
	}
	if m.loadErr != nil {
		return fmt.Sprintf("Error loading packages: %v\n", m.loadErr)
	}
	if len(m.packages) == 0 {
		if n := len(m.skipped); n > 0 {
			return fmt.Sprintf("No packages loaded: %d left out (see the error log, menu 5).\n", n)
		}
		return "No curated packages found.\n"
	}

	var b strings.Builder

	// Nav menu, summary cards, and toolbar rows
	if m.allData {
		for _, part := range m.fixedPartsAboveList() {
			b.WriteString(part)
			b.WriteString("\n")
		}
	}

	// Package list
	if m.allData {
		b.WriteString(m.pkgList.Render())
	} else {
		// Show basic list while loading review data
		for i, pkg := range m.packages {
			if i == 0 {
				b.WriteString("> ")
			} else {
				b.WriteString("  ")
			}
			b.WriteString(string(pkg))
			if snap, ok := m.snaps[pkg]; ok {
				b.WriteString("  (" + stateText(pkgstate.Actions(snap)) + ")")
			} else {
				b.WriteString("  (loading...)")
			}
			b.WriteString("\n")
		}
	}

	b.WriteString(m.renderActionBar())
	body := b.String()
	// Centred in the box the App draws, not in body: a line of body can be
	// wider than the box, which cuts it (#658).
	boxWidth := widgets.ScreenContentWidth(m.width)
	if m.gate.ModalOpen() {
		return overlay.Render(body, m.gate.View(), boxWidth, lipgloss.Height(body))
	}
	if m.confirmGate.ModalOpen() {
		return overlay.Render(body, m.confirmGate.View(), boxWidth, lipgloss.Height(body))
	}
	return body
}

func (m *DashboardModel) renderSummaryCards() string {
	cards := make([]widgets.SummaryCard, len(m.cards))
	copy(cards, m.cards)
	for i := range cards {
		cards[i].SetSelected(i == m.cardSel)
	}
	return widgets.RenderCards(cards)
}

func (m *DashboardModel) buildSummary() map[CardID]widgets.Card {
	// Count each card by applying its predicate over all packages. A
	// package with no snapshot yet reads as Not Reviewed, which counts in
	// no card but Packages.
	countCards := func(id CardID) int {
		count := 0
		for _, pkg := range m.packages {
			if m.cardFilterMap[id](m.cardRow(pkg)) {
				count++
			}
		}
		return count
	}

	s := make(map[CardID]widgets.Card, len(dashboardCards))
	for _, def := range dashboardCards {
		card := widgets.Card{Label: def.Label, Count: countCards(def.ID)}
		if def.ID == CardAUR {
			card.Unknown = !m.aurChecked || m.aurCheckErr != nil
		}
		s[def.ID] = card
	}
	return s
}

// cardRow is what the card predicates see of pkg.
func (m *DashboardModel) cardRow(pkg domain.PackageName) cardRow {
	snap := m.snaps[pkg]
	r := cardRow{Pkg: pkg, State: pkgstate.Actions(snap).State, AURStale: m.aurStaleByPkg[pkg]}
	if snap.LatestErr == nil {
		r.Latest = snap.Latest
	}
	if snap.CommitsBehindErr == nil {
		r.CommitsBehind = snap.CommitsBehind
	}
	return r
}

func (m *DashboardModel) buildCards() {
	var cards []widgets.SummaryCard
	for _, id := range cardIDs() {
		cards = append(cards, widgets.NewSummaryCard(m.summary[id]))
	}
	m.cards = cards
}

func (m *DashboardModel) buildEntries(ctx context.Context, caller string) {
	trace.Log(ctx, "buildEntries", "from", caller)
	entries := make([]widgets.LifecycleEntry, len(m.packages))
	for i, pkg := range m.packages {
		entries[i] = m.entry(pkg)
	}
	// Filter by the active card predicate: every package, not the first
	// page of a list (#617). The list sorts them.
	if m.cardFilter != nil {
		filtered := make([]widgets.LifecycleEntry, 0, len(entries))
		for _, e := range entries {
			if m.cardFilter(m.cardRow(e.Name)) {
				filtered = append(filtered, e)
			}
		}
		debug.Logf("dashboard", "buildEntries: cardFilter=%q → %d/%d entries filtered", m.cardID, len(filtered), len(entries))
		entries = filtered
	}
	m.pkgList = widgets.NewLifecycleList(entries)
	m.pkgList.SetSort(m.toolbar.Sort())

	// NewLifecycleList reset pageSize to its constructor default; restore the
	// height-derived value. Before the first WindowSizeMsg lastHeight is 0 and
	// listPageSize floors at 6.
	m.pkgList.SetPageSize(m.listPageSize(m.lastHeight))
	// Likewise the width the columns adapt to (#457).
	m.pkgList.SetWidth(m.tableWidth())
}

// tableWidth is the width the package table may take: the screen box's
// content width (widgets.ScreenContentWidth), so no row is cut (#457). 0,
// no limit, before the first WindowSizeMsg.
func (m DashboardModel) tableWidth() int {
	if m.width == 0 {
		return 0
	}
	return widgets.ScreenContentWidth(m.width)
}

// entry is pkg's row, from its snapshot alone (#404). A failed read is
// never shown as a value: the row is marked (Warning), and a count that
// could not be read shows as unknown or not at all.
func (m *DashboardModel) entry(pkg domain.PackageName) widgets.LifecycleEntry {
	snap := m.snaps[pkg]
	av := pkgstate.Actions(snap)
	e := widgets.LifecycleEntry{
		Name:                pkg,
		Lifecycle:           av.State,
		Unknown:             av.Unknown.IsUnknown(),
		Warning:             len(snap.Failures()) > 0,
		NextAction:          nextText(av.Next),
		Available:           m.availableFor(pkg),
		ConfirmedPublished:  m.formatConfirmedPublished(snap.LastSuccess, snap.Head),
		Risk:                m.riskFor(snap.Review, av.State),
		LocalCommits:        snap.LocalCommits,
		LocalCommitsUnknown: snap.LocalCommitsErr != nil,
		Versions: widgets.StateVersions{
			Base:        snap.Versions.Base,
			Reviewed:    snap.Versions.Reviewed,
			Head:        snap.Versions.Head,
			FirstReview: snap.Versions.FirstReview,
		},
	}
	if snap.CommitsBehindErr == nil {
		e.Updates = snap.CommitsBehind
	}
	if snap.ReviewErr != nil {
		e.Risk = unknownCell
	}
	// Published compares the last success with HEAD: either read failing
	// leaves it unknown, never "No" or "Older".
	if snap.LastSuccessErr != nil || (snap.HeadErr != nil && snap.LastSuccess != nil && snap.LastSuccess.Published) {
		e.ConfirmedPublished = unknownCell
	}
	return e
}

// unknownCell is a cell whose read failed (#404).
const unknownCell = "?"

// lookupAUR returns the VersionPair for a package from the dashboard's
// cached AUR update results, or an empty pair if not found.
func (m *DashboardModel) lookupAUR(pkg domain.PackageName) (aurinfo.VersionPair, bool) {
	if m.aurUpdates == nil {
		return aurinfo.VersionPair{}, false
	}
	for _, p := range m.aurUpdates {
		if p.Pkg == pkg {
			return p, true
		}
	}
	return aurinfo.VersionPair{}, false
}

// followReview brings the last AUR check's result for snap's package up
// to date with its review (#615): a Fetch replaces the review, so the
// AUR's commit is no longer new, and Available and the AUR card must say
// so without a new check. No review (none, or it was not read: Review is
// then nil), or one naming no commit, tells nothing new: the check's
// result stays.
func (m *DashboardModel) followReview(snap pkgstate.Snapshot) {
	r := snap.Review
	if r == nil || r.UpstreamCommit == "" {
		return
	}
	for i, p := range m.aurUpdates {
		if p.Pkg != snap.Pkg {
			continue
		}
		var versionErr error
		version := snap.Versions.Reviewed
		if version == "" {
			versionErr = snap.VersionsErr
		}
		// A new slice: the old one is the AURUpdateMsg's (#615).
		m.aurUpdates = slices.Clone(m.aurUpdates)
		m.aurUpdates[i] = p.WithReviewed(r.UpstreamCommit, version, versionErr)
		m.aurStaleByPkg[snap.Pkg] = m.aurUpdates[i].AURStale
		return
	}
}

// availableFor returns the Available column value for pkg (#331).
func (m *DashboardModel) availableFor(pkg domain.PackageName) string {
	pair, found := m.lookupAUR(pkg)
	return formatAvailable(m.aurChecked, m.aurCheckErr, pair, found)
}

// formatAvailable returns the Available column value. Only a completed,
// successful comparison may read as "—" (nothing newer): a check that has
// not finished shows "…", one that failed or could not compare shows "?",
// and a package absent from the AUR response shows "not on AUR" (#331).
// A stale package shows the AUR's version, or "new commit" when the AUR's
// new commit left the version alone (#442).
func formatAvailable(checked bool, checkErr error, pair aurinfo.VersionPair, found bool) string {
	switch {
	case !checked:
		return "…"
	case checkErr != nil, !found:
		return "?"
	case pair.AURUnknown:
		return "not on AUR"
	case pair.ReviewErr != nil, pair.AURCommitErr != nil:
		return "?"
	case pair.AURStale && pair.SameVersion():
		return "new commit"
	case pair.AURStale:
		// Only the AUR's version: State shows the reviewed one (#428).
		// One too long for the column is cut with "…" when drawn.
		return pair.AURVersion
	default:
		return "—"
	}
}

// formatConfirmedPublished returns the Published column value, from the
// last success (workflow.md § State Transitions, decision R7):
// "Yes" when published and its ReviewedCommit is the current HEAD,
// "Older" when published but for an older commit (a previous version is
// in the package repository; the merged one is not built yet),
// "No" otherwise. Uses the cached HEAD commit — no git calls.
func (m *DashboardModel) formatConfirmedPublished(lastSuccess *domain.Build, cachedHeadCommit string) string {
	if lastSuccess == nil || lastSuccess.Status != domain.BuildSuccess {
		return "No"
	}
	if lastSuccess.Published && lastSuccess.ReviewedCommit == cachedHeadCommit {
		return "Yes"
	}
	if lastSuccess.Published {
		return "Older"
	}
	return "No"
}

// riskFor returns the Risk column value for a package. It evaluates cases
// in order: nil review → "No review"; not run → "Not Run"; ran with zero
// findings → "NONE"; decided (approved/rejected) with RiskAssessment → its
// HighestSeverity; otherwise (findings present) → highest severity from
// live findings.
func (m *DashboardModel) riskFor(review *domain.Review, lc lifecycle.State) string {
	if review == nil {
		return "No review"
	}
	if review.FindingsStatus == domain.FindingsNotRun {
		return "Not Run"
	}
	if review.FindingsStatus == domain.FindingsRun && len(review.Findings) == 0 {
		return "NONE"
	}
	if review.Status == domain.ReviewApproved || review.Status == domain.ReviewRejected {
		if review.RiskAssessment != nil {
			return strings.ToUpper(string(review.RiskAssessment.HighestSeverity))
		}
	}
	return m.highestSeverityForFindings(review.Findings)
}

// highestSeverityForFindings returns the highest severity found in the
// findings slice using the policy engine's category-to-severity mapping.
// Returns "HIGH" > "MEDIUM" > "LOW". Callers must pass at least one
// finding; callers with zero findings should return "NONE" instead.
func (m *DashboardModel) highestSeverityForFindings(findings []domain.Finding) string {
	var highest = domain.SeverityLow
	for _, f := range findings {
		s := m.deps.Policy.Severity(f.Category)
		if s == domain.SeverityHigh {
			return "HIGH"
		}
		if s == domain.SeverityMedium && highest != domain.SeverityHigh {
			highest = domain.SeverityMedium
		}
	}
	if highest == domain.SeverityMedium {
		return "MEDIUM"
	}
	return "LOW"
}

func (m *DashboardModel) applyCardFilter() {
	m.cardID = cardIDFromIndex(m.cardSel)
	m.cardFilter = m.cardFilterMap[m.cardID]
	m.toolbar.SetFilter(cardFilterText(m.cardID))
	m.toolbar.SetSortEnabled(m.cardID == CardPackages)
	m.pkgList.SetFilter("")
	debug.Logf("dashboard", "applyCardFilter: cardSel=%d cardID=%q cardFilter=%v toolbarFilter=%q",
		m.cardSel, m.cardID, m.cardFilter != nil, m.toolbar.Filter())
}

func (m *DashboardModel) findPkgByOpID(opID string) (domain.PackageName, bool) {
	pkg := domain.PackageName(opID)
	return pkg, m.hasPackage(pkg)
}

// hasPackage reports whether pkg is in the package list.
func (m *DashboardModel) hasPackage(pkg domain.PackageName) bool {
	for _, p := range m.packages {
		if p == pkg {
			return true
		}
	}
	return false
}

// hasAllSnapshots reports whether every listed package has a snapshot.
func (m *DashboardModel) hasAllSnapshots() bool {
	for _, p := range m.packages {
		if _, ok := m.snaps[p]; !ok {
			return false
		}
	}
	return len(m.packages) > 0
}

// wantSnapshotCmd asks the App for pkg's snapshot.
func wantSnapshotCmd(ctx context.Context, pkg domain.PackageName) tea.Cmd {
	return func() tea.Msg { return msgs.SnapshotWantedMsg{Pkg: pkg, TraceCtx: ctx} }
}

// WantSnapshotCmd asks the App for pkg's snapshot, if pkg is listed: after
// a result for it, a decision on it, or a change made on another screen.
func (m DashboardModel) WantSnapshotCmd(pkg domain.PackageName) tea.Cmd {
	if !m.hasPackage(pkg) {
		return nil
	}
	return wantSnapshotCmd(context.Background(), pkg)
}

// reloadForOp asks for the snapshot of the package an operation result is
// for. The reload keeps the operation's trace, not its cancel: a cancelled
// operation's context would cancel the reload's git reads too (#648).
func (m DashboardModel) reloadForOp(ctx context.Context, opID string) tea.Cmd {
	pkg, ok := m.findPkgByOpID(opID)
	if !ok {
		return nil
	}
	ctx = trace.WithPackage(ctx, pkg) // a nil ctx becomes Background; #605
	ctx = context.WithoutCancel(ctx)
	trace.Log(ctx, "dashboard", "reload", "snapshot")
	return wantSnapshotCmd(ctx, pkg)
}

// rebuild redraws the cards and, once every package has a snapshot, the
// rows, keeping the selected package selected.
func (m *DashboardModel) rebuild(ctx context.Context, caller string) {
	m.summary = m.buildSummary()
	m.buildCards()
	if !m.allData {
		return
	}
	var selectedPkg domain.PackageName
	if e, ok := m.selectedEntry(); ok {
		selectedPkg = e.Name
	}
	m.buildEntries(ctx, caller)
	if selectedPkg != "" {
		// On any page, not just the first (#616).
		m.pkgList.Select(selectedPkg)
	}
}

// FailedReads lists the packages whose last snapshot has a failed read,
// in list order, for the status bar (#404, Decision 14).
func (m DashboardModel) FailedReads() []domain.PackageName {
	var out []domain.PackageName
	for _, p := range m.packages {
		if snap, ok := m.snaps[p]; ok && len(snap.Failures()) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// AURCheckFailures reports what the last AUR check could not do, for the
// status bar (tui-dashboard-wireframe.md § 7, #582): whole, when the check
// failed as a whole, and the packages whose AUR commit could not be read.
// Both are already in the error log; on screen they were only "?".
func (m DashboardModel) AURCheckFailures() (whole bool, pkgs []domain.PackageName) {
	if m.aurCheckErr != nil {
		return true, nil
	}
	for _, p := range m.aurUpdates {
		if p.AURCommitErr != nil {
			pkgs = append(pkgs, p.Pkg)
		}
	}
	return false, pkgs
}

// rowAvailability is pkg's actions from its snapshot (#404). Before its
// first snapshot arrives, every lifecycle action is unavailable.
func (m DashboardModel) rowAvailability(pkg domain.PackageName) pkgstate.Availability {
	snap, ok := m.snaps[pkg]
	if !ok {
		u := pkgstate.Avail{Reason: pkgstate.ReasonUnknown}
		return pkgstate.Availability{Merge: u, Build: u, Confirm: u, Publish: u, OpenReview: u}
	}
	return pkgstate.Actions(snap)
}

// loadAURUpdatesCmd performs a bulk AUR update check for all currently
// loaded packages. The result is delivered as an AURUpdateMsg.
func (m DashboardModel) loadAURUpdatesCmd(ctx context.Context, packages []domain.PackageName) tea.Cmd {
	return func() tea.Msg {
		aur := m.deps.AUR
		if aur == nil || len(packages) == 0 {
			return msgs.AURUpdateMsg{Pairs: nil, TraceCtx: ctx}
		}
		trace.Log(ctx, "dashboard", "loadAURUpdatesCmd", "entered", "pkgCount", len(packages))
		// Wrap git-bound operations (resolveLocal in BulkCheck) with
		// a timeout to prevent indefinite hangs (#215).
		gitCtx, gitCancel := git.GitTimeoutCtx(ctx)
		defer gitCancel()
		result := aur.BulkCheck(gitCtx, packages)
		if result.Err != nil {
			trace.Log(ctx, "dashboard", "loadAURUpdatesCmd", "BulkCheck", "error", result.Err.Error())
		}
		if result.Err != nil {
			errorlog.Warn(ctx, "aur", "AUR update check failed", result.Err) // degraded: the Dashboard carries on (#607)
		}
		logAURCommitFailures(ctx, result.Pairs)
		return msgs.AURUpdateMsg{Pairs: result.Pairs, Err: result.Err, TraceCtx: ctx}
	}
}

// logAURCommitFailures writes each package whose AUR commit could not be
// read to the error log: the Available column shows only "?" (#442).
func logAURCommitFailures(ctx context.Context, pairs []aurinfo.VersionPair) {
	for _, p := range pairs {
		if p.AURCommitErr != nil {
			errorlog.Warn(trace.WithPackage(ctx, p.Pkg), "aur", "AUR commit not read", p.AURCommitErr) // #607
		}
	}
}

// selectedEntry returns the row under the cursor, if any.
func (m DashboardModel) selectedEntry() (widgets.LifecycleEntry, bool) {
	entries := m.pkgList.VisibleEntries()
	if len(entries) == 0 || m.pkgList.Cursor() >= len(entries) {
		return widgets.LifecycleEntry{}, false
	}
	return entries[m.pkgList.Cursor()], true
}

// actions lists the Dashboard's actions in their fixed bar order, with
// availability for the selected row (tui-package-details.md § Action Bar
// Convention).
func (m DashboardModel) actions() []widgets.Action {
	entry, ok := m.selectedEntry()
	// rowReason is the reason a row action is unavailable: no row, or
	// the action's own prerequisite.
	rowReason := func(prereq string) string {
		if !ok {
			return reasonNoPackage
		}
		return prereq
	}

	// The four lifecycle entries come from the same helper and mapping
	// as Package Details' (#404); with no row, each says so.
	lc := newLifecycleActions(m.rowAvailability(entry.Name))
	if !ok {
		for _, a := range []*widgets.Action{&lc.Merge, &lc.Build, &lc.Confirm, &lc.Publish} {
			a.Enabled, a.Reason = false, rowReason("")
		}
	}

	return []widgets.Action{
		{Key: "^PgDn/^PgUp", Label: "Cards", Enabled: true},
		{Key: "^O", Label: "Sort", Enabled: m.cardID == CardPackages, Reason: reasonPackagesCard},
		{Key: "ENTER", Label: "Open", Enabled: ok, Reason: reasonNoPackage},
		lc.Merge,
		{Key: "f", Label: "Fetch", Enabled: ok, Reason: reasonNoPackage},
		{Key: "r", Label: "Refresh", Enabled: true},
		lc.Build,
		lc.Confirm,
		lc.Publish,
	}
}

// renderActionBar renders the compact bar, or the full help while it is
// open. listPageSize measures it, so opening the help shrinks the list.
func (m DashboardModel) renderActionBar() string {
	if m.helpOpen {
		return "\n" + widgets.RenderActionHelp(m.actions(), max(m.width-4, 40))
	}
	return "\n" + widgets.RenderActionBar(m.actions())
}

func (m DashboardModel) renderNavMenu() string {
	return widgets.RenderNavMenu(widgets.DefaultNavItems())
}

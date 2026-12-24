package screens

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/debug"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/overlay"
	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// ReviewScreen is the Bubble Tea model for the package review workflow:
// diff/commit comparison, analyzer findings, and the Approve/Reject
// decision flow (tui-review.md).
type ReviewScreen struct {
	pkgName domain.PackageName
	git     git.Provider
	store   domain.ReviewStore

	engine *review.Engine
	config domain.WorkspaceConfig
	width  int
	height int

	// loading is set while the review is being loaded (#551: not while
	// analyzers run; see analyzing).
	loading bool
	// analyzing is set from `a` until that Analyze's result (completed,
	// failed or cancelled) arrives (#551). Analyze, Approve and Reject
	// wait; moving around the screen does not.
	analyzing bool
	// deciding is set while the App saves (or holds) this screen's
	// Approve or Reject (#545); keys do nothing until DecisionSavedMsg.
	deciding  bool
	err       error
	opFailure *opFailure
	changed   bool

	diff         git.GitDiff
	review       *domain.Review
	tabs         widgets.TabBar
	diffPane     widgets.DiffPane
	findingsPane widgets.ContentPane

	modal     *widgets.ConfirmModal
	modalFlow modalFlow
	traceCtx  context.Context // correlation context for approve/reject path

	approveKey key.Binding
	rejectKey  key.Binding
	nextTabKey key.Binding
	prevTabKey key.Binding
	backKey    key.Binding
	analyzeKey key.Binding
	// difftoolKey opens the active tab's files in the user's diff tool
	// (tui-review.md § Your Own Tools, #488).
	difftoolKey key.Binding
	// viewKey opens the active tab's content in the pager (#488).
	viewKey key.Binding
	// scrollKey scrolls the active tab's content pane.
	scrollKey key.Binding
	// lineUpKey and lineDownKey scroll the active tab's pane by one line
	// (#471).
	lineUpKey   key.Binding
	lineDownKey key.Binding
	// leftKey and rightKey scroll the active tab's pane sideways (#564).
	leftKey   key.Binding
	rightKey  key.Binding
	topKey    key.Binding
	bottomKey key.Binding
	helpKey   key.Binding

	// helpOpen shows the full action help in place of the compact bar
	// (tui-package-details.md § Action Bar Convention).
	helpOpen bool

	// pendingRefusal is the kind ("approve", "reject", or an operation
	// kind) of an action the engine refused because the stored review
	// changed. The next reload shows it as the opFailure banner (#399).
	pendingRefusal string
	// showFindingsAfterLoad switches to the Findings tab on the next
	// reload, after a completed analysis (#399).
	showFindingsAfterLoad bool
	// inconsistencyShown holds the unmapped categories whose modal has
	// been shown since the screen was opened (#475). Reset by Refresh.
	inconsistencyShown map[string]bool

	// loadSeq numbers this screen's loads: each snapshot starts one, and
	// only the latest one's result is applied (#404).
	loadSeq int

	// keyring is the user's GnuPG; nil without WithKeyring (tests).
	keyring pgpkeys.Keyring
	// signing is the Findings tab's Signing Keys block (#650).
	signing signingKeys
}

// NewReviewScreen constructs the Review screen: diff rendering, the
// Findings tab (Analyzer Manager + Policy Engine), and the Approve/
// Reject decision flow.
func NewReviewScreen(pkgName domain.PackageName, gitProvider git.Provider, store domain.ReviewStore, engine *review.Engine, cfg domain.WorkspaceConfig) ReviewScreen {
	return ReviewScreen{
		pkgName: pkgName,
		git:     gitProvider,
		store:   store,
		engine:  engine,
		config:  cfg,
		loading: true,
		tabs: widgets.NewTabBar([]widgets.Tab{
			{Label: tabDiff, Enabled: true},
			{Label: tabSRCINFO, Enabled: false},
			{Label: tabInstall, Enabled: false},
			{Label: tabPatches, Enabled: false},
			{Label: "Findings", Enabled: true},
		}),
		diffPane:     widgets.NewDiffPane(),
		findingsPane: widgets.NewContentPane(),
		approveKey: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "Approve"),
		),
		rejectKey: key.NewBinding(
			key.WithKeys("ctrl+x"),
			key.WithHelp("^X", "Reject"),
		),
		nextTabKey: key.NewBinding(
			key.WithKeys("ctrl+pgdown", "ctrl+right"),
			key.WithHelp("^pgdn/^→", "Next Tab"),
		),
		prevTabKey: key.NewBinding(
			key.WithKeys("ctrl+pgup", "ctrl+left"),
			key.WithHelp("^pgup/^←", "Prev Tab"),
		),
		backKey: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "Back"),
		),
		analyzeKey: key.NewBinding(
			key.WithKeys("a", "A"),
			key.WithHelp("a", "Run Analyzers"),
		),
		difftoolKey: key.NewBinding(
			key.WithKeys("d", "D"),
			key.WithHelp("d", "Diff tool"),
		),
		viewKey: key.NewBinding(
			key.WithKeys("v", "V"),
			key.WithHelp("v", "View"),
		),
		scrollKey: key.NewBinding(
			key.WithKeys("pgup", "pgdown"),
			key.WithHelp("pgup/pgdown", "Scroll diff"),
		),
		lineUpKey: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "Scroll up"),
		),
		lineDownKey: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "Scroll down"),
		),
		leftKey: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("←/h", "Scroll left"),
		),
		rightKey: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("→/l", "Scroll right"),
		),
		topKey: key.NewBinding(
			key.WithKeys("home"),
			key.WithHelp("home", "Top"),
		),
		bottomKey: key.NewBinding(
			key.WithKeys("end"),
			key.WithHelp("end", "Bottom"),
		),
		helpKey: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "Help"),
		),
	}
}

// WithKeyring sets the keyring the Signing Keys block asks about (#650).
func (m ReviewScreen) WithKeyring(k pgpkeys.Keyring) ReviewScreen {
	m.keyring = k
	return m
}

// Init asks the App for the package's snapshot, which brings the stored
// review (#404); the screen then loads that review's diff. Every reload
// goes through here.
func (m ReviewScreen) Init() tea.Cmd {
	pkg := m.pkgName
	return func() tea.Msg { return msgs.SnapshotWantedMsg{Pkg: pkg} }
}

// Update processes Bubble Tea messages for the review screen.
func (m ReviewScreen) Update(msg tea.Msg) (ReviewScreen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		debug.Logf("review", "WindowSizeMsg W=%d H=%d", msg.Width, msg.Height)
		ph := m.syncLayout()
		debug.Logf("review", "  after syncLayout: paneH=%d", ph)
		if m.modal != nil {
			m.modal.SetWidth(max(m.width-8, 48))
		}
		return m, nil
	case msgs.SnapshotLoadedMsg:
		// Only accepted snapshots reach a screen (#404).
		if msg.Pkg != m.pkgName {
			return m, nil
		}
		m.loadSeq++
		return m, m.loadReviewCmd(msg.Snapshot)
	case reviewLoadedMsg:
		if msg.seq != m.loadSeq {
			return m, nil // an earlier snapshot's load
		}
		prev := m.review
		wasChanged := m.changed
		var keysCmd tea.Cmd
		if msg.err == nil && msg.review != nil {
			// The reviewed commit's keys: they do not wait for the
			// analyzers (#650).
			m.signing, keysCmd = m.signing.load(m.git, m.keyring, m.pkgName, msg.review.UpstreamCommit)
		}
		m.applyLoadedReview(msg)
		if msg.err == nil {
			m.maybeOpenInconsistencyModal()
		}
		refused := m.pendingRefusal
		showFindings := m.showFindingsAfterLoad
		m.pendingRefusal = ""
		m.showFindingsAfterLoad = false
		if msg.err != nil || prev == nil {
			return m, keysCmd
		}
		// A reload after an operation or a refusal (#399): keep the
		// changed flag for Back, and say what happened.
		m.changed = wasChanged
		var cmd tea.Cmd
		switch {
		case refused != "":
			m.opFailure = &opFailure{kind: refused, err: errors.New(reviewChangedText(msg.upstreamVersion, m.review.UpstreamCommit))}
		case m.review.ID != prev.ID:
			text := replacedNoticeText(prev.UpstreamCommit, m.review.UpstreamCommit)
			cmd = func() tea.Msg { return msgs.ToastMsg{Text: text} }
		case showFindings && m.review.FindingsStatus == domain.FindingsRun && m.tabs.Active().Label != "Findings":
			m.tabs.SetActive(4)
		}
		m.syncLayout()
		return m, tea.Batch(cmd, keysCmd)
	case signingKeysMsg:
		if m.signing.apply(msg, m.pkgName) {
			m.findingsPane.SetContent(m.findingsTabContent())
		}
		return m, nil
	case msgs.DecisionRefusedMsg:
		// The App refused to start the decision (#554): handled like a
		// save that failed.
		if msg.Pkg != m.pkgName {
			return m, nil
		}
		return m.decisionFailed(msg.TraceCtx, msg.Event, msg.Err)
	case msgs.DecisionSavedMsg:
		if msg.Pkg != m.pkgName {
			return m, nil
		}
		m.deciding = false
		var rce *review.ReviewChangedError
		if msg.Err != nil && errors.As(msg.Err, &rce) {
			// Refused: nothing was recorded. Stay on this screen and show
			// the review that is stored now (#399).
			trace.Log(msg.TraceCtx, "handoff", "to", "DecisionSavedMsg", "status", "refused")
			m.closeModal()
			m.changed = true
			m.pendingRefusal = msg.Event
			return m, m.Init()
		}
		if msg.Review != nil {
			trace.Log(msg.TraceCtx, "handoff", "to", "DecisionSavedMsg", "status", msg.Review.Status)
		}
		if msg.Err != nil {
			return m.decisionFailed(msg.TraceCtx, msg.Event, msg.Err)
		}
		trace.Log(msg.TraceCtx, "handoff", "status", "persisted")
		m.review = msg.Review
		m.changed = true
		var toastText string
		switch msg.Review.Status {
		case domain.ReviewApproved:
			toastText = "Package change approved"
		case domain.ReviewRejected:
			toastText = "Package change rejected"
		}
		var cmds []tea.Cmd
		cmds = append(cmds,
			func() tea.Msg { return msgs.ToastMsg{Text: toastText} },
			func() tea.Msg {
				return msgs.ReviewDecisionBackMsg{Changed: m.changed}
			},
		)
		if msg.Review.Status == domain.ReviewApproved && m.config.AutoMerge {
			ctx := trace.WithPackage(trace.Start(context.Background(), "merge"), m.pkgName) // #605
			trace.Log(ctx, "key", "action", "auto")
			cmds = append(cmds, func() tea.Msg {
				return msgs.MergeRequestedMsg{Pkg: m.pkgName, TraceCtx: ctx}
			})
		}
		return m, tea.Sequence(cmds...)
	case msgs.OperationCompletedMsg:
		if msg.OpID != string(m.pkgName) {
			return m, nil
		}
		m.loading = false
		m.analyzing = false
		m.opFailure = nil
		m.changed = true
		// Show what is stored, not msg.Result: the operation may have
		// replaced the review this screen was showing (#399).
		_, analyzed := msg.Result.(*domain.Review)
		m.showFindingsAfterLoad = analyzed
		m.syncLayout()
		return m, m.Init()
	case msgs.OperationCancelledMsg:
		// A cancelled Analyze saves nothing (#410), but the screen must
		// stop waiting for it (#551). Any other operation for the package
		// may have changed the review: reload, as after a failure.
		if msg.OpID != string(m.pkgName) {
			return m, nil
		}
		m.analyzing = false
		m.syncLayout()
		return m, m.Init()
	case msgs.OperationFailedMsg:
		if msg.OpID != string(m.pkgName) {
			return m, nil
		}
		m.loading = false
		m.analyzing = false
		m.opFailure = &opFailure{
			kind: msg.Kind,
			err:  msg.Err,
		}
		m.changed = true
		var rce *review.ReviewChangedError
		if errors.As(msg.Err, &rce) {
			m.pendingRefusal = msg.Kind
		}
		m.syncLayout()
		// A failed operation may still have replaced the review (#399).
		return m, m.Init()
	}

	if m.modal != nil {
		result, cmd := m.modal.Update(msg)
		switch {
		case result.Confirmed:
			return m, m.handleModalConfirmed(result.Value)
		case result.Cancelled:
			m.closeModal()
			return m, cmd
		case result.Submitted:
			return m, m.handleModalSubmitted(result.Value)
		case result.Skipped:
			return m, m.handleModalSkipped()
		default:
			return m, cmd
		}
	}

	// While the App saves this screen's decision (#545), keys do nothing:
	// the screen must be here when the result arrives.
	if m.deciding {
		return m, nil
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if ok {
		if key.Matches(keyMsg, m.helpKey) || (m.helpOpen && keyMsg.String() == "esc") {
			m.helpOpen = !m.helpOpen
			m.syncLayout()
			return m, nil
		}

		// Esc always leaves, even mid-load or mid-analysis (#551).
		if key.Matches(keyMsg, m.backKey) {
			return m, func() tea.Msg { return msgs.BackMsg{Changed: m.changed} }
		}

		// With no review loaded yet there is nothing else to act on.
		if m.loading && m.review == nil {
			return m, nil
		}

		if key.Matches(keyMsg, m.nextTabKey) {
			m.tabs.Next()
			m.showActiveTabFiles()
			m.syncLayout()
			return m, nil
		}

		if key.Matches(keyMsg, m.prevTabKey) {
			m.tabs.Prev()
			m.showActiveTabFiles()
			m.syncLayout()
			return m, nil
		}

		if key.Matches(keyMsg, m.approveKey) && m.actionsReady() {
			ctx := trace.WithPackage(trace.Start(context.Background(), "approve"), m.pkgName) // #605
			trace.Log(ctx, "key", "action", "fired")
			m.traceCtx = ctx
			m.openApproveModal()
			return m, m.modal.Focus()
		}

		if key.Matches(keyMsg, m.rejectKey) && m.actionsReady() {
			ctx := trace.WithPackage(trace.Start(context.Background(), "reject"), m.pkgName) // #605
			trace.Log(ctx, "key", "action", "fired")
			m.traceCtx = ctx
			m.openRejectConfirmModal()
			return m, nil
		}

		if key.Matches(keyMsg, m.analyzeKey) && m.actionsReady() {
			m.analyzing = true
			return m, m.runAnalyzersCmd()
		}

		if key.Matches(keyMsg, m.difftoolKey) {
			if !m.difftoolEnabled() {
				return m, nil
			}
			return m, m.openDifftool()
		}

		if key.Matches(keyMsg, m.viewKey) {
			if m.viewContent() == "" {
				return m, nil
			}
			return m, m.openView()
		}
		// Only pgup/pgdown are forwarded to the viewport: its Update also
		// acts on f, b, d, u and space. The line and sideways keys call the
		// pane directly for the same reason (#471, #564).
		if key.Matches(keyMsg, m.scrollKey) {
			switch m.tabs.Active().Label {
			case "Findings":
				return m, m.findingsPane.Update(msg)
			default:
				return m, m.diffPane.Update(msg)
			}
		}
		if key.Matches(keyMsg, m.lineUpKey) || key.Matches(keyMsg, m.lineDownKey) {
			up := key.Matches(keyMsg, m.lineUpKey)
			switch {
			case m.tabs.Active().Label == "Findings" && up:
				m.findingsPane.LineUp()
			case m.tabs.Active().Label == "Findings":
				m.findingsPane.LineDown()
			case up:
				m.diffPane.LineUp()
			default:
				m.diffPane.LineDown()
			}
			return m, nil
		}
		// Left/right scroll the active tab's pane sideways (#564).
		if key.Matches(keyMsg, m.leftKey) || key.Matches(keyMsg, m.rightKey) {
			left := key.Matches(keyMsg, m.leftKey)
			switch {
			case m.tabs.Active().Label == "Findings" && left:
				m.findingsPane.ScrollLeft()
			case m.tabs.Active().Label == "Findings":
				m.findingsPane.ScrollRight()
			case left:
				m.diffPane.ScrollLeft()
			default:
				m.diffPane.ScrollRight()
			}
			return m, nil
		}
		// Home/End jump to the top/bottom of the active tab's pane (#344).
		if key.Matches(keyMsg, m.topKey) || key.Matches(keyMsg, m.bottomKey) {
			top := key.Matches(keyMsg, m.topKey)
			switch {
			case m.tabs.Active().Label == "Findings" && top:
				m.findingsPane.GotoTop()
			case m.tabs.Active().Label == "Findings":
				m.findingsPane.GotoBottom()
			case top:
				m.diffPane.GotoTop()
			default:
				m.diffPane.GotoBottom()
			}
			return m, nil
		}
	}

	return m, nil
}

// Package returns the package this screen is currently reviewing.
func (m ReviewScreen) Package() domain.PackageName {
	return m.pkgName
}

// Deciding reports whether the screen is waiting for the App to save its
// decisionFailed ends this screen's decision (event: "approve" or
// "reject") with err: a save that failed, or one the App refused to start
// (#554). The screen stays, showing err as its banner, so the decision
// can be tried again; the App has logged a failed save (#582). Before
// #582 it was a 4-second toast and Back, and the error was logged
// nowhere.
func (m ReviewScreen) decisionFailed(ctx context.Context, event string, err error) (ReviewScreen, tea.Cmd) {
	m.deciding = false
	m.opFailure = &opFailure{kind: event, err: err}
	trace.Log(ctx, "handoff", "status", "error")
	m.syncLayout()
	return m, nil
}

// Approve or Reject (#545); its keys do nothing meanwhile.
func (m ReviewScreen) Deciding() bool { return m.deciding }

// Refresh clears stale post-load failure state when the Review screen is
// re-entered for the same package (no new instance is constructed). This
// prevents the op-failure banner from persisting across a back-and-forth
// round trip between Package Details and Review for the same package.
func (m ReviewScreen) Refresh() ReviewScreen {
	m.opFailure = nil
	m.err = nil // a load error is not shown again while the reload runs (#582)
	m.inconsistencyShown = nil
	m.syncLayout()
	return m
}

// View renders the review screen.
func (m ReviewScreen) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}

	if m.err != nil {
		return theme.DocStyle().Render(theme.ErrorStyle().Render("⚠ "+m.err.Error()) + "\n\nEsc Back")
	}

	sections := append(m.fixedPartsAboveContent(), m.renderTabContent())
	sections = append(sections, m.fixedPartsBelowContent()...)

	body := widgets.WrapScreenBody(m.width, strings.Join(sections, "\n"))
	if m.modal != nil {
		modalView := m.modal.View()
		baseView := body
		return overlay.Render(baseView, modalView, m.width, m.height)
	}
	return body
}

// syncLayout sizes the tab content panes from the measured fixed parts and
// returns the pane height.
func (m *ReviewScreen) syncLayout() int {
	paneW := max(m.width-8, 0)
	paneH := widgets.FlexHeight(m.height,
		append(m.fixedPartsAboveContent(), m.fixedPartsBelowContent()...)...)
	m.tabs.SetWidth(paneW)
	m.diffPane.SetSize(paneW, paneH)
	m.findingsPane.SetSize(paneW, paneH)
	return paneH
}

// fixedPartsAboveContent returns the fixed chrome rows rendered above the
// tab content pane, in order.
func (m ReviewScreen) fixedPartsAboveContent() []string {
	status := domain.ReviewPending
	if m.review != nil {
		status = m.review.Status
	}

	// Where Esc goes is shown by the App header's breadcrumb (#533).
	header := lipgloss.JoinHorizontal(
		lipgloss.Top,
		theme.HeaderStyle().Render(fmt.Sprintf("%s - Review", m.pkgName)),
		"  ",
		theme.SubtleStyle().Render("Status: "+statusTitle(status)),
	)

	summary := fmt.Sprintf(
		"Reviewing: %s        %s, %s changed",
		reviewRangeLabel(m.diff),
		pluralize(len(m.diff.Commits), "commit"),
		pluralize(len(m.diff.Files), "file"),
	)

	tabBar := m.tabs.View("")
	if m.engine != nil {
		tabBar = m.tabs.View(findingsSummary(m.engine.Policy(), m.review))
	}

	parts := []string{}
	if m.opFailure != nil {
		parts = append(parts, m.opFailure.render(max(m.width-8, 20)))
	}
	return append(parts, header, summary, tabBar)
}

// fixedPartsBelowContent returns the fixed chrome rows rendered below the
// tab content pane, in order.
func (m ReviewScreen) fixedPartsBelowContent() []string {
	return []string{
		m.renderActionBar(),
	}
}

// reviewActions is Analyze, Approve and Reject as this screen offers them
// now: the mapping's answer for the review it shows (#404,
// pkgstate.ReviewActions), and then the screen's own conditions — no
// review loaded yet, a load, or this screen's Analyze in progress (#551).
// The three always agree, so one value stands for them.
func (m ReviewScreen) reviewActions() pkgstate.Avail {
	if m.review == nil {
		// Nothing loaded yet: the bar says what the actions need.
		return pkgstate.Avail{Reason: pkgstate.ReasonNotPending}
	}
	a := pkgstate.ReviewActions(m.review).Analyze
	if a.Enabled && (m.loading || m.analyzing) {
		a = pkgstate.Avail{Reason: pkgstate.ReasonNotPending}
	}
	return a
}

// actionsReady reports whether Analyze, Approve and Reject can act now.
func (m ReviewScreen) actionsReady() bool {
	return m.reviewActions().Enabled
}

// actions lists the Review screen's actions in their fixed bar order
// (tui-review.md § 5 Action Bar).
func (m ReviewScreen) actions() []widgets.Action {
	av := m.reviewActions()
	ready := av.Enabled
	reason := reasonText(av.Reason)
	if reason == "" {
		reason = prereqPendingReview // shown only when dimmed
	}
	if m.analyzing && m.review != nil && m.review.Status == domain.ReviewPending {
		reason = reasonAnalyzing
	}

	return []widgets.Action{
		{Key: "^PgDn/^PgUp", Label: "Tabs", Enabled: true},
		{Key: "a", Label: "Run Analyzers", Enabled: ready, Reason: reason},
		{Key: "ENTER", Label: "Approve", Enabled: ready, Reason: reason},
		{Key: "^X", Label: "Reject", Enabled: ready, Reason: reason},
		{Key: "d", Label: "Diff tool", Enabled: m.difftoolEnabled(), Reason: reasonNoDiffTab},
		{Key: "v", Label: "View", Enabled: m.viewContent() != "", Reason: reasonNothingToView},
		{Key: "Esc", Label: "Back", Enabled: true},
	}
}

// renderActionBar renders the compact bar, or the full help while it is
// open, preceded by the analyzer progress indicator while analyzers run.
// syncLayout measures it via fixedPartsBelowContent.
func (m ReviewScreen) renderActionBar() string {
	bar := widgets.RenderActionBar(m.actions())
	if m.helpOpen {
		bar = widgets.RenderActionHelp(withScrollActions(m.actions()), max(m.width-8, 40))
	}
	if m.analyzing {
		sep := "  "
		if m.helpOpen {
			sep = "\n" // keep the help's columns aligned
		}
		bar = theme.ActionBarDimmedStyle().Render("⠋ Running analyzers…") + sep + bar
	}
	return "\n" + bar
}

func (m ReviewScreen) renderTabContent() string {
	switch m.tabs.Active().Label {
	case "Findings":
		return m.findingsPane.View()
	default:
		return m.diffPane.View()
	}
}

// findingsScopeNote is the Findings tab's fixed first line once the
// analyzers have run (#474, #484): findings point into the diff, they are
// not a verdict on it. Help § Review findings says what each analyzer
// reads.
const findingsScopeNote = "Findings point at changes; they are not a verdict. The diff is the review."

// findingsLocationIndent indents a finding's Location line after the
// number column (#471).
const findingsLocationIndent = "       "

// expandTabs replaces each tab with four spaces, as lipgloss does for
// diff lines. A Shell finding's summary holds the PKGBUILD line as
// written; the width functions count a tab as one column while the
// terminal draws up to eight, so a tab would cut the line at the wrong
// place (#471).
func expandTabs(s string) string {
	return strings.ReplaceAll(s, "\t", "    ")
}

// findingsTabContent is the Findings tab: the keys the reviewed commit
// names, whether or not the analyzers have run (#650), then the findings.
func (m ReviewScreen) findingsTabContent() string {
	findings := m.renderFindingsContent()
	if m.keyring == nil {
		return findings
	}
	return theme.HeaderStyle().Render("Signing Keys") + "\n" + m.signing.render("Help") + "\n\n" + findings
}

func (m ReviewScreen) renderFindingsContent() string {
	p := m.engine.Policy()

	if m.review == nil || m.review.FindingsStatus == domain.FindingsNotRun {
		if m.review != nil && m.review.Status != domain.ReviewPending {
			return theme.SubtleStyle().Render("No findings to display.")
		}
		return theme.SubtleStyle().Render("No findings yet. Press a to run analyzers.")
	}

	note := theme.DimmedStyle().Render(findingsScopeNote)
	if cats := unmappedCategories(p, m.review.Findings); len(cats) > 0 {
		note = theme.ErrorStyle().Render(strings.Join(markedInconsistencyLines(cats), "\n")) + "\n\n" + note
	}
	if aur := renderAURLines(m.review); aur != "" {
		note += "\n\n" + aur
	}

	if len(m.review.Findings) == 0 {
		return note + "\n\n" + theme.SubtleStyle().Render("No findings.")
	}

	sorted := sortedFindings(p, m.review.Findings)
	counts := countBySeverity(p, sorted)
	var parts []string
	if counts[domain.SeverityHigh] > 0 {
		parts = append(parts, fmt.Sprintf("%d HIGH", counts[domain.SeverityHigh]))
	}
	if counts[domain.SeverityMedium] > 0 {
		parts = append(parts, fmt.Sprintf("%d MEDIUM", counts[domain.SeverityMedium]))
	}
	if counts[domain.SeverityLow] > 0 {
		parts = append(parts, fmt.Sprintf("%d LOW", counts[domain.SeverityLow]))
	}

	var b strings.Builder
	b.WriteString(note)
	b.WriteString("\n\n")
	b.WriteString(
		theme.HeaderStyle().Render(fmt.Sprintf(
			"Findings: %d (%s)\n",
			len(m.review.Findings),
			strings.Join(parts, ", "),
		)),
	)
	b.WriteString("\n")
	// Each finding is numbered i/N, the number right-aligned to the width
	// of N, so a list longer than the pane shows that more follow without
	// an extra line (#471). The Location keeps its indent after the
	// number column.
	digits := len(strconv.Itoa(len(sorted)))
	indent := strings.Repeat(" ", 2*digits+2) + findingsLocationIndent
	for i, f := range sorted {
		var severityStr string
		var severityStyle lipgloss.Style
		switch p.Severity(f.Category) {
		case domain.SeverityHigh:
			severityStr = "HIGH"
			severityStyle = theme.ErrorStyle()
		case domain.SeverityMedium:
			severityStr = "MEDIUM"
			// MEDIUM is the caution style, as on the Dashboard (#583).
			severityStyle = theme.CautionStyle()
		case domain.SeverityLow:
			severityStr = "LOW"
			severityStyle = theme.SubtleStyle().Foreground(lipgloss.Color("112"))
		}
		// Summary and Location hold the maintainer's text: escaped, never
		// raw (#491).
		fmt.Fprintf(&b, "%*d/%d [%s] %s: %s\n",
			digits, i+1, len(sorted),
			severityStyle.Render(severityStr),
			theme.SubtleStyle().Render(f.Analyzer),
			theme.RenderEscaped(expandTabs(f.Summary), lipgloss.NewStyle()),
		)
		if f.Location != "" {
			fmt.Fprintf(&b, "%s%s\n", indent, theme.RenderEscaped(f.Location, theme.DimmedStyle()))
		}
	}
	return b.String()
}

func (m ReviewScreen) runAnalyzersCmd() tea.Cmd {
	ctx := trace.WithPackage(trace.Start(context.Background(), "analyze"), m.pkgName) // #605
	trace.Log(ctx, "key", "action", "fired")
	// Analyze acts on the review this screen shows (#399).
	var reviewID domain.ReviewID
	if m.review != nil {
		reviewID = m.review.ID
	}
	return func() tea.Msg {
		return msgs.AnalyzeRequestedMsg{Pkg: m.pkgName, ReviewID: reviewID, TraceCtx: ctx}
	}
}

// loadReviewCmd loads the diff of the snapshot review's stored range
// (BaseCommit → UpstreamCommit) for display — never the live
// master...upstream/master, which is empty after Merge (#387). The review
// itself comes from the snapshot, as on every screen (#404); a failed
// review read fails this screen with the same reason as elsewhere. It
// only reads: it performs no network fetch and never creates or
// overwrites a Review. A missing review is created at startup or by Fetch
// (#547); Package Details opens this screen only for a package that has
// one. The diff is of stored commits, which no writer changes, so it needs
// no generation check; seq drops a result an earlier snapshot started.
func (m ReviewScreen) loadReviewCmd(snap pkgstate.Snapshot) tea.Cmd {
	ctx := context.Background()
	seq := m.loadSeq
	pkg := m.pkgName
	g := m.git
	// After a refusal, the banner names the version now under review
	// (#399); read it only then.
	refused := m.pendingRefusal != ""
	return func() tea.Msg {
		if snap.ReviewErr != nil {
			return reviewLoadedMsg{seq: seq, err: fmt.Errorf("%s: %w", failedReadText(pkgstate.ReadReview), snap.ReviewErr)}
		}
		review := snap.Review
		if review == nil {
			return reviewLoadedMsg{seq: seq, err: fmt.Errorf("%s has no review: Fetch starts one", pkg)}
		}
		if g == nil {
			return reviewLoadedMsg{seq: seq, err: errors.New("git not configured")}
		}

		diff, err := g.ReviewDiff(ctx, pkg, review.BaseCommit, review.UpstreamCommit)
		if err != nil {
			return reviewLoadedMsg{seq: seq, err: err}
		}

		var version string
		if refused {
			// Best effort: a version that cannot be read leaves the
			// banner without one; it never fails the load.
			if raw, err := g.FileAtCommit(ctx, pkg, review.UpstreamCommit, "PKGBUILD"); err == nil {
				if v, unknown := aurinfo.ExtractFullVersion(raw); !unknown {
					version = v
				}
			}
		}

		return reviewLoadedMsg{
			seq:             seq,
			diff:            *diff,
			review:          review,
			upstreamVersion: version,
		}
	}
}

// Labels of the tabs that show file diffs (tui-review.md § Tab Bar).
const (
	tabDiff    = "Diff"
	tabSRCINFO = ".SRCINFO"
	tabInstall = ".install"
	tabPatches = "Patches"
)

// fileTabs are the tabs enabled only when the review changes a file of
// their kind (#385). The Diff tab is always enabled.
var fileTabs = []string{tabSRCINFO, tabInstall, tabPatches}

// tabKinds maps each diff tab to the file kinds it shows: Diff takes
// PKGBUILD and anything unclassified (e.g. LICENSE, stray checksum
// files); .SRCINFO, .install and Patches each take their own kind.
var tabKinds = map[string][]git.FileKind{
	tabDiff:    {git.FileKindPKGBUILD, git.FileKindOther},
	tabSRCINFO: {git.FileKindSRCINFO},
	tabInstall: {git.FileKindInstall},
	tabPatches: {git.FileKindPatch},
}

// tabFiles returns the FileDiffs shown on the diff tab label, in the order
// git reported them. It returns nil for a label that is not a diff tab.
func tabFiles(diff git.GitDiff, label string) []git.FileDiff {
	kinds := tabKinds[label]
	var files []git.FileDiff
	for _, f := range diff.Files {
		for _, k := range kinds {
			if f.Kind == k {
				files = append(files, f)
				break
			}
		}
	}
	return files
}

// setDiff stores a loaded diff, enables each file tab exactly when the
// diff changes a file of its kind, and refills the diff pane. On a first
// review (Import) every file is an addition, so each tab is enabled when
// the package has such a file.
func (m *ReviewScreen) setDiff(diff git.GitDiff) {
	m.diff = diff
	for _, label := range fileTabs {
		m.tabs.SetEnabled(label, len(tabFiles(diff, label)) > 0)
	}
	m.showActiveTabFiles()
}

// showActiveTabFiles fills the diff pane with the active tab's files and
// scrolls it to the top. The Findings tab has its own pane: nothing to do.
func (m *ReviewScreen) showActiveTabFiles() {
	label := m.tabs.Active().Label
	if _, ok := tabKinds[label]; !ok {
		return
	}
	empty := "No changes in the reviewed range."
	if len(m.diff.Files) > 0 {
		empty = "No changes to PKGBUILD or other files here; see the other tabs."
	}
	m.diffPane.SetEmptyText(empty)
	m.diffPane.SetFiles(tabFiles(m.diff, label))
	m.diffPane.GotoTop()
}

// saveReviewCmd asks the App to record decided on the review this screen
// shows (#399). The App saves it only while nothing else is writing the
// package (#545, workflow.md note 16); the result comes back as
// msgs.DecisionSavedMsg.
func (m ReviewScreen) saveReviewCmd(decided *domain.Review) tea.Cmd {
	var expected domain.ReviewID
	if m.review != nil {
		expected = m.review.ID
	}
	req := msgs.DecisionRequestedMsg{
		Pkg:           m.pkgName,
		ReviewID:      expected,
		Status:        decided.Status,
		Rationale:     decided.Rationale,
		ReviewerNotes: decided.ReviewerNotes,
		TraceCtx:      m.traceCtx,
	}
	return func() tea.Msg { return req }
}

// reviewRangeLabel names the reviewed range shown in the comparison
// summary: "<base> → <upstream>", with "(new)" for the empty base of a
// first review (tui-review.md § 2, #387). Before the diff has loaded there
// is no range yet, so it shows "…" rather than a misleading "(new)".
func reviewRangeLabel(diff git.GitDiff) string {
	if diff.UpstreamCommit == "" {
		return "…"
	}
	base := "(new)"
	if diff.BaseCommit != "" {
		base = git.ShortHash(diff.BaseCommit)
	}
	return base + " → " + git.ShortHash(diff.UpstreamCommit)
}

// replacedNoticeText is the toast shown when a reload brings a different
// review than the one on screen (#399).
func replacedNoticeText(oldCommit, newCommit string) string {
	return fmt.Sprintf("A new upstream commit arrived (%s → %s). This review was replaced; review the new changes.",
		git.ShortHash(oldCommit), git.ShortHash(newCommit))
}

// reviewChangedText is the banner text after the engine refused an
// analysis or decision because the stored review changed (#399), short
// enough for the banner's one row, the action included (#581):
// "⚠ approve failed: the review changed (now 1.2-1, 1234567); nothing
// was recorded — check the new changes".
func reviewChangedText(version, commit string) string {
	now := git.ShortHash(commit)
	if version != "" {
		now = version + ", " + now
	}
	return fmt.Sprintf("the review changed (now %s); nothing was recorded — check the new changes", now)
}

func statusTitle(status domain.ReviewStatus) string {
	switch status {
	case domain.ReviewApproved:
		return "Approved"
	case domain.ReviewRejected:
		return "Rejected"
	default:
		return "Pending"
	}
}

func pluralize(count int, singular string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, singular)
	}
	return fmt.Sprintf("%d %ss", count, singular)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// loadedReviewMsg is the shared interface for review+diff messages.
type loadedReviewMsg interface {
	GetReview() *domain.Review
	GetDiff() git.GitDiff
	GetErr() error
}

// applyLoadedReview updates the UI with a loaded review and diff.
// Shared by reviewLoadedMsg case handler.
func (m *ReviewScreen) applyLoadedReview(msg loadedReviewMsg) {
	m.loading = false
	m.changed = false
	m.err = msg.GetErr()
	if msg.GetErr() != nil {
		return
	}
	m.setDiff(msg.GetDiff())
	m.review = msg.GetReview()
	m.findingsPane.SetContent(m.findingsTabContent())
	m.syncLayout()
}

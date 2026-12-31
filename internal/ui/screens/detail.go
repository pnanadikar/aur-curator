package screens

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/debug"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/overlay"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/sanitize"
	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// detailLoadedMsg carries this screen's own reads, beside the package's
// snapshot, which the App loads (#404): the diff, the working tree
// status and the repository metadata. They decide no state and no
// action. err is set only when the diff cannot be loaded; the other
// fields are then zero and must not be used. Status and metadata are
// best-effort: a failure leaves the field at a "not known" value and adds
// a row to warnings.
type detailLoadedMsg struct {
	pkg      domain.PackageName
	diff     git.GitDiff
	status   git.RepositoryStatus
	metadata git.RepositoryMetadata
	warnings []string
	err      error
}

// DetailTab identifies a tab within the Package Details screen.
type DetailTab int

// The tabs, in tab-bar order.
const (
	TabSummary DetailTab = iota
	TabCommits
	TabBuildLog
	TabArtifactHistory
)

// keyMap holds all key bindings for the Package Details screen.
type keyMap struct {
	nextTabKey key.Binding
	prevTabKey key.Binding
	backKey    key.Binding
	helpKey    key.Binding
	enterKey   key.Binding
	fetchKey   key.Binding
	buildKey   key.Binding
	mergeKey   key.Binding
	confirmKey key.Binding
	publishKey key.Binding
	// viewKey opens the active tab's content in the pager (#488).
	viewKey   key.Binding
	scrollKey key.Binding
	// lineUpKey and lineDownKey scroll the content pane by one line
	// (#471).
	lineUpKey   key.Binding
	lineDownKey key.Binding
	// leftKey and rightKey scroll the content pane sideways (#564).
	leftKey   key.Binding
	rightKey  key.Binding
	topKey    key.Binding
	bottomKey key.Binding
}

// newDetailKeys creates the default key bindings for Package Details.
func newDetailKeys() keyMap {
	return keyMap{
		nextTabKey: key.NewBinding(
			key.WithKeys("ctrl+pgdown", "ctrl+right"),
			key.WithHelp("^pgdn/^→", "Next Tab"),
		),
		prevTabKey: key.NewBinding(
			key.WithKeys("ctrl+pgup", "ctrl+left"),
			key.WithHelp("^pgup/^←", "Prev Tab"),
		),
		helpKey: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "Help"),
		),
		backKey: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "Back"),
		),
		enterKey: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "Open Review"),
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
		viewKey: key.NewBinding(
			key.WithKeys("v", "V"),
			key.WithHelp("v", "View"),
		),
		scrollKey: key.NewBinding(
			key.WithKeys("pgup", "pgdown"),
			key.WithHelp("pgup/pgdown", "Scroll"),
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
	}
}

// buildLogLoadedMsg carries the result of reading a package's latest
// build log. Exactly one of content, notice and err describes it: the
// log text; a normal state worth saying (no build yet, waiting for
// output); or a failure, which is shown and never masked (#343).
type buildLogLoadedMsg struct {
	pkg     domain.PackageName
	content string
	notice  string
	err     error
	// build is the record whose log content is, read with it, so the
	// header names the build the log belongs to (#507).
	build *domain.Build
}

// artifactLoadedMsg carries the artifact history for a package. artifacts and
// err may both be set: artifacts contains the records that could be read, and
// err describes the records that could not.
type artifactLoadedMsg struct {
	pkg       domain.PackageName
	artifacts []domain.Artifact
	err       error
	// build is the last successful build, read with the artifacts so
	// the header never compares them with a record from another moment
	// (#507). nil when there is none, or when it could not be read:
	// buildErr then says why.
	build    *domain.Build
	buildErr error
	// inspections are the artifacts' inspections, in the same order,
	// read in the same load (#525). nil without an Inspector.
	inspections []artifactInspection
}

// opFailure records a post-load operation failure that must be surfaced
// via a non-blocking banner without discarding the screen's content.
type opFailure struct {
	kind string // human-readable operation label (e.g. "Fetch", "Build")
	err  error
}

// render is the banner, Package Details' and Review's: "⚠ <Kind> failed:
// <reason>" in the error style, the kind capitalised (#583), one row of
// at most width cells; the reason, makepkg's short form for a build
// (widgets.FailureReason), is cut with "…" before the head (messages.md
// P3, #581).
func (f opFailure) render(width int) string {
	return theme.ErrorStyle().Render(widgets.FitAfter(width, "⚠ "+capitalise(f.kind)+" failed: ", widgets.FailureReason(f.err)...))
}

// capitalise upper-cases the first letter of a kind: the App sends
// "build", "approve" (msgs.OperationFailedMsg.Kind); the banner is a
// sentence, "⚠ Build failed: …". The Operations lane keeps the kind as
// sent (#583).
func capitalise(kind string) string {
	if kind == "" {
		return kind
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// PackageDetailModel represents the full details view for a single
// package, organized into tabs.
type detailFocus int

const (
	detailFocusContent detailFocus = iota
)

// PackageDetailModel is the Package Details screen: one package's
// summary, commits, build log and artifacts, in tabs.
type PackageDetailModel struct {
	deps    deps.Dependencies
	pkgName domain.PackageName
	tab     DetailTab
	focus   detailFocus

	width  int
	height int

	// helpOpen shows the full action help in place of the compact bar
	// (tui-package-details.md § Action Bar Convention).
	helpOpen bool

	// loading is set on arrival until both the screen's own reads and
	// the package's snapshot have arrived. A reload after a result keeps
	// the screen as it is until the new data arrives.
	loading         bool
	extrasLoaded    bool // detailLoadedMsg arrived since the screen was entered
	buildLogLoading bool // true only between a completed Build and buildLogLoadedMsg
	err             error

	opFailure *opFailure

	// snap is the package's snapshot, from the App (#404): the review,
	// the merge check, HEAD, the build records, the counts. The state,
	// the header and the actions all come from it. hasSnap is false
	// until the first one arrives.
	snap    pkgstate.Snapshot
	hasSnap bool

	diff     git.GitDiff
	status   git.RepositoryStatus
	metadata git.RepositoryMetadata

	buildLogContent string
	buildLogNotice  string
	buildLogErr     error
	// buildLogBuild is the record buildLogContent belongs to (#507).
	buildLogBuild *domain.Build
	// followLog jumps to the bottom of the build log once the reload
	// that End started arrives (#343).
	followLog bool
	// buildRequestedAt is when this screen last requested a build. Until
	// a build record that started after it exists, the latest record is
	// the previous build, whose log must not be shown as this one's
	// (#343). Zero when no request is pending.
	buildRequestedAt time.Time
	artifactHistory  []domain.Artifact
	artifactsLoading bool
	artifactErr      error
	// artifactBuild and artifactBuildErr are artifactLoadedMsg's build
	// and buildErr (#507).
	artifactBuild    *domain.Build
	artifactBuildErr error
	// artifactInspections are artifactLoadedMsg's inspections (#525).
	artifactInspections []artifactInspection
	contentPane         widgets.ContentPane
	tabs                widgets.TabBar
	keys                keyMap

	changed bool

	// gate runs the Build confirmation flow (workflow.md § Build
	// Confirmation), shared with the Dashboard.
	gate BuildGate
	// confirmGate runs the Confirm flow (workflow.md § Confirm
	// Confirmation, #525).
	confirmGate ConfirmGate
	// showArtifacts opens the Artifacts tab once the package has loaded
	// (PackageSelectedMsg.ShowArtifacts, #525).
	showArtifacts bool

	// signing is the Signing Keys block (#650).
	signing signingKeys

	// extraWarnings are the rows from this screen's own reads — see
	// detailLoadedMsg. warnings() adds the snapshot's.
	extraWarnings []string
}

// NewPackageDetailModel constructs a new PackageDetailModel.
func NewPackageDetailModel(deps deps.Dependencies) PackageDetailModel {
	return PackageDetailModel{
		deps:        deps,
		tab:         TabSummary,
		contentPane: widgets.NewContentPane(),
		tabs:        widgets.NewTabBar([]widgets.Tab{{Label: "Summary", Enabled: true}, {Label: "Commits", Enabled: true}, {Label: "Build Log", Enabled: true}, {Label: "Artifacts", Enabled: true}}),
		keys:        newDetailKeys(),
		gate:        NewBuildGate(deps),
		confirmGate: NewConfirmGate(deps),
	}
}

// Init loads the package: this screen's own reads, and its snapshot,
// which it asks the App for (#404). Every reload goes through here. The
// two are one "load" trace, so their records share its ID (#605).
func (m PackageDetailModel) Init() tea.Cmd {
	ctx := trace.WithPackage(trace.Start(context.Background(), "load"), m.pkgName)
	return tea.Batch(m.loadDetailCmd(ctx), m.wantSnapshotCmd(ctx))
}

// wantSnapshotCmd asks the App for this package's snapshot, under ctx's
// trace (the App starts one when ctx has none).
func (m PackageDetailModel) wantSnapshotCmd(ctx context.Context) tea.Cmd {
	pkg := m.pkgName
	if pkg == "" {
		return nil
	}
	return func() tea.Msg { return msgs.SnapshotWantedMsg{Pkg: pkg, TraceCtx: ctx} }
}

// loadDetailCmd loads this screen's own reads: the diff, status and
// metadata, under ctx's trace (#605). The rest comes in the snapshot.
func (m PackageDetailModel) loadDetailCmd(ctx context.Context) tea.Cmd {
	pkg := m.pkgName
	ctx = trace.WithPackage(ctx, pkg) // its records name the package (#607)
	g := m.deps.Git
	return func() tea.Msg {
		// A failed load fails the screen; it goes to the error log too,
		// so Nav Menu 5 shows it (#597).
		failed := func(err error) tea.Msg {
			errorlog.Error(ctx, "detail", "package details not read", err)
			return detailLoadedMsg{pkg: pkg, err: err}
		}
		if g == nil {
			return failed(errors.New("git not configured"))
		}
		diff, err := g.Diff(ctx, pkg)
		if err != nil {
			return failed(err)
		}

		// Status and metadata are best-effort. A failed check leaves its
		// field at a "not known" value and adds a warning row: it never
		// fails the whole screen, and a failure is never shown as a real
		// value.
		var warnings []string
		warn := func(check, what string, err error) {
			trace.Log(ctx, "loadDetailCmd", "check", check, "error", err.Error())
			warnings = append(warnings, "Could not check "+what+": "+strings.ReplaceAll(err.Error(), "\n", " "))
		}

		var status git.RepositoryStatus
		if s, err := g.Status(ctx, pkg); err != nil {
			warn("Status", "working tree status", err)
		} else if s != nil {
			status = *s
		}

		var metadata git.RepositoryMetadata
		if md, err := g.Metadata(ctx, pkg); err != nil {
			warn("Metadata", "repository metadata", err)
		} else if md != nil {
			metadata = *md
		}

		return detailLoadedMsg{
			pkg:      pkg,
			diff:     *diff,
			status:   status,
			metadata: metadata,
			warnings: warnings,
		}
	}
}

// loadBuildLogCmd loads the content of the latest build log for the current package.
func (m PackageDetailModel) loadBuildLogCmd() tea.Cmd {
	pkg, d, requestedAt := m.pkgName, m.deps, m.buildRequestedAt
	return func() tea.Msg {
		out := buildLogLoadedMsg{pkg: pkg}
		fail := func(ctx context.Context, err error) tea.Msg {
			out.err = err
			trace.Log(ctx, "buildLog", "error", err.Error())
			errorlog.Error(ctx, "build_log", "build log not read", err)
			return out
		}
		ctx := trace.WithPackage(trace.Start(context.Background(), "build_log_load"), pkg) // #605

		if d.BuildEngine == nil || d.BuildEngine.BuildStore() == nil {
			return fail(ctx, errors.New("build store not configured"))
		}
		bs := d.BuildEngine.BuildStore()

		build, err := bs.Get(pkg)
		switch {
		case errors.Is(err, domain.ErrNotFound), err == nil && build == nil:
			out.notice = "No builds yet"
			return out
		case err != nil:
			return fail(ctx, fmt.Errorf("read build record: %w", err))
		}
		if !requestedAt.IsZero() && build.StartTime.Before(requestedAt) {
			// Still the previous build's record: the requested build has
			// not started yet (it may be queued behind other operations).
			out.notice = "Waiting for the build to start…"
			return out
		}
		if build.LogLocation == "" {
			out.notice = "No log recorded for this build"
			return out
		}

		running := build.Status == domain.BuildPending || build.Status == domain.BuildRunning
		content, err := bs.ReadBuildLog(build.ID, build.LogLocation)
		// The JSON store reports a missing log file as domain.ErrNotFound.
		missing := errors.Is(err, domain.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
		switch {
		case missing && running:
			out.notice = "Waiting for output…" // makepkg has not created the log yet
			return out
		case missing:
			return fail(ctx, fmt.Errorf("build log %s is missing", build.LogLocation))
		case err != nil:
			return fail(ctx, fmt.Errorf("read build log %s: %w", build.LogLocation, err))
		case strings.TrimSpace(content) == "" && running:
			out.notice = "Waiting for output…"
			return out
		case strings.TrimSpace(content) == "":
			out.notice = "Build log is empty"
			return out
		}
		out.content = content
		out.build = build
		return out
	}
}

// AbandonGates ends a Build or Confirm flow in progress: the screen is
// being left (#658).
func (m PackageDetailModel) AbandonGates() PackageDetailModel {
	m.gate, m.confirmGate = m.gate.Reset(), m.confirmGate.Reset()
	return m
}

// Update processes messages for the package detail screen.
func (m PackageDetailModel) Update(msg tea.Msg) (PackageDetailModel, tea.Cmd) {
	gate, gateCmd, handled := m.gate.Update(msg)
	m.gate = gate
	if m.gate.Requested() {
		// The build was just requested: show the Build Log tab now, not
		// after the build completes (#343). The log is not loaded yet —
		// the latest record is still the previous build until this one
		// starts — so End is what loads it.
		m.gate = m.gate.Reset()
		m.tab = TabBuildLog
		m.buildLogLoading = false
		m.buildLogContent = ""
		m.buildLogErr = nil
		m.buildLogNotice = "Build queued — press End to load its output"
		m.buildRequestedAt = time.Now()
		m.syncLayout()
		m.refreshContent()
	}
	if handled {
		return m, gateCmd
	}
	cgate, cgateCmd, chandled := m.confirmGate.Update(msg)
	m.confirmGate = cgate
	if _, wanted := m.confirmGate.ArtifactsWanted(); wanted {
		// `a` in the Confirm modal: show the Artifacts tab (#525).
		m.confirmGate = m.confirmGate.Reset()
		var tabCmd tea.Cmd
		m, tabCmd = m.showArtifactsTab()
		return m, tea.Batch(cgateCmd, tabCmd)
	}
	if chandled {
		return m, cgateCmd
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		debug.Logf("detail", "WindowSizeMsg W=%d H=%d", msg.Width, msg.Height)
		m.gate.SetWidth(m.width)
		m.confirmGate.SetWidth(m.width)
		m.syncLayout()
		return m, nil
	case detailLoadedMsg:
		if msg.pkg != m.pkgName {
			return m, nil // a load for a package this screen no longer shows
		}
		m.err = msg.err
		if msg.err != nil {
			m.loading = false
			m.showArtifacts = false
			return m, nil
		}
		m.extrasLoaded = true
		m.diff = msg.diff
		m.status = msg.status
		m.metadata = msg.metadata
		m.extraWarnings = msg.warnings
		return m.loaded()
	case msgs.SnapshotLoadedMsg:
		// Only accepted snapshots reach a screen (#404).
		if msg.Pkg != m.pkgName {
			return m, nil
		}
		m.snap = msg.Snapshot
		m.hasSnap = true
		// The keys are read after every snapshot: the commit may have
		// changed. Not in the snapshot itself, which the Dashboard loads
		// for every package (#650).
		var keysCmd, cmd tea.Cmd
		m, keysCmd = m.loadKeys()
		m, cmd = m.loaded()
		return m, tea.Batch(keysCmd, cmd)
	case signingKeysMsg:
		if m.signing.apply(msg, m.pkgName) {
			m.refreshContent()
		}
		return m, nil
	case msgs.DecisionSavedMsg:
		// A decision on this package changes its state: reload its
		// snapshot (#404).
		if m.pkgName == "" || msg.Pkg != m.pkgName {
			return m, nil
		}
		return m, m.wantSnapshotCmd(msg.TraceCtx)
	case msgs.OperationCompletedMsg:
		if m.pkgName == "" {
			return m, nil
		}
		if msg.OpID != string(m.pkgName) {
			return m, nil
		}
		m.opFailure = nil
		m.buildRequestedAt = time.Time{}
		if msg.Build != nil {
			m.tab = TabBuildLog
			m.buildLogLoading = true
			m.syncLayout()
			m.refreshContent()
			return m, tea.Batch(m.Init(), m.loadBuildLogCmd())
		}
		m.syncLayout()
		return m, m.Init()
	case msgs.OperationCancelledMsg:
		if m.pkgName == "" || msg.OpID != string(m.pkgName) {
			return m, nil
		}
		// A cancelled build is not recorded (#304): the previous record
		// stays, so stop waiting for a build that will never start.
		if !m.buildRequestedAt.IsZero() {
			m.buildRequestedAt = time.Time{}
			m.buildLogContent = ""
			m.buildLogErr = nil
			m.buildLogNotice = "Build cancelled"
			m.refreshContent()
		}
		// A cancelled operation may have written part of its work:
		// reload (#404).
		return m, m.Init()
	case msgs.OperationFailedMsg:
		if m.pkgName == "" {
			return m, nil
		}
		if msg.OpID != string(m.pkgName) {
			return m, nil
		}
		m.opFailure = &opFailure{
			kind: msg.Kind,
			err:  msg.Err,
		}
		// A build that failed before recording itself would otherwise
		// leave the tab waiting for it forever.
		m.buildRequestedAt = time.Time{}
		m.syncLayout()
		// A failed operation may have written part of its work (a failed
		// build's record): reload, keeping the banner (#404).
		return m, m.Init()
	case PackageSelectedMsg:
		m.gate = m.gate.Reset()
		m.confirmGate = m.confirmGate.Reset()
		m.showArtifacts = msg.ShowArtifacts
		m.pkgName = msg.Pkg
		m.tab = TabSummary
		m.loading = true
		m.extrasLoaded = false
		m.err = nil
		m.opFailure = nil
		m.snap = pkgstate.Snapshot{}
		m.hasSnap = false
		m.changed = false
		m.signing = m.signing.reset()
		m.buildLogContent = ""
		m.buildLogNotice = ""
		m.buildLogErr = nil
		m.buildLogBuild = nil
		m.followLog = false
		m.buildRequestedAt = time.Time{}
		m.artifactHistory = nil
		m.artifactsLoading = false
		m.artifactErr = nil
		m.artifactBuild = nil
		m.artifactBuildErr = nil
		m.artifactInspections = nil
		m.refreshContent()
		return m, m.Init()
	case buildLogLoadedMsg:
		if msg.pkg != m.pkgName {
			return m, nil // a load for a package this screen no longer shows
		}
		m.buildLogLoading = false
		m.buildLogContent = msg.content
		m.buildLogNotice = msg.notice
		m.buildLogErr = msg.err
		m.buildLogBuild = msg.build
		m.refreshContent()
		if m.followLog {
			m.followLog = false
			m.contentPane.GotoBottom()
		}
		return m, nil
	case artifactLoadedMsg:
		if msg.pkg != m.pkgName {
			return m, nil
		}
		m.artifactsLoading = false
		m.artifactHistory = msg.artifacts
		m.artifactErr = msg.err
		m.artifactBuild = msg.build
		m.artifactBuildErr = msg.buildErr
		m.artifactInspections = msg.inspections
		m.refreshContent()
		return m, nil
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	// Not loaded (loading, or the load failed): only the keys that need
	// no package act (#597).
	if m.loading || m.err != nil {
		return m.unloadedKey(keyMsg)
	}

	if key.Matches(keyMsg, m.keys.helpKey) || (m.helpOpen && key.Matches(keyMsg, m.keys.backKey)) {
		m.helpOpen = !m.helpOpen
		m.syncLayout()
		return m, nil
	}

	if key.Matches(keyMsg, m.keys.backKey) {
		changed := m.changed
		return m, func() tea.Msg { return msgs.BackMsg{Changed: changed} }
	}

	// Open Review needs a review (workflow.md § Dashboard / Package
	// Details); the Review screen never creates one (#547).
	av := m.availability()
	if key.Matches(keyMsg, m.keys.enterKey) {
		if !av.OpenReview.Enabled {
			return m, nil
		}
		return m, func() tea.Msg {
			return msgs.NavigateMsg{To: msgs.ScreenReview, Package: m.pkgName}
		}
	}

	if key.Matches(keyMsg, m.keys.fetchKey) && m.deps.Git != nil {
		return m, func() tea.Msg {
			ctx := trace.WithPackage(trace.Start(context.Background(), "fetch"), m.pkgName) // #605
			trace.Log(ctx, "key", "action", "fired")
			return msgs.FetchRequestedMsg{Pkg: m.pkgName, TraceCtx: ctx}
		}
	}

	if key.Matches(keyMsg, m.keys.mergeKey) && av.Merge.Enabled {
		return m, func() tea.Msg {
			ctx := trace.WithPackage(trace.Start(context.Background(), "merge"), m.pkgName) // #605
			trace.Log(ctx, "key", "action", "fired")
			return msgs.MergeRequestedMsg{Pkg: m.pkgName, TraceCtx: ctx}
		}
	}

	if key.Matches(keyMsg, m.keys.confirmKey) && av.Confirm.Enabled {
		var cmd tea.Cmd
		m.confirmGate, cmd = m.confirmGate.Start(m.pkgName, m.tab == TabArtifactHistory)
		return m, cmd
	}

	if key.Matches(keyMsg, m.keys.publishKey) && av.Publish.Enabled {
		pkg := m.pkgName
		return m, func() tea.Msg {
			ctx := trace.WithPackage(trace.Start(context.Background(), "publish"), pkg) // #605
			trace.Log(ctx, "key", "action", "fired")
			return msgs.PublishRequestedMsg{Pkg: pkg, TraceCtx: ctx}
		}
	}

	if key.Matches(keyMsg, m.keys.buildKey) && av.Build.Enabled {
		var cmd tea.Cmd
		m.gate, cmd = m.gate.Start(m.pkgName)
		return m, cmd
	}

	// v: the active tab's content in the pager (tui-review.md § Your Own
	// Tools, #488). No Package Details tab shows a diff.
	if key.Matches(keyMsg, m.keys.viewKey) {
		content := m.contentPane.Content()
		if content == "" {
			return m, nil
		}
		return m, openPager(m.pkgName, pagerName(detailTabLabels[m.tab], false), content)
	}

	if cmd, ok := navMenuKey(keyMsg); ok {
		return m, cmd
	}

	// Tab navigation (ctrl+pgup/ctrl/left and ctrl+pgdown/ctrl/right)
	if key.Matches(keyMsg, m.keys.prevTabKey) {
		m.tab = (m.tab + 3) % 4
		m.contentPane.GotoLeft() // a new tab starts at the left edge (#564)
		m.syncLayout()
		if m.tab == TabArtifactHistory {
			m.artifactsLoading = true
			m.artifactErr = nil
		}
		m.refreshContent()
		return m, m.tabLoadCmd()
	}
	if key.Matches(keyMsg, m.keys.nextTabKey) {
		m.tab = (m.tab + 1) % 4
		m.contentPane.GotoLeft() // a new tab starts at the left edge (#564)
		m.syncLayout()
		if m.tab == TabArtifactHistory {
			m.artifactsLoading = true
			m.artifactErr = nil
		}
		m.refreshContent()
		return m, m.tabLoadCmd()
	}

	// Content-pane scrolling claims pgup/pgdown, home/end (#344), up/k,
	// down/j (#471) and left/h, right/l (#564). Only pgup/pgdown are
	// forwarded to the viewport: its Update also acts on f, b, d, u and
	// space, and an unavailable action's key (b with Build disabled)
	// reaches this point.
	if m.focus == detailFocusContent {
		switch {
		case key.Matches(keyMsg, m.keys.scrollKey):
			cmd := m.contentPane.Update(msg)
			return m, cmd
		case key.Matches(keyMsg, m.keys.lineUpKey):
			m.contentPane.LineUp()
			return m, nil
		case key.Matches(keyMsg, m.keys.lineDownKey):
			m.contentPane.LineDown()
			return m, nil
		case key.Matches(keyMsg, m.keys.leftKey):
			m.contentPane.ScrollLeft()
			return m, nil
		case key.Matches(keyMsg, m.keys.rightKey):
			m.contentPane.ScrollRight()
			return m, nil
		case key.Matches(keyMsg, m.keys.topKey):
			m.contentPane.GotoTop()
			return m, nil
		case key.Matches(keyMsg, m.keys.bottomKey) && m.tab == TabBuildLog:
			// End on the Build Log tab re-reads the log, then jumps to
			// its bottom: the way to see a running build's latest output
			// (#343).
			m.contentPane.GotoBottom()
			m.followLog = true
			return m, m.loadBuildLogCmd()
		case key.Matches(keyMsg, m.keys.bottomKey):
			m.contentPane.GotoBottom()
			return m, nil
		}
	}

	return m, nil
}

// unloadedKey handles a key while the screen has not loaded: Esc goes
// back and the Nav Menu works, as the screen shows; every other key acts
// on the package, so does nothing yet (#597).
func (m PackageDetailModel) unloadedKey(keyMsg tea.KeyMsg) (PackageDetailModel, tea.Cmd) {
	if key.Matches(keyMsg, m.keys.backKey) {
		changed := m.changed
		return m, func() tea.Msg { return msgs.BackMsg{Changed: changed} }
	}
	cmd, _ := navMenuKey(keyMsg)
	return m, cmd
}

// navMenuKey is the Nav Menu's keys on Package Details, loaded or not
// (#597): the command for the key, and whether the key is the menu's.
// [3] Settings is the menu's but does nothing yet.
func navMenuKey(keyMsg tea.KeyMsg) (tea.Cmd, bool) {
	switch keyMsg.String() {
	case "1":
		return func() tea.Msg {
			return msgs.NavigateMsg{To: msgs.ScreenDashboard, FromMenu: true}
		}, true
	case "2":
		return func() tea.Msg {
			return msgs.NavigateMsg{To: msgs.ScreenRepositoryStatus, FromMenu: true}
		}, true
	case "3":
		return nil, true
	case "4":
		return func() tea.Msg { return msgs.OpenGuideMsg{} }, true
	case "5":
		return func() tea.Msg { return msgs.OpenErrorLogMsg{} }, true
	case "6":
		return func() tea.Msg { return msgs.OpenActivityLogMsg{} }, true
	case "q", "Q":
		return func() tea.Msg { return msgs.QuitRequestedMsg{} }, true
	}
	return nil, false
}

// loaded finishes the arrival once both the screen's own reads and the
// snapshot are in, and refreshes the content either way.
func (m PackageDetailModel) loaded() (PackageDetailModel, tea.Cmd) {
	m.refreshContent()
	if m.loading && m.extrasLoaded && m.hasSnap {
		m.loading = false
		m.syncLayout()
		if m.showArtifacts {
			m.showArtifacts = false
			return m.showArtifactsTab()
		}
	}
	m.syncLayout()
	return m, nil
}

// loadKeys starts reading the keys of the commit the next build would use
// (#650). No command when the snapshot names none, or without a Keyring
// (tests).
func (m PackageDetailModel) loadKeys() (PackageDetailModel, tea.Cmd) {
	commit, _ := m.snap.NextBuildCommit()
	var cmd tea.Cmd
	m.signing, cmd = m.signing.load(m.deps.Git, m.deps.Keyring, m.pkgName, commit)
	return m, cmd
}

// ReloadKeys reads the signing keys again: App calls it when Back returns
// to a loaded screen, so a key imported in another terminal meanwhile
// shows, and an answer that came while another screen was active is not
// waited for (#650).
func (m PackageDetailModel) ReloadKeys() (PackageDetailModel, tea.Cmd) {
	if !m.hasSnap {
		return m, nil
	}
	m, cmd := m.loadKeys()
	m.refreshContent()
	return m, cmd
}

// Snapshot returns the package's snapshot this screen shows: the zero
// value until one has arrived.
func (m PackageDetailModel) Snapshot() pkgstate.Snapshot {
	return m.snap
}

// Package returns the package this screen is currently showing.
func (m PackageDetailModel) Package() domain.PackageName {
	return m.pkgName
}

// MarkChanged records that this package's state changed while the
// user was away from Package Details (e.g. a review decision was
// recorded), so the next Back navigation relays that to the Dashboard.
func (m PackageDetailModel) MarkChanged() PackageDetailModel {
	m.changed = true
	return m
}

// Loaded reports whether the screen has loaded its package: false while
// it loads and after a failed load. App loads an unloaded screen again
// when Back returns to it (#597).
func (m PackageDetailModel) Loaded() bool {
	return !m.loading && m.err == nil
}

// refresh clears stale post-load failure state when the Package Details
// screen is re-entered via Back navigation (no new instance is
// constructed). This prevents the op-failure banner from persisting
// across a Review round-trip.
func (m PackageDetailModel) Refresh() PackageDetailModel {
	m.opFailure = nil
	m.syncLayout()
	return m
}

// fixedPartsAboveContent returns the fixed chrome rows rendered above the
// tab content pane, in order.
func (m PackageDetailModel) fixedPartsAboveContent() []string {
	parts := []string{
		m.renderNavMenu(),
		"",
	}
	if m.opFailure != nil {
		parts = append(parts, m.opFailure.render(max(m.width-8, 20)))
	}
	parts = append(parts,
		m.renderHeader(),
		m.renderStatsRow(),
	)
	parts = append(parts, m.renderWarnings()...)
	parts = append(parts, m.renderTabBar())
	return parts
}

// warnings are the warning rows (tui-package-details.md § 5): the
// snapshot's failed reads, in read order, then this screen's own failed
// checks, then the local-commits notice. The versions are not shown on
// this screen, so a failed version read is only logged.
func (m PackageDetailModel) warnings() []warningRow {
	var out []warningRow
	if m.hasSnap {
		for _, f := range m.snap.Failures() {
			if text := failedReadText(f.Read); text != "" {
				out = append(out, warningRow{text: text + ": " + strings.ReplaceAll(f.Err.Error(), "\n", " ")})
			}
		}
	}
	for _, w := range m.extraWarnings {
		out = append(out, warningRow{text: w})
	}
	if m.hasSnap && m.snap.LocalCommitsErr == nil && m.snap.LocalCommits > 0 {
		out = append(out, warningRow{text: fmt.Sprintf("%d local commit(s) not on upstream", m.snap.LocalCommits), caution: true})
	}
	return out
}

// warningRow is one of Package Details' warning rows: a failed read or
// check (the error style), or, with caution, something worth a look
// (the caution style; messages.md P5, #583).
type warningRow struct {
	text    string
	caution bool
}

// renderWarnings returns one row per warning, in its look (#583). Rows
// are single-line and cut to the pane width with "…" (messages.md P3,
// #581), so the measured layout matches what is drawn.
func (m PackageDetailModel) renderWarnings() []string {
	warnings := m.warnings()
	if len(warnings) == 0 {
		return nil
	}
	rows := make([]string, len(warnings))
	for i, w := range warnings {
		style := theme.ErrorStyle()
		if w.caution {
			style = theme.CautionStyle()
		}
		rows[i] = style.Render(widgets.FitLine(max(m.width-8, 20), "⚠ "+w.text))
	}
	return rows
}

// fixedPartsBelowContent returns the fixed chrome rows rendered below the
// tab content pane, in order.
func (m PackageDetailModel) fixedPartsBelowContent() []string {
	return []string{m.renderActionBar()}
}

func (m *PackageDetailModel) syncLayout() {
	paneWidth := max(m.width-8, 0)
	m.contentPane.SetSize(paneWidth, m.contentHeight())
	m.tabs.SetWidth(paneWidth)
}

// contentHeight is the rows available to the tab content pane: total height
// minus the screen frame and the measured fixed parts.
func (m PackageDetailModel) contentHeight() int {
	parts := append(m.fixedPartsAboveContent(), m.fixedPartsBelowContent()...)
	return widgets.FlexHeight(m.height, parts...)
}

// View renders the package detail screen.
func (m PackageDetailModel) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}

	if m.pkgName == "" {
		return theme.DocStyle().Render("Package Details (no package selected)\n\nEsc Back")
	}

	if m.loading {
		return m.unloadedView("Loading " + string(m.pkgName) + "…")
	}

	if m.err != nil {
		// Wrapped to the box: the box cuts a wider line, and the error
		// is the whole message (#597).
		w := widgets.ScreenContentWidth(m.width)
		return m.unloadedView(theme.ErrorStyle().Width(w).Render("⚠ " + m.err.Error()))
	}

	parts := append(m.fixedPartsAboveContent(), m.renderTabContent())
	parts = append(parts, m.fixedPartsBelowContent()...)

	body := widgets.WrapScreenBody(m.width, strings.Join(parts, "\n"))
	if m.gate.ModalOpen() {
		return overlay.Render(body, m.gate.View(), m.width, m.height)
	}
	if m.confirmGate.ModalOpen() {
		return overlay.Render(body, m.confirmGate.View(), m.width, m.height)
	}
	return body
}

// unloadedView is the screen before its package has loaded, or after the
// load failed: the Nav Menu, where the loaded screen has it, so it does
// not move when loading ends; then the message and Esc Back. These are
// the keys that act (#597).
func (m PackageDetailModel) unloadedView(message string) string {
	parts := []string{m.renderNavMenu(), "", message, "", "Esc Back"}
	return widgets.WrapScreenBody(m.width, strings.Join(parts, "\n"))
}

func (m PackageDetailModel) renderNavMenu() string {
	return widgets.RenderNavMenu(widgets.DefaultNavItems())
}

// availability is the package's state and actions, from its snapshot
// (#404): the header, the action bar and the keys all read it, so they
// cannot disagree, with each other or with the Dashboard.
func (m PackageDetailModel) availability() pkgstate.Availability {
	return pkgstate.Actions(m.snap)
}

// renderHeader is the screen's first line: the package and its state.
// Where Esc goes is shown by the App header's breadcrumb (#533).
func (m PackageDetailModel) renderHeader() string {
	lifecycleState := stateText(m.availability())
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		theme.HeaderStyle().Render(string(m.pkgName)),
		"  ",
		theme.SubtleStyle().Render("Lifecycle: "),
		theme.HeaderStyle().Render(lifecycleState),
	)
}

func (m PackageDetailModel) renderStatsRow() string {
	commitsBehind := "—"
	if m.hasSnap && m.snap.CommitsBehindErr == nil {
		commitsBehind = fmt.Sprintf("%d", m.snap.CommitsBehind)
	}

	var statusStr string
	switch {
	case m.status.Clean:
		statusStr = "Clean"
	case m.status.Detached:
		statusStr = "Detached HEAD"
	case m.status.HasUntracked:
		statusStr = "Has untracked files"
	case m.status.HasModified:
		statusStr = "Uncommitted changes"
	default:
		statusStr = "—"
	}

	branch := "—"
	if m.metadata.CurrentBranch != "" {
		branch = m.metadata.CurrentBranch
	}

	url := "—"
	if m.metadata.OriginURL != "" {
		url = m.metadata.OriginURL
	}

	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		theme.SubtleStyle().Render("Commits Behind: "+commitsBehind),
		"  ",
		theme.SubtleStyle().Render("Status: "+statusStr),
		"  ",
		theme.SubtleStyle().Render("Branch: "+branch),
		"  ",
		theme.SubtleStyle().Render("Origin: "+url),
	)
}

func (m PackageDetailModel) renderTabBar() string {
	m.tabs.SetActive(int(m.tab))

	return m.tabs.View("")
}

func (m PackageDetailModel) renderTabContent() string {
	return m.contentPane.View()
}

func (m PackageDetailModel) renderSummaryTab() string {
	var b strings.Builder

	// Review Summary
	b.WriteString("\n" + theme.HeaderStyle().Render("Review Summary") + "\n")
	review := m.snap.Review
	switch {
	case m.snap.ReviewErr != nil:
		b.WriteString(theme.ErrorStyle().Render("⚠ Could not read the review") + "\n")
	case review == nil:
		b.WriteString(theme.SubtleStyle().Render("No review") + "\n")
	default:
		b.WriteString(theme.SubtleStyle().Render(m.renderFindingsSummary()) + "\n")
		statusStr := strings.ToUpper(string(review.Status)[:1]) + string(review.Status)[1:]
		b.WriteString(theme.SubtleStyle().Render(fmt.Sprintf("Status: %s", statusStr)) + "\n")
		decisionStr := "—"
		if !review.DecisionTime.IsZero() {
			decisionStr = review.DecisionTime.Format("2006-01-02 15:04:05")
		}
		b.WriteString(theme.SubtleStyle().Render(fmt.Sprintf("Decided on: %s", decisionStr)) + "\n")
	}

	// Signing Keys (#650)
	if m.deps.Keyring != nil {
		commit, known := m.snap.NextBuildCommit()
		title := "Signing Keys"
		if commit != "" {
			title += " (" + git.ShortHash(commit) + ")"
		}
		b.WriteString("\n" + theme.HeaderStyle().Render(title) + "\n")
		switch {
		case !known:
			b.WriteString(theme.SubtleStyle().Render("Could not tell which commit the next build uses") + "\n")
		case commit == "":
			b.WriteString(theme.SubtleStyle().Render("Nothing to build yet") + "\n")
		default:
			b.WriteString(m.signing.render("Help (menu 4)") + "\n")
		}
	}

	// Latest Build
	b.WriteString("\n" + theme.HeaderStyle().Render("Latest Build") + "\n")
	latest := m.snap.Latest
	switch {
	case m.snap.LatestErr != nil:
		b.WriteString(theme.SubtleStyle().Render("Could not read the latest build") + "\n")
	case latest == nil:
		b.WriteString(theme.SubtleStyle().Render("No builds recorded") + "\n")
	default:
		statusStr := string(latest.Status)
		startTime := "—"
		if !latest.StartTime.IsZero() {
			startTime = latest.StartTime.Format("2006-01-02 15:04:05")
		}
		b.WriteString(theme.SubtleStyle().Render(fmt.Sprintf("Status: %s  Start: %s", statusStr, startTime)) + "\n")
		if latest.EndTime != nil && !latest.EndTime.IsZero() {
			duration := latest.EndTime.Sub(latest.StartTime)
			b.WriteString(theme.SubtleStyle().Render(fmt.Sprintf("Duration: %s", duration.Round(time.Second))) + "\n")
		}
		b.WriteString("\n")
	}

	return b.String()
}

func (m PackageDetailModel) renderFindingsSummary() string {
	return findingsSummary(m.deps.Policy, m.snap.Review)
}

func (m PackageDetailModel) loadArtifactHistoryCmd() tea.Cmd {
	pkg, d := m.pkgName, m.deps
	return func() tea.Msg {
		out := artifactLoadedMsg{pkg: pkg}
		fail := func(ctx context.Context, err error) tea.Msg {
			out.err = err
			trace.Log(ctx, "artifacts_load", "error", err.Error())
			errorlog.Error(ctx, "artifacts", "artifacts not read", err)
			return out
		}
		ctx := trace.WithPackage(trace.Start(context.Background(), "artifacts_load"), pkg) // #605

		if d.BuildEngine == nil {
			return fail(ctx, errors.New("artifact store not configured"))
		}
		artStore := d.BuildEngine.ArtifactStore()
		if artStore == nil {
			return fail(ctx, errors.New("artifact store not configured"))
		}

		arts, err := artStore.GetArtifactsByPackage(pkg)

		if arts == nil {
			arts = []domain.Artifact{}
		}

		if err != nil {
			trace.Log(ctx, "artifacts_load", "error", err.Error())
			errorlog.Error(ctx, "artifacts", "artifacts not read", err)
		}
		out = artifactLoadedMsg{pkg: pkg, artifacts: arts, err: err}
		out.inspections = inspectArtifacts(ctx, d, pkg, arts)

		// The build the artifacts came from, for the header (#507).
		if len(arts) > 0 && d.BuildEngine.BuildStore() != nil {
			b, berr := d.BuildEngine.BuildStore().GetLastSuccess(pkg)
			switch {
			case errors.Is(berr, domain.ErrNotFound):
			case berr != nil:
				out.buildErr = berr
				trace.Log(ctx, "artifacts_load", "lastSuccess", "unreadable", "error", berr.Error())
				errorlog.Error(ctx, "artifacts", "last successful build not read", berr)
			default:
				out.build = b
			}
		}
		return out
	}
}

func formatSize(size int64) string {
	units := []string{"B", "KB", "MB", "GB"}
	if size <= 0 {
		return "0 B"
	}
	log := math.Log(float64(size)) / math.Log(1024)
	val := int64(log)
	if val >= int64(len(units)) {
		val = int64(len(units)) - 1
	}
	value := float64(size) / math.Pow(1024, float64(val))
	return fmt.Sprintf("%.1f %s", value, units[val])
}

func renderCommitsContent(commits []git.Commit) string {
	if len(commits) == 0 {
		return theme.SubtleStyle().Render("No commits in diff")
	}

	var b strings.Builder
	for _, c := range commits {
		hash := git.ShortHash(c.Hash)
		// Author and subject are the committer's text: escaped, never
		// raw (#491).
		line := fmt.Sprintf("  %s  %s  %s  %s",
			theme.DiffHeaderStyle().Render(hash),
			theme.RenderEscaped(c.Author, theme.SubtleStyle()),
			theme.RenderEscaped(c.Subject, theme.DiffContextStyle()),
			theme.SubtleStyle().Render(c.Date),
		)
		b.WriteString(line + "\n")
	}
	return b.String()
}

// renderBuildLogView renders the Build Log tab: an error, a notice, or
// the log itself under header (#343, #507).
func renderBuildLogView(content, notice string, err error, header string) string {
	switch {
	case err != nil:
		return theme.ErrorStyle().Render("⚠ Could not load the build log: " + err.Error())
	case notice != "":
		return theme.SubtleStyle().Render(notice)
	}
	return renderBuildLogContent(header, content)
}

// renderBuildLogContent renders the log under header, which ends in its
// own blank line; header is "" when the build is not known.
func renderBuildLogContent(header, buildLogContent string) string {
	if buildLogContent == "" {
		return theme.SubtleStyle().Render("No build log available")
	}
	return header + sanitize.ForLogDisplay(buildLogContent)
}

// buildHeaderTime is the start-time layout in build headers: local time,
// e.g. "6 Nov 2026 20:13" (tui-package-details.md § Build Log).
const buildHeaderTime = "2 Jan 2006 15:04"

// buildIdentity is a build's header line: its commit, start time and,
// with withStatus, its status (tui-package-details.md § Build Log, § Artifacts,
// #507).
func buildIdentity(b *domain.Build, withStatus bool) string {
	commit := git.ShortHash(b.ReviewedCommit)
	if commit == "" {
		commit = "—"
	}
	s := commit + " · " + b.StartTime.Local().Format(buildHeaderTime)
	if withStatus {
		s += " · " + string(b.Status)
	}
	return s
}

// updateNote is the Update Note for a build of builtCommit
// (tui-package-details.md § Update Note, #507), or "" when the build is
// current or the inputs cannot tell. An empty headCommit or an unknown
// merge state skips its row: the note is never a guess.
func updateNote(builtCommit, headCommit string, review *domain.Review, mergeKnown, isMerged bool) string {
	if builtCommit == "" {
		return ""
	}
	if headCommit != "" && headCommit != builtCommit {
		return fmt.Sprintf("An update merged since (%s) is not built yet.", git.ShortHash(headCommit))
	}
	if review != nil && review.UpstreamCommit != "" && review.Status != domain.ReviewRejected && mergeKnown && !isMerged {
		return fmt.Sprintf("An update fetched since (%s) is not built yet.", git.ShortHash(review.UpstreamCommit))
	}
	return ""
}

// renderBuildHeader renders a header line, the note under it if any, and
// a blank line. The note (an update not built yet) is worth a look, not a
// failure: ⚠ and the caution style (messages.md P5, #583).
func renderBuildHeader(identity, note string) string {
	s := theme.HeaderStyle().Render(identity) + "\n"
	if note != "" {
		s += theme.CautionStyle().Render("⚠ "+note) + "\n"
	}
	return s + "\n"
}

// buildLogHeader is the Build Log tab's header for the record whose log
// is shown, or "" when there is none (#507), with the network the build
// had when its log says (#522).
func (m PackageDetailModel) buildLogHeader() string {
	b := m.buildLogBuild
	if b == nil {
		return ""
	}
	return renderBuildHeader(buildIdentity(b, true)+networkPart(m.buildLogContent), m.updateNote(b))
}

// networkPart is the Build Log header's network, read from the log's
// own line (tui-package-details.md § Build Log, #522), or "" when the log
// does not say.
func networkPart(log string) string {
	whole, ok := build.NetworkFromLog(log)
	switch {
	case !ok:
		return ""
	case whole:
		return " · network for the whole build"
	}
	return " · network for downloading only"
}

// artifactsHeader is the Artifacts tab's header: the last successful
// build when every artifact came from it; otherwise a ⚠ line, since the
// records disagree, which aur-curator never does itself (#507). "" with
// no artifacts.
func (m PackageDetailModel) artifactsHeader() string {
	if len(m.artifactHistory) == 0 {
		return ""
	}
	if m.artifactBuildErr != nil {
		return theme.ErrorStyle().Render("⚠ Could not read the last successful build: "+
			strings.ReplaceAll(m.artifactBuildErr.Error(), "\n", " ")) + "\n\n"
	}
	b := m.artifactBuild
	var others []string
	for _, a := range m.artifactHistory {
		if (b == nil || a.BuildID != b.ID) && !slices.Contains(others, string(a.BuildID)) {
			others = append(others, string(a.BuildID))
		}
	}
	if len(others) > 0 {
		last := "none recorded"
		if b != nil {
			last = string(b.ID)
		}
		return theme.ErrorStyle().Render(fmt.Sprintf(
			"⚠ These artifacts are from build %s, not the last successful build (%s). "+
				"This should not happen: please file a bug report with this line.",
			strings.Join(others, ", "), last)) + "\n\n"
	}
	return renderBuildHeader(buildIdentity(b, false), m.updateNote(b))
}

// updateNote is updateNote for build b with the snapshot's commits. A
// failed read gives "" (HEAD) or an unknown merge state, so the note
// never guesses (#507).
func (m PackageDetailModel) updateNote(b *domain.Build) string {
	s := m.snap
	mergeKnown := s.Review != nil && s.Review.UpstreamCommit != "" && s.MergeErr == nil
	return updateNote(b.ReviewedCommit, s.Head, s.Review, mergeKnown, s.IsMerged)
}

// refreshContent sets the content pane from the current tab's data.
// It is the only place tab content is assigned, so a data change can
// never leave the pane stale.
func (m *PackageDetailModel) refreshContent() {
	switch m.tab {
	case TabCommits:
		m.contentPane.SetContent(renderCommitsContent(m.diff.Commits))
	case TabBuildLog:
		if m.buildLogLoading {
			m.contentPane.SetContent(theme.SubtleStyle().Render("Loading build log…"))
			return
		}
		m.contentPane.SetContent(renderBuildLogView(m.buildLogContent, m.buildLogNotice, m.buildLogErr, m.buildLogHeader()))
	case TabArtifactHistory:
		m.contentPane.SetContent(renderArtifactsView(m.artifactsLoading, m.artifactHistory, m.artifactErr, m.artifactsHeader(), m.artifactInspections))
	default:
		m.contentPane.SetContent(m.renderSummaryTab())
	}
}

// tabLoadCmd returns the async load a tab needs on entry, or nil.
// showArtifactsTab switches to the Artifacts tab and loads it (#525).
func (m PackageDetailModel) showArtifactsTab() (PackageDetailModel, tea.Cmd) {
	m.tab = TabArtifactHistory
	m.artifactsLoading = true
	m.artifactErr = nil
	m.syncLayout()
	m.refreshContent()
	return m, m.tabLoadCmd()
}

func (m PackageDetailModel) tabLoadCmd() tea.Cmd {
	switch m.tab {
	case TabBuildLog:
		return m.loadBuildLogCmd()
	case TabArtifactHistory:
		return m.loadArtifactHistoryCmd()
	}
	return nil
}

// renderArtifactsView renders the Artifacts tab: a loading indicator, a
// whole-store error, partial-record errors with per-record lines, or the
// normal artifact content under header (#507).
func renderArtifactsView(loading bool, artifacts []domain.Artifact, err error, header string, insp []artifactInspection) string {
	if loading {
		return theme.SubtleStyle().Render("Loading artifacts…")
	}
	if err != nil {
		// Distinguish whole-store failure from partial-record failure.
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			// Partial: some records unreadable (errors.Join always returns
			// this interface, even for a single record).
			unwrapped := joined.Unwrap()
			var b strings.Builder
			if len(unwrapped) == 1 {
				b.WriteString(theme.ErrorStyle().Render("⚠ 1 artifact record could not be read (it may belong to any package):"))
				b.WriteString("\n")
			} else {
				b.WriteString(theme.ErrorStyle().Render(fmt.Sprintf("⚠ %d artifact records could not be read (they may belong to any package):", len(unwrapped))))
				b.WriteString("\n")
			}
			for _, e := range unwrapped {
				b.WriteString(theme.ErrorStyle().Render("  " + strings.ReplaceAll(e.Error(), "\n", " ")))
				b.WriteString("\n")
			}
			b.WriteString("\n")
			if len(artifacts) == 0 {
				b.WriteString(theme.SubtleStyle().Render("No artifacts recorded for this package"))
			} else {
				b.WriteString(renderArtifactHistoryContent(header, artifacts, insp))
			}
			return b.String()
		}
		// Whole-store failure: render only the error.
		msg := err.Error()
		msg = strings.ReplaceAll(msg, "\n", "; ")
		return theme.ErrorStyle().Render("⚠ Could not load artifacts: " + msg)
	}
	if len(artifacts) == 0 {
		return theme.SubtleStyle().Render("No artifacts recorded for this package")
	}
	return renderArtifactHistoryContent(header, artifacts, insp)
}

// renderArtifactHistoryContent renders the artifacts under header, which
// ends in its own blank line (#507).
func renderArtifactHistoryContent(header string, artifacts []domain.Artifact, insp []artifactInspection) string {
	if len(artifacts) == 0 {
		return theme.SubtleStyle().Render("No artifacts recorded for this package")
	}

	var b strings.Builder
	b.WriteString(header)

	for i, art := range artifacts {
		fmt.Fprintf(&b, "  %d. %s (%s) %s\n", i+1, art.Filename, art.Architecture, art.Version)
		// The file's checksum, read with its inspection (#565).
		sum, warning := fileChecksum(art, insp, i)
		if sum != "" {
			fmt.Fprintf(&b, "     Checksum: %s\n", sum)
		}
		if warning != "" {
			b.WriteString("     " + theme.ErrorStyle().Render(warning) + "\n")
		}
		if art.Size > 0 {
			fmt.Fprintf(&b, "     Size: %s\n", formatSize(art.Size))
		}
		// What it installs with special power (#525).
		if i < len(insp) {
			for _, l := range inspectionLines(insp[i], "     ") {
				b.WriteString(l + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// actions lists Package Details' actions in their fixed bar order, with
// availability (tui-package-details.md § Action Bar Convention).
func (m PackageDetailModel) actions() []widgets.Action {
	gitReason := ""
	if m.deps.Git == nil {
		gitReason = reasonNoGit
	}

	av := m.availability()
	lc := newLifecycleActions(av)

	return []widgets.Action{
		availabilityAction("ENTER", "Open Review", av.OpenReview),
		{Key: "^PgDn/^PgUp", Label: "Tabs", Enabled: true},
		{Key: "f", Label: "Fetch", Enabled: m.deps.Git != nil, Reason: gitReason},
		lc.Merge,
		lc.Build,
		lc.Confirm,
		lc.Publish,
		{Key: "v", Label: "View", Enabled: m.contentPane.Content() != "", Reason: reasonNothingToView},
		{Key: "Esc", Label: "Back", Enabled: true},
	}
}

// detailTabLabels are the tab bar's labels, indexed by DetailTab.
var detailTabLabels = [...]string{TabSummary: "Summary", TabCommits: "Commits", TabBuildLog: "Build Log", TabArtifactHistory: "Artifacts"}

// renderActionBar renders the compact bar, or the full help while it is
// open. Its height is measured by contentHeight via fixedPartsBelowContent.
func (m PackageDetailModel) renderActionBar() string {
	if m.helpOpen {
		return "\n" + widgets.RenderActionHelp(withScrollActions(m.actions()), max(m.width-8, 40))
	}
	return "\n" + widgets.RenderActionBar(m.actions())
}

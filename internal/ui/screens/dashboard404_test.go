package screens

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/widgets"
)

// #404 — the Dashboard shows its rows, counts its cards and enables its
// actions from the snapshots the App loads.

// snapInState is a snapshot of pkg whose reads all succeed and whose
// state is lc.
func snapInState(pkg domain.PackageName, lc lifecycle.State) pkgstate.Snapshot {
	s := pkgstate.Snapshot{Pkg: pkg, Head: "A"}
	review := func(st domain.ReviewStatus) *domain.Review {
		return &domain.Review{Status: st, UpstreamCommit: "u", FindingsStatus: domain.FindingsRun}
	}
	built := func(confirmed, published bool) *domain.Build {
		return &domain.Build{ID: "b1", Status: domain.BuildSuccess, ReviewedCommit: "A", Confirmed: confirmed, Published: published}
	}
	switch lc {
	case lifecycle.ReviewPending:
		s.Review = review(domain.ReviewPending)
	case lifecycle.Rejected:
		s.Review = review(domain.ReviewRejected)
	case lifecycle.Approved:
		s.Review = review(domain.ReviewApproved)
	case lifecycle.Merged:
		s.Review, s.IsMerged = review(domain.ReviewApproved), true
	case lifecycle.Built:
		s.Review, s.IsMerged, s.LastSuccess = review(domain.ReviewApproved), true, built(false, false)
	case lifecycle.Confirmed:
		s.Review, s.IsMerged, s.LastSuccess = review(domain.ReviewApproved), true, built(true, false)
	case lifecycle.Published:
		s.Review, s.IsMerged, s.LastSuccess = review(domain.ReviewApproved), true, built(true, true)
	}
	return s
}

// loadSnaps lists the snapshots' packages on m, then delivers the
// snapshots, as the App does.
func loadSnaps(m DashboardModel, snaps ...pkgstate.Snapshot) DashboardModel {
	pkgs := make([]domain.PackageName, len(snaps))
	for i, s := range snaps {
		pkgs[i] = s.Pkg
	}
	m, _ = m.Update(PackagesLoadedMsg{Packages: pkgs})
	for _, s := range snaps {
		m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: s.Pkg, Snapshot: s})
	}
	return m
}

// dashboard404 is a sized Dashboard showing snaps.
func dashboard404(t *testing.T, snaps ...pkgstate.Snapshot) DashboardModel {
	t.Helper()
	m := NewDashboardModel(deps.Dependencies{Policy: testPolicyEngine(t), Git: &mockGitProvider{}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	return loadSnaps(m, snaps...)
}

// rowLine returns the rendered list line for pkg.
func rowLine(t *testing.T, m DashboardModel, pkg domain.PackageName) string {
	t.Helper()
	for _, l := range strings.Split(ansi.Strip(m.pkgList.Render()), "\n") {
		if strings.Contains(l, string(pkg)) {
			return l
		}
	}
	t.Fatalf("no row for %s in\n%s", pkg, ansi.Strip(m.pkgList.Render()))
	return ""
}

// wantedPkgs returns the packages cmd asks the App to load.
func wantedPkgs(cmd tea.Cmd) []domain.PackageName {
	var out []domain.PackageName
	for _, msg := range flatten(cmd) {
		if w, ok := msg.(msgs.SnapshotWantedMsg); ok {
			out = append(out, w.Pkg)
		}
	}
	return out
}

func TestDashboardAsksForEverySnapshot404(t *testing.T) {
	m := NewDashboardModel(deps.Dependencies{})
	m, cmd := m.Update(PackagesLoadedMsg{Packages: []domain.PackageName{"yay", "paru"}})
	got := wantedPkgs(cmd)
	if len(got) != 2 || got[0] != "yay" || got[1] != "paru" {
		t.Fatalf("wanted = %v, want [yay paru]", got)
	}
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: snapInState("yay", lifecycle.Approved)})
	if m.allData {
		t.Fatal("rows shown with paru's snapshot still to come")
	}
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "paru", Snapshot: snapInState("paru", lifecycle.Merged)})
	if !m.allData {
		t.Fatal("rows not shown with every snapshot in")
	}
}

// TestDashboardIgnoresUnlistedSnapshot404: a snapshot for a package not
// listed (left by a Refresh, say) changes nothing.
func TestDashboardIgnoresUnlistedSnapshot404(t *testing.T) {
	m := dashboard404(t, snapInState("yay", lifecycle.Approved))
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "gone", Snapshot: snapInState("gone", lifecycle.Built)})
	if _, ok := m.snaps["gone"]; ok {
		t.Error("an unlisted package's snapshot was kept")
	}
}

// TestDashboardRefreshForgetsRemoved404: a package gone from the list
// loses its snapshot.
func TestDashboardRefreshForgetsRemoved404(t *testing.T) {
	m := dashboard404(t, snapInState("yay", lifecycle.Approved), snapInState("paru", lifecycle.Merged))
	m, _ = m.Update(PackagesLoadedMsg{Packages: []domain.PackageName{"yay"}})
	if _, ok := m.snaps["paru"]; ok {
		t.Error("paru's snapshot kept after it left the list")
	}
	if !m.allData {
		t.Error("rows hidden after a Refresh with every listed snapshot in")
	}
}

// TestDashboardReloadsAfterEveryResult404: any result for a listed
// package, and a decision on it, asks for its snapshot; a result for an
// unlisted package asks for nothing.
func TestDashboardReloadsAfterEveryResult404(t *testing.T) {
	results := map[string]func(domain.PackageName) tea.Msg{
		"completed": func(p domain.PackageName) tea.Msg { return msgs.OperationCompletedMsg{OpID: string(p)} },
		"failed": func(p domain.PackageName) tea.Msg {
			return msgs.OperationFailedMsg{OpID: string(p), Kind: "build", Err: errors.New("x")}
		},
		"cancelled": func(p domain.PackageName) tea.Msg { return msgs.OperationCancelledMsg{OpID: string(p)} },
		"decision":  func(p domain.PackageName) tea.Msg { return msgs.DecisionSavedMsg{Pkg: p, Event: "approve"} },
	}
	for name, mk := range results {
		t.Run(name, func(t *testing.T) {
			m := dashboard404(t, snapInState("yay", lifecycle.Approved))
			_, cmd := m.Update(mk("yay"))
			if got := wantedPkgs(cmd); len(got) != 1 || got[0] != "yay" {
				t.Errorf("wanted = %v, want [yay]", got)
			}
			_, cmd = m.Update(mk("other"))
			if got := wantedPkgs(cmd); len(got) != 0 {
				t.Errorf("a result for an unlisted package asked for %v", got)
			}
		})
	}
}

// TestDashboardRowFromSnapshot404: a snapshot replaces the row whole.
func TestDashboardRowFromSnapshot404(t *testing.T) {
	high := snapInState("yay", lifecycle.Approved)
	high.Review.Findings = []domain.Finding{{Category: "shell_exec"}}
	high.Review.RiskAssessment = &domain.RiskAssessment{HighestSeverity: domain.SeverityHigh}
	m := dashboard404(t, high)
	if e := m.entry("yay"); e.Risk != "HIGH" || e.Lifecycle != lifecycle.Approved {
		t.Fatalf("row = %+v", e)
	}

	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay"}})
	if e := m.entry("yay"); e.Risk != "No review" || e.Lifecycle != lifecycle.NotReviewed {
		t.Fatalf("row after a snapshot with no review = %+v", e)
	}

	// The state follows HEAD: a last success at another commit is Merged.
	moved := snapInState("yay", lifecycle.Published)
	moved.Head = "B"
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: moved})
	if got := m.cardRow("yay").State; got != lifecycle.Merged {
		t.Errorf("HEAD moved past the last success: %s, want %s", got, lifecycle.Merged)
	}
}

// TestDashboardUnknownRow404: a failed read the state depends on shows
// "⚠ unknown" and no versions, "—" in Next, all four lifecycle actions
// unavailable; Fetch, Refresh and Open stay. The row counts in Packages
// only.
func TestDashboardUnknownRow404(t *testing.T) {
	s := snapInState("yay", lifecycle.Approved)
	s.MergeErr = errors.New("git: index.lock")
	s.Versions = pkgstate.Versions{Base: "1.0-1", Reviewed: "1.1-1"}
	m := dashboard404(t, s)

	line := rowLine(t, m, "yay")
	if !strings.Contains(line, "⚠ unknown") || strings.Contains(line, "1.1-1") {
		t.Errorf("row %q, want ⚠ unknown and no versions", line)
	}
	if e := m.entry("yay"); e.NextAction != "—" {
		t.Errorf("Next = %q, want —", e.NextAction)
	}
	for _, k := range []string{"m", "b", "c", "p"} {
		if a := actionByKey(t, m.actions(), k); a.Enabled || a.Reason != reasonStateUnknown {
			t.Errorf("%s = %+v, want unavailable, %q", k, a, reasonStateUnknown)
		}
	}
	for _, k := range []string{"f", "r", "ENTER"} {
		if !actionByKey(t, m.actions(), k).Enabled {
			t.Errorf("%s unavailable on an unknown row", k)
		}
	}
	for id, card := range m.summary {
		want := 0
		if id == CardPackages {
			want = 1
		}
		if card.Count != want {
			t.Errorf("card %s counts %d, want %d", id, card.Count, want)
		}
	}
}

// TestDashboardWarningMark404: any failed read marks the row, whether or
// not the state depends on it, and the package is named for the status
// bar; a row whose reads succeeded has no mark.
func TestDashboardWarningMark404(t *testing.T) {
	pending := snapInState("yay", lifecycle.ReviewPending)
	pending.HeadErr = errors.New("not a git repository")
	clean := snapInState("paru", lifecycle.ReviewPending)
	m := dashboard404(t, pending, clean)

	if line := rowLine(t, m, "yay"); !strings.Contains(line, "⚠ Review Pending") {
		t.Errorf("yay row %q, want ⚠ Review Pending", line)
	}
	if line := rowLine(t, m, "paru"); strings.Contains(line, "⚠") {
		t.Errorf("paru row %q has a mark with no failed read", line)
	}
	if got := m.FailedReads(); len(got) != 1 || got[0] != "yay" {
		t.Errorf("FailedReads = %v, want [yay]", got)
	}
	if !actionByKey(t, m.actions(), "ENTER").Enabled {
		t.Error("Open unavailable")
	}
}

// TestDashboardFailedCountsNotShownAsValues404: a failed count is not
// shown as a value: Behind blank, Local "? local", the Fetched card not
// counting it.
func TestDashboardFailedCountsNotShownAsValues404(t *testing.T) {
	s := snapInState("yay", lifecycle.ReviewPending)
	s.CommitsBehind, s.CommitsBehindErr = 3, errors.New("x")
	s.LocalCommits, s.LocalCommitsErr = 2, errors.New("x")
	m := dashboard404(t, s)
	e := m.entry("yay")
	if e.Updates != 0 || !e.LocalCommitsUnknown {
		t.Errorf("row = %+v, want Updates 0 and LocalCommitsUnknown", e)
	}
	if n := m.summary[CardFetched].Count; n != 0 {
		t.Errorf("Fetched counts %d with commits behind unreadable", n)
	}

	// The latest attempt unreadable: not counted as Failed.
	b := snapInState("yay", lifecycle.Merged)
	b.Latest, b.LatestErr = &domain.Build{Status: domain.BuildFailed}, errors.New("x")
	if n := dashboard404(t, b).summary[CardFailed].Count; n != 0 {
		t.Errorf("Failed counts %d with the latest attempt unreadable", n)
	}
}

// TestDashboardKeysFollowAvailability404: each lifecycle key acts exactly
// when its bar entry is enabled, in every state and unknown.
func TestDashboardKeysFollowAvailability404(t *testing.T) {
	unknown := snapInState("yay", lifecycle.Approved)
	unknown.MergeErr = errors.New("x")
	snaps := []pkgstate.Snapshot{unknown}
	for _, lc := range []lifecycle.State{lifecycle.NotReviewed, lifecycle.ReviewPending, lifecycle.Rejected, lifecycle.Approved, lifecycle.Merged, lifecycle.Built, lifecycle.Confirmed, lifecycle.Published} {
		snaps = append(snaps, snapInState("yay", lc))
	}
	for _, s := range snaps {
		for _, k := range []string{"m", "b", "c", "p"} {
			m := dashboard404(t, s)
			want := actionByKey(t, m.actions(), k).Enabled
			m, cmd := m.Update(runeKey(k))
			if got := cmd != nil || m.gate.ModalOpen() || m.confirmGate.ModalOpen(); got != want {
				t.Errorf("%s, %s: key acted = %v, bar enabled = %v", stateText(pkgstate.Actions(s)), k, got, want)
			}
		}
	}
}

// TestDashboardMatchesPackageDetails404: for the same snapshot, the
// Dashboard and Package Details enable the same lifecycle actions, with
// the same reasons.
func TestDashboardMatchesPackageDetails404(t *testing.T) {
	unknown := snapInState("yay", lifecycle.Merged)
	unknown.HeadErr = errors.New("x")
	snaps := []pkgstate.Snapshot{unknown}
	for _, lc := range []lifecycle.State{lifecycle.NotReviewed, lifecycle.ReviewPending, lifecycle.Rejected, lifecycle.Approved, lifecycle.Merged, lifecycle.Built, lifecycle.Confirmed, lifecycle.Published} {
		snaps = append(snaps, snapInState("yay", lc))
	}
	for _, s := range snaps {
		d := dashboard404(t, s)
		p := detail404(s)
		for _, k := range []string{"m", "b", "c", "p"} {
			da, pa := actionByKey(t, d.actions(), k), actionByKey(t, p.actions(), k)
			if da != pa {
				t.Errorf("%s, %s: Dashboard %+v, Package Details %+v", stateText(pkgstate.Actions(s)), k, da, pa)
			}
		}
	}
}

// TestAURCardCounts404: the AUR card counts the packages the AUR check
// found stale. Its predicate used to read the constructor's copy of the
// staleness map, which the check replaced on another copy: it always
// counted 0.
func TestAURCardCounts404(t *testing.T) {
	m := dashboard404(t, snapInState("yay", lifecycle.Published), snapInState("paru", lifecycle.Published))
	m, _ = m.Update(msgs.AURUpdateMsg{Pairs: []aurinfo.VersionPair{
		{Pkg: "yay", AURStale: true, AURVersion: "2-1", LocalVersion: "1-1"},
		{Pkg: "paru", AURVersion: "1-1", LocalVersion: "1-1"},
	}})
	if n := m.summary[CardAUR].Count; n != 1 {
		t.Errorf("AUR card counts %d, want 1", n)
	}
	m.cardSel = 1
	m.applyCardFilter()
	m.buildEntries(t.Context(), "test")
	if got := m.pkgList.VisibleEntries(); len(got) != 1 || got[0].Name != "yay" {
		t.Errorf("AUR filter shows %v, want yay", got)
	}
}

// TestDashboardUnreadCellsShowUnknown404: a column whose read failed shows
// "?", never a value: Risk without the review, Published without the last
// success, or without HEAD for a published build.
func TestDashboardUnreadCellsShowUnknown404(t *testing.T) {
	boom := errors.New("x")
	noReview := pkgstate.Snapshot{Pkg: "yay", ReviewErr: boom}
	noLast := snapInState("yay", lifecycle.ReviewPending)
	noLast.LastSuccessErr = boom
	noHead := snapInState("yay", lifecycle.Published)
	noHead.Head, noHead.HeadErr = "", boom
	builtNoHead := snapInState("yay", lifecycle.Built)
	builtNoHead.Head, builtNoHead.HeadErr = "", boom

	if e := entryOf(t, noReview); e.Risk != "?" {
		t.Errorf("review unreadable: Risk %q, want ?", e.Risk)
	}
	if e := entryOf(t, noLast); e.ConfirmedPublished != "?" {
		t.Errorf("last success unreadable: Published %q, want ?", e.ConfirmedPublished)
	}
	if e := entryOf(t, noHead); e.ConfirmedPublished != "?" {
		t.Errorf("HEAD unreadable, published: Published %q, want ?", e.ConfirmedPublished)
	}
	if e := entryOf(t, builtNoHead); e.ConfirmedPublished != "No" {
		t.Errorf("HEAD unreadable, not published: Published %q, want No", e.ConfirmedPublished)
	}
}

// entryOf is the Dashboard's row for the snapshot's package.
func entryOf(t *testing.T, s pkgstate.Snapshot) widgets.LifecycleEntry {
	t.Helper()
	m := dashboard404(t, s)
	return m.entry(s.Pkg)
}

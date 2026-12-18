package screens

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #404 — Package Details shows its package, and enables its actions, from
// the snapshot the App loads.

// detail404 is a loaded Package Details for yay showing snapshot s.
func detail404(s pkgstate.Snapshot) PackageDetailModel {
	m := NewPackageDetailModel(deps.Dependencies{Git: fakeGitProvider{}})
	m, _ = m.Update(PackageSelectedMsg{Pkg: "yay"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	m, _ = m.Update(detailLoadedMsg{pkg: "yay"})
	s.Pkg = "yay"
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: s})
	return m
}

// wantsSnapshot reports whether cmd, or a command it batches, asks for
// pkg's snapshot.
func wantsSnapshot(cmd tea.Cmd, pkg domain.PackageName) bool {
	for _, msg := range flatten(cmd) {
		if w, ok := msg.(msgs.SnapshotWantedMsg); ok && w.Pkg == pkg {
			return true
		}
	}
	return false
}

func TestDetailArrivalAsksForSnapshot404(t *testing.T) {
	m := NewPackageDetailModel(deps.Dependencies{Git: fakeGitProvider{}})
	m, cmd := m.Update(PackageSelectedMsg{Pkg: "yay"})
	if !wantsSnapshot(cmd, "yay") {
		t.Fatal("arrival did not ask the App for yay's snapshot")
	}
	if !m.loading {
		t.Fatal("not loading on arrival")
	}

	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay"}})
	if !m.loading {
		t.Fatal("loaded with the screen's own reads still to come")
	}
	m, _ = m.Update(detailLoadedMsg{pkg: "yay"})
	if m.loading {
		t.Fatal("still loading with both in")
	}
}

// TestDetailIgnoresOtherPackage404: a snapshot or read for a package the
// screen no longer shows changes nothing.
func TestDetailIgnoresOtherPackage404(t *testing.T) {
	m := detail404(pkgstate.Snapshot{Head: "mine"})
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "paru", Snapshot: pkgstate.Snapshot{Pkg: "paru", Head: "theirs"}})
	m, _ = m.Update(detailLoadedMsg{pkg: "paru", err: errors.New("paru's diff")})
	if m.snap.Head != "mine" || m.err != nil {
		t.Errorf("head %q err %v after paru's results", m.snap.Head, m.err)
	}
}

// TestDetailUnknownState404: a failed read the state depends on shows
// unknown in the header, a warning row, and the four lifecycle actions
// unavailable; Fetch, tabs and Back stay.
func TestDetailUnknownState404(t *testing.T) {
	boom := errors.New("git: index.lock")
	approved := &domain.Review{Status: domain.ReviewApproved, UpstreamCommit: "u"}
	tests := []struct {
		name string
		s    pkgstate.Snapshot
		row  string
	}{
		{"merge check", pkgstate.Snapshot{Review: approved, MergeErr: boom}, "Could not check merge state: git: index.lock"},
		{"master HEAD", pkgstate.Snapshot{Review: approved, IsMerged: true, HeadErr: boom}, "Could not check local HEAD: git: index.lock"},
		{"last success", pkgstate.Snapshot{Review: approved, IsMerged: true, Head: "h", LastSuccessErr: boom}, "Could not check the last build: git: index.lock"},
		{"review", pkgstate.Snapshot{ReviewErr: boom}, "Could not read the review: git: index.lock"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := detail404(tt.s)
			view := m.View()
			if m.err != nil {
				t.Fatalf("the screen failed: %v", m.err)
			}
			if !strings.Contains(view, "Lifecycle: unknown") {
				t.Errorf("header does not say unknown:\n%s", view)
			}
			if !strings.Contains(view, "⚠ "+tt.row) {
				t.Errorf("no warning row %q:\n%s", tt.row, view)
			}
			for _, k := range []string{"m", "b", "c", "p"} {
				a := actionByKey(t, m.actions(), k)
				if a.Enabled || a.Reason != reasonStateUnknown {
					t.Errorf("%s = %+v, want unavailable, %q", k, a, reasonStateUnknown)
				}
			}
			if !actionByKey(t, m.actions(), "f").Enabled {
				t.Error("Fetch unavailable with the state unknown")
			}
		})
	}
}

// TestDetailReviewUnreadable404: with the review unreadable, Summary says
// so, not "No review", and Enter does nothing.
func TestDetailReviewUnreadable404(t *testing.T) {
	m := detail404(pkgstate.Snapshot{ReviewErr: errors.New("permission denied")})
	if !strings.Contains(m.contentPane.Content(), "Could not read the review") || strings.Contains(m.contentPane.Content(), "No review") {
		t.Errorf("Summary:\n%s", m.contentPane.Content())
	}
	if a := actionByKey(t, m.actions(), "ENTER"); a.Enabled {
		t.Errorf("Open Review = %+v, want unavailable", a)
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Errorf("Enter returned %T", cmd())
	}
}

// TestDetailBuildStoreFailures404: a failed build-store read is a warning
// row, never "no build" (the two reads that were dropped silently).
func TestDetailBuildStoreFailures404(t *testing.T) {
	boom := errors.New("read build.json: permission denied")
	m := detail404(pkgstate.Snapshot{
		Review:         &domain.Review{Status: domain.ReviewPending},
		LatestErr:      boom,
		LastSuccessErr: boom,
	})
	view := m.View()
	for _, row := range []string{
		"⚠ Could not check the last build: read build.json: permission denied",
		"⚠ Could not check the latest build: read build.json: permission denied",
	} {
		if !strings.Contains(view, row) {
			t.Errorf("no row %q:\n%s", row, view)
		}
	}
	if strings.Contains(m.contentPane.Content(), "No builds recorded") {
		t.Errorf("Summary says no builds:\n%s", m.contentPane.Content())
	}
	if !strings.Contains(m.contentPane.Content(), "Could not read the latest build") {
		t.Errorf("Summary does not say the latest build could not be read:\n%s", m.contentPane.Content())
	}
	if strings.Contains(view, "Lifecycle: unknown") {
		t.Error("a Pending package shows unknown for a build read it does not use")
	}
}

// TestDetailWarningRows404: the snapshot's failed reads, in read order,
// then the local-commits notice; a failed version read has no row.
func TestDetailWarningRows404(t *testing.T) {
	boom := errors.New("x")
	m := detail404(pkgstate.Snapshot{
		Review:           &domain.Review{Status: domain.ReviewPending},
		HeadErr:          boom,
		VersionsErr:      boom,
		CommitsBehindErr: boom,
		LocalCommits:     2,
	})
	want := []string{
		"Could not check local HEAD: x",
		"Could not check commits behind: x",
		"2 local commit(s) not on upstream",
	}
	var got []string
	for _, w := range m.warnings() {
		got = append(got, w.text)
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("warnings = %q, want %q", got, want)
	}
	if !strings.Contains(m.renderStatsRow(), "Commits Behind: —") {
		t.Errorf("stats row %q, want Commits Behind: —", m.renderStatsRow())
	}
}

// TestDetailReloadsAfterEveryResult404: any result for the package, and a
// decision on it, asks for its snapshot again; a failed result keeps its
// banner, a cancelled build its notice.
func TestDetailReloadsAfterEveryResult404(t *testing.T) {
	results := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "yay"},
		"failed":    msgs.OperationFailedMsg{OpID: "yay", Kind: "build", Err: errors.New("makepkg exited 4")},
		"cancelled": msgs.OperationCancelledMsg{OpID: "yay"},
		"decision":  msgs.DecisionSavedMsg{Pkg: "yay", Event: "approve"},
	}
	for name, res := range results {
		t.Run(name, func(t *testing.T) {
			m := detail404(pkgstate.Snapshot{Review: &domain.Review{Status: domain.ReviewPending}})
			if name == "cancelled" {
				m.buildRequestedAt = m.buildRequestedAt.Add(1)
			}
			m, cmd := m.Update(res)
			if !wantsSnapshot(cmd, "yay") {
				t.Fatal("no snapshot asked for")
			}
			m, _ = m.Update(detailLoadedMsg{pkg: "yay"})
			m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay"}})
			switch name {
			case "failed":
				if !strings.Contains(m.View(), "⚠ Build failed: makepkg exited 4") {
					t.Errorf("banner gone after the reload:\n%s", m.View())
				}
			case "cancelled":
				if m.buildLogNotice != "Build cancelled" {
					t.Errorf("notice = %q after the reload", m.buildLogNotice)
				}
			}
		})
	}

	others := map[string]tea.Msg{
		"completed": msgs.OperationCompletedMsg{OpID: "paru"},
		"failed":    msgs.OperationFailedMsg{OpID: "paru", Kind: "build", Err: errors.New("x")},
		"cancelled": msgs.OperationCancelledMsg{OpID: "paru"},
		"decision":  msgs.DecisionSavedMsg{Pkg: "paru", Event: "approve"},
	}
	for name, res := range others {
		t.Run("other package "+name, func(t *testing.T) {
			m := detail404(pkgstate.Snapshot{})
			if _, cmd := m.Update(res); wantsSnapshot(cmd, "yay") || wantsSnapshot(cmd, "paru") {
				t.Error("a result for another package asked for a snapshot")
			}
		})
	}
}

// TestDetailKeysFollowAvailability404: each lifecycle key acts exactly
// when its action bar entry is enabled.
func TestDetailKeysFollowAvailability404(t *testing.T) {
	approved := &domain.Review{Status: domain.ReviewApproved, UpstreamCommit: "u"}
	built := &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: "h"}
	confirmed := &domain.Build{Status: domain.BuildSuccess, ReviewedCommit: "h", Confirmed: true}
	snaps := map[string]pkgstate.Snapshot{
		"approved":  {Review: approved, Head: "h"},
		"merged":    {Review: approved, IsMerged: true, Head: "h"},
		"built":     {Review: approved, IsMerged: true, Head: "h", LastSuccess: built},
		"confirmed": {Review: approved, IsMerged: true, Head: "h", LastSuccess: confirmed},
		"unknown":   {Review: approved, MergeErr: errors.New("x")},
	}
	for name, s := range snaps {
		// m and p send their request; b and c start their confirmation
		// flow, which opens its modal or starts its check.
		for _, k := range []string{"m", "b", "c", "p"} {
			m := detail404(s)
			want := actionByKey(t, m.actions(), k).Enabled
			m, cmd := m.Update(runeKey(k))
			if got := cmd != nil || m.gate.ModalOpen() || m.confirmGate.ModalOpen(); got != want {
				t.Errorf("%s, %s: key acted = %v, bar enabled = %v", name, k, got, want)
			}
		}
	}
}

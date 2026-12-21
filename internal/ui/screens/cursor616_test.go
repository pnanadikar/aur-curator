package screens

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #616 — the Dashboard's cursor stays on its package through a resize (an
// operation starting or ending changes the operations panel's height), the
// help toggle and a snapshot reload, including on a page after the first.

// Twenty packages in a short terminal give three pages.
const (
	cursor616Height   = 17
	cursor616Packages = 20
)

// dashboard616 is a sized Dashboard with enough packages for three pages,
// and the cursor moved down downs rows.
func dashboard616(t *testing.T, downs int) DashboardModel {
	t.Helper()
	snaps := make([]pkgstate.Snapshot, cursor616Packages)
	for i := range snaps {
		snaps[i] = snapInState(domain.PackageName(fmt.Sprintf("pkg-%02d", i)), lifecycle.ReviewPending)
	}
	m := NewDashboardModel(deps.Dependencies{Policy: testPolicyEngine(t), Git: &mockGitProvider{}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: cursor616Height})
	m = loadSnaps(m, snaps...)
	if m.TooSmall() {
		t.Fatalf("precondition: height %d is too small", cursor616Height)
	}
	if m.pkgList.TotalPages() < 3 {
		t.Fatalf("precondition: %d pages, want at least 3 (page size %d, allData %v, %d packages, %d visible)", m.pkgList.TotalPages(), m.pkgList.PageSize(), m.allData, len(m.packages), len(m.pkgList.VisibleEntries()))
	}
	for range downs {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	return m
}

func selected616(t *testing.T, m DashboardModel) domain.PackageName {
	t.Helper()
	e, ok := m.selectedEntry()
	if !ok {
		t.Fatal("no row selected")
	}
	return e.Name
}

func TestDashboardCursor616(t *testing.T) {
	steps := []struct {
		name string
		do   func(DashboardModel) DashboardModel
	}{
		{"resize smaller", func(m DashboardModel) DashboardModel {
			m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: cursor616Height - 1})
			return m
		}},
		{"resize back", func(m DashboardModel) DashboardModel {
			m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: cursor616Height})
			return m
		}},
		{"help toggle", func(m DashboardModel) DashboardModel {
			m, _ = m.Update(helpKeyMsg())
			m, _ = m.Update(helpKeyMsg())
			return m
		}},
		{"snapshot reload", func(m DashboardModel) DashboardModel {
			m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "pkg-00", Snapshot: snapInState("pkg-00", lifecycle.Approved)})
			return m
		}},
	}
	for _, where := range []struct {
		name  string
		downs int
	}{
		{"first page", 2},
		{"later page", -1}, // set below: one row into the third page
	} {
		for _, st := range steps {
			t.Run(where.name+"/"+st.name, func(t *testing.T) {
				downs := where.downs
				if downs < 0 {
					probe := dashboard616(t, 0)
					downs = 2*probe.pkgList.PageSize() + 1
				}
				m := dashboard616(t, downs)
				want := selected616(t, m)
				if downs > 0 && want == "pkg-00" {
					t.Fatal("precondition: cursor did not move")
				}
				m = st.do(m)
				if got := selected616(t, m); got != want {
					t.Errorf("selected %s, want %s", got, want)
				}
			})
		}
	}
}

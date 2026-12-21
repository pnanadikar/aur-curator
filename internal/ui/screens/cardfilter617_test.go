package screens

import (
	"fmt"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
	"github.com/pramod/aur-curator/internal/pkgstate"
)

// #617 — a card lists every package it matches, not only those among the
// first 20 (the page size of a list before the Dashboard sets its own).

const cardFilter617Packages = 25

// dashboard617 is a sized Dashboard with cardFilter617Packages packages:
// even ones Review Pending, odd ones Approved.
func dashboard617(t *testing.T) DashboardModel {
	t.Helper()
	snaps := make([]pkgstate.Snapshot, cardFilter617Packages)
	for i := range snaps {
		lc := lifecycle.ReviewPending
		if i%2 == 1 {
			lc = lifecycle.Approved
		}
		snaps[i] = snapInState(domain.PackageName(fmt.Sprintf("pkg-%02d", i)), lc)
	}
	m := NewDashboardModel(deps.Dependencies{Policy: testPolicyEngine(t), Git: &mockGitProvider{}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	return loadSnaps(m, snaps...)
}

// listed617 returns every row of the list, page by page.
func listed617(m DashboardModel) []domain.PackageName {
	l := m.pkgList
	for range l.TotalPages() { // back to the first page
		l.PrevPage()
	}
	var names []domain.PackageName
	for p := 0; p < l.TotalPages(); p++ {
		for _, e := range l.VisibleEntries() {
			names = append(names, e.Name)
		}
		l.NextPage()
	}
	return names
}

func TestCardFilter617(t *testing.T) {
	var all, pending []domain.PackageName
	for i := range cardFilter617Packages {
		name := domain.PackageName(fmt.Sprintf("pkg-%02d", i))
		all = append(all, name)
		if i%2 == 0 {
			pending = append(pending, name)
		}
	}

	m := dashboard617(t)
	if m.pkgList.TotalPages() < 2 {
		t.Fatalf("precondition: %d page, want several", m.pkgList.TotalPages())
	}
	if got := listed617(m); !slices.Equal(got, all) {
		t.Errorf("Packages card lists %d packages %v, want all %d", len(got), got, len(all))
	}

	// To review is the fourth card.
	for range 3 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	}
	if m.cardID != CardToReview {
		t.Fatalf("precondition: card %q, want %q", m.cardID, CardToReview)
	}
	if got := listed617(m); !slices.Equal(got, pending) {
		t.Errorf("To review card lists %v, want %v", got, pending)
	}
}

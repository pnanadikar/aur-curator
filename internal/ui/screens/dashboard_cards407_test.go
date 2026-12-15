package screens

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
)

// TestCardKeysCycle407: ^PgDn steps to the next card and wraps from the
// last to the first; ^PgUp steps back and wraps from the first to the
// last. Every card is visited once per round, and each selection applies
// that card's filter. Before #407 the keys looped past cards with no
// predicate ("stubs"); none has ever existed.
func TestCardKeysCycle407(t *testing.T) {
	t.Parallel()

	engine := build.NewEngine(&mockBuilder{}, &mockBuildStore{records: map[domain.PackageName]*domain.Build{}},
		&mockArtStore{}, &mockGitProvider{}, nil)
	m := NewDashboardModel(deps.Dependencies{BuildEngine: engine})
	ids := cardIDs()
	if m.cardID != ids[0] {
		t.Fatalf("start card = %q, want %q", m.cardID, ids[0])
	}

	check := func(dir string, i int, want CardID) {
		t.Helper()
		if m.cardID != want || m.cardSel != cardIndex(t, want) {
			t.Fatalf("%s press %d: card = %q (index %d), want %q", dir, i, m.cardID, m.cardSel, want)
		}
		if m.cardFilter == nil {
			t.Fatalf("%s press %d: card %q has no filter applied", dir, i, want)
		}
		if got := m.toolbar.Filter(); got != cardFilterText(want) {
			t.Fatalf("%s press %d: toolbar filter = %q, want %q", dir, i, got, cardFilterText(want))
		}
	}

	for i := 1; i <= len(ids); i++ {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown})
		check("^PgDn", i, ids[i%len(ids)])
	}
	for i := 1; i <= len(ids); i++ {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgUp})
		check("^PgUp", i, ids[(len(ids)-i)%len(ids)])
	}
}

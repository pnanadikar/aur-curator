package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// gitKeys650 serves a PKGBUILD naming one key.
type gitKeys650 struct{ fakeGitProviderOps }

const fpr650 = "E0A3EB202F8E57528E13E72FD7574483BB57B18D"

func (*gitKeys650) FileAtCommit(context.Context, domain.PackageName, string, string) (string, error) {
	return "validpgpkeys=(" + fpr650 + ")\n", nil
}

// keyring650 is a keyring the test changes, as an import would.
type keyring650 struct{ state pgpkeys.State }

func (k *keyring650) Lookup(context.Context, string) (pgpkeys.Info, error) {
	return pgpkeys.Info{State: k.state}, nil
}

// Back to a loaded Package Details reads the keys again: a key imported
// meanwhile shows, and an answer lost while another screen was active is
// not waited for (#650).
func TestBackReloadsKeys650(t *testing.T) {
	ring := &keyring650{state: pgpkeys.Missing}
	d := Dependencies{Git: &gitKeys650{}, Keyring: ring}
	m, _ := screens.NewPackageDetailModel(d).Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m, cmd := m.Update(screens.PackageSelectedMsg{Pkg: "foo"})
	for _, msg := range drain590(cmd) {
		if _, ok := msg.(msgs.SnapshotWantedMsg); !ok {
			m, _ = m.Update(msg)
		}
	}
	// The keys' answer never arrives: another screen is active by then.
	m, _ = m.Update(msgs.SnapshotLoadedMsg{Pkg: "foo", Snapshot: pkgstate.Snapshot{
		Pkg: "foo", Review: &domain.Review{Status: domain.ReviewPending, UpstreamCommit: "c1"},
	}})
	if !strings.Contains(m.View(), "Checking your keyring…") {
		t.Fatalf("not checking:\n%s", m.View())
	}

	ring.state = pgpkeys.Present
	a, out := back597(t, m, false)
	for _, msg := range out {
		next, _ := a.Update(msg)
		a = next.(App)
	}
	if v := a.detail.View(); !strings.Contains(v, fpr650+"  in your keyring") {
		t.Errorf("the keys were not read again:\n%s", v)
	}
}

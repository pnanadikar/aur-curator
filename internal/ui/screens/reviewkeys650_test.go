package screens

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Review lists the reviewed commit's keys before the analyzers run, and
// keeps the findings below them.
func TestReviewSigningKeys650(t *testing.T) {
	m, _ := newTestReviewScreen(t)
	m.git = files650()
	m = m.WithKeyring(keyring650{})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m, cmd := m.Update(snap650(review650("reviewed0"), false))
	m, cmd = m.Update(cmd())
	if c := ansi.Strip(m.findingsPane.Content()); !strings.HasPrefix(c, "Signing Keys\nChecking your keyring…\n\nNo findings yet.") {
		t.Errorf("before the answer:\n%s", c)
	}
	m, _ = m.Update(keysAnswer(t, cmd))
	want := "Signing Keys\n" +
		fpr1 + "  in your keyring: Jonathan <jr@jriddell.org>\n" +
		fpr2 + "  not in your keyring\n" +
		"The build needs only the key that signed the sources: see Help\n\n" +
		"No findings yet. Press a to run analyzers."
	if c := ansi.Strip(m.findingsPane.Content()); c != want {
		t.Errorf("got:\n%s\nwant:\n%s", c, want)
	}
	// A missing key blocks nothing.
	if !m.actionsReady() {
		t.Error("Approve is unavailable")
	}
	// A reload reads them again.
	m, cmd = m.Update(snap650(review650("reviewed0"), false))
	_, cmd = m.Update(cmd())
	keysAnswer(t, cmd)
}

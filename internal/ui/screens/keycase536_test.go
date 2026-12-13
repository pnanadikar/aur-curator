package screens

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// Letter keys are shown lowercase and work in either case (#536): every
// single-letter action binding matches both, and its ? text is
// lowercase.
func TestLetterBindingsMatchBothCases536(t *testing.T) {
	d := NewDashboardModel(deps.Dependencies{})
	pd := NewPackageDetailModel(deps.Dependencies{})
	rv := NewReviewScreen("pkg", nil, nil, nil, domain.WorkspaceConfig{})
	bindings := map[string]key.Binding{
		"dashboard fetch":   d.keys.fetchKey,
		"dashboard merge":   d.keys.mergeKey,
		"dashboard build":   d.keys.buildKey,
		"dashboard confirm": d.keys.confirmKey,
		"dashboard publish": d.keys.publishKey,
		"dashboard refresh": d.keys.refreshKey,
		"detail fetch":      pd.keys.fetchKey,
		"detail merge":      pd.keys.mergeKey,
		"detail build":      pd.keys.buildKey,
		"detail confirm":    pd.keys.confirmKey,
		"detail publish":    pd.keys.publishKey,
		"detail view":       pd.keys.viewKey,
		"review run":        rv.analyzeKey,
		"review diff":       rv.difftoolKey,
		"review view":       rv.viewKey,
	}
	for name, b := range bindings {
		help := b.Help().Key
		if len(help) != 1 || help != strings.ToLower(help) {
			t.Errorf("%s: ? text %q, want one lowercase letter", name, help)
			continue
		}
		for _, k := range []string{help, strings.ToUpper(help)} {
			if !key.Matches(runeKey(k), b) {
				t.Errorf("%s: %q does not match", name, k)
			}
		}
	}
}

// Every action bar shows its letter keys lowercase (#536).
func TestActionBarLettersLowercase536(t *testing.T) {
	bars := map[string][]string{}
	for _, a := range NewDashboardModel(deps.Dependencies{}).actions() {
		bars["dashboard"] = append(bars["dashboard"], a.Key)
	}
	for _, a := range NewPackageDetailModel(deps.Dependencies{}).actions() {
		bars["detail"] = append(bars["detail"], a.Key)
	}
	for _, a := range NewRepositoryStatusModel(deps.Dependencies{}).actions() {
		bars["repostatus"] = append(bars["repostatus"], a.Key)
	}
	for screen, keys := range bars {
		for _, k := range keys {
			if len(k) == 1 && k != strings.ToLower(k) {
				t.Errorf("%s: action key %q shown in capitals", screen, k)
			}
		}
	}
}

// Q quits wherever q does (#536).
func TestCapitalQQuits536(t *testing.T) {
	d := NewDashboardModel(deps.Dependencies{})
	d.loading = false
	pd := NewPackageDetailModel(deps.Dependencies{})
	pd.pkgName = "pkg"
	pd.loading = false
	screens := map[string]func(tea.Msg) tea.Cmd{
		"dashboard":  func(m tea.Msg) tea.Cmd { _, c := d.Update(m); return c },
		"detail":     func(m tea.Msg) tea.Cmd { _, c := pd.Update(m); return c },
		"repostatus": func(m tea.Msg) tea.Cmd { _, c := NewRepositoryStatusModel(deps.Dependencies{}).Update(m); return c },
		"help":       func(m tea.Msg) tea.Cmd { _, c := NewHelpModel().Update(m); return c },
	}
	for name, update := range screens {
		for _, k := range []string{"q", "Q"} {
			cmd := update(runeKey(k))
			if cmd == nil {
				t.Errorf("%s: %q returned no command", name, k)
				continue
			}
			if _, ok := cmd().(msgs.QuitRequestedMsg); !ok {
				t.Errorf("%s: %q did not request quit", name, k)
			}
		}
	}
}

package screens

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/theme"
)

// #655: the block says when the keys check nothing, and when it cannot
// tell.

const (
	unused655  = "No source is signed: makepkg checks no signature, so these keys do nothing"
	unknown655 = "Cannot tell if a source is signed: see "
)

func colours655(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	if theme.SubtleStyle().Render("x") == theme.CautionStyle().Render("x") {
		t.Fatal("the two looks are the same here")
	}
}

func key655(s pgpkeys.State) pgpkeys.Key {
	return pgpkeys.Key{Text: fpr1, Literal: true, Info: pgpkeys.Info{State: s, Primary: fpr2}}
}

// With nothing signed every state is plain but an entry that is not a
// fingerprint; when signed or unknown the looks are as before.
func TestKeyLooks655(t *testing.T) {
	colours655(t)
	plain, amber := theme.SubtleStyle(), theme.CautionStyle()
	for _, tc := range []struct {
		name, text string
		key        pgpkeys.Key
		stays      bool // amber with nothing signed too
	}{
		{"missing", "not in your keyring", key655(pgpkeys.Missing), false},
		{"expired", "in your keyring, expired", key655(pgpkeys.Expired), false},
		{"revoked", "in your keyring, revoked", key655(pgpkeys.Revoked), false},
		{"subkey", "a subkey of " + fpr2 + ": makepkg will refuse it", key655(pgpkeys.Subkey), false},
		{"not a fingerprint", "not a fingerprint: only the build can check it", pgpkeys.Key{Text: "$_k"}, true},
	} {
		for _, r := range []pgpkeys.Report{{}, {SigningUnknown: true}, {NothingSigned: true}} {
			r.Keys = []pgpkeys.Key{tc.key}
			want := amber
			if r.NothingSigned && !tc.stays {
				want = plain
			}
			line, _, _ := strings.Cut((signingKeys{report: &r}).render("Help"), "\n")
			if !strings.HasSuffix(line, want.Render(tc.text)) {
				t.Errorf("%s, nothing signed %v, unknown %v: %q", tc.name, r.NothingSigned, r.SigningUnknown, line)
			}
		}
	}
}

// The lines after the keys.
func TestSigningLines655(t *testing.T) {
	const check = "Check who a key belongs to before importing it: see Help"
	const only = "The build needs only the key that signed the sources: see Help"
	present, missing := key655(pgpkeys.Present), key655(pgpkeys.Missing)
	broken := &pgpkeys.KeyringError{Detail: "boom", Err: errors.New("exit status 2")}
	for _, tc := range []struct {
		name string
		r    pgpkeys.Report
		want []string
	}{
		{"signed, key present", pgpkeys.Report{Keys: []pgpkeys.Key{present}}, nil},
		{"unsigned, key present", pgpkeys.Report{NothingSigned: true, Keys: []pgpkeys.Key{present}}, []string{unused655}},
		{"unsigned, key missing", pgpkeys.Report{NothingSigned: true, Keys: []pgpkeys.Key{missing}}, []string{unused655}},
		{"unsigned, one of each", pgpkeys.Report{NothingSigned: true, Keys: []pgpkeys.Key{missing, present}}, []string{unused655}},
		{"unsigned, keyring not read", pgpkeys.Report{NothingSigned: true, Keys: []pgpkeys.Key{{Text: fpr1, Literal: true}}, KeyringErr: broken}, []string{"⚠ Could not read your keyring: boom", unused655}},
		{"unsigned, keys not read", pgpkeys.Report{NothingSigned: true, Unreadable: []int{7}}, []string{unused655}},
		{"unknown, key present", pgpkeys.Report{SigningUnknown: true, Keys: []pgpkeys.Key{present}}, []string{unknown655 + "Help"}},
		{"unknown, key missing", pgpkeys.Report{SigningUnknown: true, Keys: []pgpkeys.Key{missing}}, []string{check, unknown655 + "Help"}},
		{"unknown, one of each", pgpkeys.Report{SigningUnknown: true, Keys: []pgpkeys.Key{missing, present}}, []string{only, unknown655 + "Help"}},
	} {
		first := max(len(tc.r.Keys), len(tc.r.Unreadable))
		lines := strings.Split(ansi.Strip((signingKeys{report: &tc.r}).render("Help")), "\n")
		if got := strings.Join(lines[first:], "\n"); got != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
	}
	for _, r := range []pgpkeys.Report{{NothingSigned: true}, {SigningUnknown: true}} {
		if got := ansi.Strip((signingKeys{report: &r}).render("Help")); got != "None named in the PKGBUILD" {
			t.Errorf("no keys: %q", got)
		}
	}
}

// Both lines are plain.
func TestSigningLinesPlain655(t *testing.T) {
	colours655(t)
	for text, r := range map[string]pgpkeys.Report{
		unused655:           {NothingSigned: true},
		unknown655 + "Help": {SigningUnknown: true},
	} {
		r.Keys = []pgpkeys.Key{key655(pgpkeys.Present)}
		if got := (signingKeys{report: &r}).render("Help"); !strings.HasSuffix(got, "\n"+theme.SubtleStyle().Render(text)) {
			t.Errorf("%q", got)
		}
	}
}

func files655() git650 {
	return git650{files: map[string]string{
		"unsigned0": "source=(x.tar)\nvalidpgpkeys=(" + fpr1 + " " + fpr2 + ")\n",
		"variable0": "source=(\"$_x\")\nvalidpgpkeys=(" + fpr1 + ")\n",
	}}
}

// Package Details and Review both say it, from the PKGBUILD itself.
func TestScreensUnusedKeys655(t *testing.T) {
	for _, tc := range []struct{ commit, detail, review string }{
		{"unsigned0", fpr2 + "  not in your keyring\n" + unused655 + "\n\nLatest Build", fpr2 + "  not in your keyring\n" + unused655 + "\n\nNo findings yet."},
		{"variable0", "\n" + unknown655 + "Help (menu 4)\n\nLatest Build", "\n" + unknown655 + "Help\n\nNo findings yet."},
	} {
		d := detail650(keyring650{})
		d.deps.Git = files655()
		d, cmd := d.Update(snap650(review650(tc.commit), false))
		d, _ = d.Update(keysAnswer(t, cmd))
		if c := ansi.Strip(d.contentPane.Content()); !strings.Contains(c, tc.detail) {
			t.Errorf("Package Details, %s:\n%s\nwant in it:\n%s", tc.commit, c, tc.detail)
		}

		r, _ := newTestReviewScreen(t)
		r.git = files655()
		r = r.WithKeyring(keyring650{})
		r, _ = r.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
		r, cmd = r.Update(snap650(review650(tc.commit), false))
		r, cmd = r.Update(cmd())
		r, _ = r.Update(keysAnswer(t, cmd))
		if c := ansi.Strip(r.findingsPane.Content()); !strings.Contains(c, tc.review) {
			t.Errorf("Review, %s:\n%s\nwant in it:\n%s", tc.commit, c, tc.review)
		}
	}
}

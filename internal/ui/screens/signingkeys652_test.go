package screens

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/theme"
)

// #652: a missing key is amber only while no listed key can be used, and
// the last line says what that means. Run with colours on: without a
// terminal both looks are the same text.
func TestMissingKeyLook652(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	plain, amber := theme.SubtleStyle().Render("not in your keyring"), theme.CautionStyle().Render("not in your keyring")
	if plain == amber {
		t.Fatal("the two looks are the same here")
	}
	const check = "Check who a key belongs to before importing it: see Help"
	const only = "The build needs only the key that signed the sources: see Help"
	for _, tc := range []struct {
		name       string
		other      pgpkeys.State
		look, last string
	}{
		{"another present", pgpkeys.Present, plain, only},
		{"another expired", pgpkeys.Expired, plain, only},
		{"another missing", pgpkeys.Missing, amber, check},
		{"another revoked", pgpkeys.Revoked, amber, check},
		{"another a subkey", pgpkeys.Subkey, amber, check},
		{"another not looked up", pgpkeys.Unknown, amber, check},
	} {
		r := pgpkeys.Report{Keys: []pgpkeys.Key{
			{Text: fpr1, Literal: true, Info: pgpkeys.Info{State: pgpkeys.Missing}},
			{Text: fpr2, Literal: true, Info: pgpkeys.Info{State: tc.other}},
		}}
		lines := strings.Split((signingKeys{report: &r}).render("Help"), "\n")
		if !strings.HasSuffix(lines[0], tc.look) {
			t.Errorf("%s: %q, want it to end %q", tc.name, lines[0], tc.look)
		}
		if last := lines[len(lines)-1]; last != theme.SubtleStyle().Render(tc.last) {
			t.Errorf("%s: last line %q, want %q", tc.name, last, tc.last)
		}
	}
}

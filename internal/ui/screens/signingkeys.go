package screens

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/sanitize"
	"github.com/pramod/aur-curator/internal/theme"
	"github.com/pramod/aur-curator/internal/trace"
)

// signingKeys is the Signing Keys block of Package Details and Review
// (#650; tui-package-details.md § Signing Keys): the keys a commit's
// PKGBUILD names and what the user's keyring has for each.
type signingKeys struct {
	// seq numbers the loads: only the latest one's answer is applied.
	seq    int
	commit string
	// report is nil until the first answer for commit. A reload of the
	// same commit keeps it on screen until the new one arrives.
	report *pgpkeys.Report
}

// signingKeysMsg is the answer to one load.
type signingKeysMsg struct {
	pkg    domain.PackageName
	seq    int
	report pgpkeys.Report
}

// reset forgets the keys shown, for another package. An answer still on
// its way is dropped.
func (k signingKeys) reset() signingKeys { return signingKeys{seq: k.seq + 1} }

// load starts reading the keys pkg names at commit. No command without a
// keyring (tests) or a commit.
func (k signingKeys) load(files pgpkeys.Files, kr pgpkeys.Keyring, pkg domain.PackageName, commit string) (signingKeys, tea.Cmd) {
	k.seq++
	if commit != k.commit {
		k.commit, k.report = commit, nil
	}
	if kr == nil || files == nil || commit == "" {
		return k, nil
	}
	seq := k.seq
	return k, func() tea.Msg {
		ctx := trace.WithPackage(trace.Start(context.Background(), "keys_load"), pkg)
		r := pgpkeys.Load(ctx, files, kr, pkg, commit)
		if r.ReadErr != nil {
			errorlog.Error(ctx, "keys", "signing keys not read", r.ReadErr, "commit", commit)
		}
		if r.KeyringErr != nil {
			errorlog.Error(ctx, "keys", "keyring not read", r.KeyringErr)
		}
		return signingKeysMsg{pkg: pkg, seq: seq, report: r}
	}
}

// apply takes msg's report when it answers the latest load for pkg, and
// says whether it did.
func (k *signingKeys) apply(msg signingKeysMsg, pkg domain.PackageName) bool {
	if msg.pkg != pkg || msg.seq != k.seq {
		return false
	}
	k.report = &msg.report
	return true
}

// render is the block without its heading, one line per key, no newline at
// the end. help is where the user finds how to check a key.
func (k signingKeys) render(help string) string {
	if k.report == nil {
		return theme.SubtleStyle().Render("Checking your keyring…")
	}
	r := k.report
	if r.ReadErr != nil {
		return theme.ErrorStyle().Render("⚠ Could not read the PKGBUILD: " + sanitize.OneLine(r.ReadErr.Error()))
	}
	var lines []string
	usable := r.Usable()
	for _, key := range r.Keys {
		lines = append(lines, renderKey(key, usable, r.NothingSigned))
	}
	for _, n := range r.Unreadable {
		lines = append(lines, theme.CautionStyle().Render(fmt.Sprintf("⚠ validpgpkeys at line %d of the PKGBUILD could not be read: look at it yourself", n)))
	}
	if r.KeyringErr != nil {
		lines = append(lines, theme.ErrorStyle().Render("⚠ Could not read your keyring: "+keyringReason(r.KeyringErr)))
	}
	if len(lines) == 0 {
		return theme.SubtleStyle().Render("None named in the PKGBUILD")
	}
	if r.NothingSigned {
		// Not amber: it is often the package's usual state, and an update
		// that drops a signature is a finding (#654).
		lines = append(lines, theme.SubtleStyle().Render("No source is signed: makepkg checks no signature, so these keys do nothing"))
		return strings.Join(lines, "\n")
	}
	if r.Missing() {
		last := "Check who a key belongs to before importing it: see "
		if usable {
			last = "The build needs only the key that signed the sources: see "
		}
		lines = append(lines, theme.SubtleStyle().Render(last+help))
	}
	if r.SigningUnknown {
		lines = append(lines, theme.SubtleStyle().Render("Cannot tell if a source is signed: see "+help))
	}
	return strings.Join(lines, "\n")
}

// renderKey is one key's line: the entry, then what the keyring has. A
// key that is fine is plain; anything worth a look is in the caution
// style (messages.md P5). A missing key is worth one only while no listed
// key is usable: amber would press the user to import keys the build may
// never need (#652). When nothing is signed (unused) no key's state can
// affect the build, so all are plain but an entry that is not a
// fingerprint, which stops it all the same (#655). The entry and the user
// ID are other people's text: escaped, never raw (#491).
func renderKey(k pgpkeys.Key, usable, unused bool) string {
	plain, caution := theme.SubtleStyle(), theme.CautionStyle()
	state := caution
	if unused {
		state = plain
	}
	entry := renderForeign(k.Text, plain)
	with := func(style lipgloss.Style, text string) string {
		return entry + plain.Render("  ") + style.Render(text)
	}
	withID := func(style lipgloss.Style, text string) string {
		if k.Info.UserID == "" {
			return with(style, text)
		}
		return with(style, text+": ") + renderForeign(k.Info.UserID, style)
	}
	switch {
	case !k.Literal:
		return with(caution, "not a fingerprint: only the build can check it")
	case k.Info.State == pgpkeys.Present:
		return withID(plain, "in your keyring")
	case k.Info.State == pgpkeys.Missing && usable:
		return with(plain, "not in your keyring")
	case k.Info.State == pgpkeys.Missing:
		return with(state, "not in your keyring")
	case k.Info.State == pgpkeys.Expired:
		return withID(state, "in your keyring, expired")
	case k.Info.State == pgpkeys.Revoked:
		return withID(state, "in your keyring, revoked")
	case k.Info.State == pgpkeys.Subkey:
		return with(state, "a subkey of "+k.Info.Primary+": makepkg will refuse it")
	}
	return entry // not looked up: the keyring's own line says why
}

// keyringReason is a keyring failure in a few words.
func keyringReason(err error) string {
	if s, ok := err.(interface{ Short() string }); ok {
		return sanitize.OneLine(s.Short())
	}
	return sanitize.OneLine(err.Error())
}

// renderForeign is text someone else wrote, on one line, escapes visible.
func renderForeign(s string, style lipgloss.Style) string {
	return theme.RenderEscaped(expandTabs(strings.ReplaceAll(s, "\n", " ")), style)
}

package screens

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #650 — Package Details and Review show the keys a PKGBUILD names.

const (
	fpr1 = "E0A3EB202F8E57528E13E72FD7574483BB57B18D"
	fpr2 = "0AAC775BB6437A8D9AF7A3ACFE0784117FBCE11D"
)

// git650 serves a PKGBUILD per commit.
type git650 struct {
	fakeGitProvider
	files map[string]string
}

func (g git650) FileAtCommit(_ context.Context, _ domain.PackageName, commit, _ string) (string, error) {
	text, ok := g.files[commit]
	if !ok {
		return "", errors.New("no such commit")
	}
	return text, nil
}

// keyring650 has fpr1 and nothing else.
type keyring650 struct{ err error }

func (k keyring650) Lookup(_ context.Context, fpr string) (pgpkeys.Info, error) {
	switch {
	case k.err != nil:
		return pgpkeys.Info{}, k.err
	case fpr == fpr1:
		return pgpkeys.Info{State: pgpkeys.Present, UserID: "Jonathan <jr@jriddell.org>"}, nil
	}
	return pgpkeys.Info{State: pgpkeys.Missing}, nil
}

func files650() git650 {
	return git650{files: map[string]string{
		"reviewed0": "source=(x.tar{,.sig})\nvalidpgpkeys=(" + fpr1 + " " + fpr2 + ")\n",
		"head00000": "source=(x.tar{,.sig})\nvalidpgpkeys=(" + fpr1 + ")\n",
		"nokeys000": "pkgname=yay\n",
	}}
}

// keysAnswer is the signing keys answer among cmd's messages.
func keysAnswer(t *testing.T, cmd tea.Cmd) signingKeysMsg {
	t.Helper()
	for _, msg := range flatten(cmd) {
		if k, ok := msg.(signingKeysMsg); ok {
			return k
		}
	}
	t.Fatal("no keys were asked for")
	return signingKeysMsg{}
}

func detail650(k pgpkeys.Keyring) PackageDetailModel {
	m := NewPackageDetailModel(deps.Dependencies{Git: files650(), Keyring: k})
	m, _ = m.Update(PackageSelectedMsg{Pkg: "yay"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m, _ = m.Update(detailLoadedMsg{pkg: "yay"})
	return m
}

func snap650(r *domain.Review, merged bool) msgs.SnapshotLoadedMsg {
	return msgs.SnapshotLoadedMsg{Pkg: "yay", Snapshot: pkgstate.Snapshot{Pkg: "yay", Review: r, IsMerged: merged, Head: "head00000"}}
}

func review650(commit string) *domain.Review {
	return &domain.Review{ID: "r1", PackageName: "yay", Status: domain.ReviewPending, UpstreamCommit: commit, FindingsStatus: domain.FindingsNotRun}
}

// Summary shows the keys of the commit the next build would use: the
// reviewed one before the merge, HEAD after it. The screen does not wait
// for gpg.
func TestDetailSigningKeys650(t *testing.T) {
	m, cmd := detail650(keyring650{}).Update(snap650(review650("reviewed0"), false))
	if m.loading {
		t.Fatal("the screen waits for the keyring")
	}
	if c := ansi.Strip(m.contentPane.Content()); !strings.Contains(c, "Signing Keys (reviewe)\nChecking your keyring…\n") {
		t.Errorf("before the answer:\n%s", c)
	}
	m, _ = m.Update(keysAnswer(t, cmd))
	want := "Signing Keys (reviewe)\n" +
		fpr1 + "  in your keyring: Jonathan <jr@jriddell.org>\n" +
		fpr2 + "  not in your keyring\n" +
		"The build needs only the key that signed the sources: see Help (menu 4)\n\nLatest Build"
	if c := ansi.Strip(m.contentPane.Content()); !strings.Contains(c, want) {
		t.Errorf("got:\n%s\nwant in it:\n%s", c, want)
	}

	approved := review650("reviewed0")
	approved.Status = domain.ReviewApproved
	m, cmd = m.Update(snap650(approved, true))
	if c := ansi.Strip(m.contentPane.Content()); !strings.Contains(c, "Signing Keys (head000)\nChecking") {
		t.Errorf("another commit still shows the old one's keys:\n%s", c)
	}
	m, _ = m.Update(keysAnswer(t, cmd))
	if c := ansi.Strip(m.contentPane.Content()); strings.Contains(c, fpr2) || strings.Contains(c, "The build needs only") || !strings.Contains(c, fpr1+"  in your keyring") {
		t.Errorf("after the merge:\n%s", c)
	}
}

// Nothing to build, and a commit that cannot be told, say so; neither asks
// for keys.
func TestDetailSigningKeysNoCommit650(t *testing.T) {
	rejected := review650("reviewed0")
	rejected.Status = domain.ReviewRejected
	unknown := snap650(rejected, false)
	unknown.Snapshot.MergeErr = errors.New("boom")
	for _, tc := range []struct {
		snap msgs.SnapshotLoadedMsg
		want string
	}{
		{snap650(rejected, false), "Signing Keys\nNothing to build yet\n"},
		{unknown, "Signing Keys\nCould not tell which commit the next build uses\n"},
	} {
		m, cmd := detail650(keyring650{}).Update(tc.snap)
		if c := ansi.Strip(m.contentPane.Content()); !strings.Contains(c, tc.want) {
			t.Errorf("got:\n%s\nwant in it %q", c, tc.want)
		}
		for _, msg := range flatten(cmd) {
			if _, ok := msg.(signingKeysMsg); ok {
				t.Error("asked for keys without a commit")
			}
		}
	}
}

// An answer to an older load, or for another package, changes nothing; a
// reload of the same commit keeps the keys on screen.
func TestDetailSigningKeysStale650(t *testing.T) {
	m, cmd := detail650(keyring650{}).Update(snap650(review650("reviewed0"), false))
	first := keysAnswer(t, cmd)
	m, _ = m.Update(first)
	m, cmd = m.ReloadKeys()
	if c := m.contentPane.Content(); !strings.Contains(c, fpr2) || strings.Contains(c, "Checking") {
		t.Errorf("a reload blanked the keys:\n%s", c)
	}
	first.report = pgpkeys.Report{Keys: []pgpkeys.Key{{Text: "STALE"}}}
	m, _ = m.Update(first)
	other := keysAnswer(t, cmd)
	other.pkg, other.report = "paru", first.report
	m, _ = m.Update(other)
	if c := m.contentPane.Content(); strings.Contains(c, "STALE") {
		t.Errorf("a stale answer was applied:\n%s", c)
	}
	m, _ = m.Update(keysAnswer(t, cmd))
	if c := m.contentPane.Content(); !strings.Contains(c, fpr2) {
		t.Errorf("the reload's answer was not applied:\n%s", c)
	}
	m, _ = m.Update(PackageSelectedMsg{Pkg: "paru"})
	if m.signing.report != nil {
		t.Error("another package keeps the keys")
	}
}

// Each kind of line, literally.
func TestRenderSigningKeys650(t *testing.T) {
	key := func(i pgpkeys.Info) pgpkeys.Report {
		return pgpkeys.Report{Keys: []pgpkeys.Key{{Text: fpr1, Literal: true, Info: i}}}
	}
	broken := &pgpkeys.KeyringError{Detail: "error reading key: Invalid packet", Err: errors.New("exit status 2")}
	for _, tc := range []struct {
		name string
		r    pgpkeys.Report
		want string
	}{
		{"none", pgpkeys.Report{}, "None named in the PKGBUILD"},
		{"present, no user ID", key(pgpkeys.Info{State: pgpkeys.Present}), fpr1 + "  in your keyring"},
		{"expired", key(pgpkeys.Info{State: pgpkeys.Expired, UserID: "A"}), fpr1 + "  in your keyring, expired: A"},
		{"revoked", key(pgpkeys.Info{State: pgpkeys.Revoked, UserID: "A"}), fpr1 + "  in your keyring, revoked: A"},
		{"subkey", key(pgpkeys.Info{State: pgpkeys.Subkey, UserID: "A", Primary: fpr2}), fpr1 + "  a subkey of " + fpr2 + ": makepkg will refuse it"},
		{"user ID with escapes and a newline", key(pgpkeys.Info{State: pgpkeys.Present, UserID: "A\x1b[2K\nB\u202e"}), fpr1 + `  in your keyring: A\x1b[2K B\u202e`},
		{"not a fingerprint", pgpkeys.Report{Keys: []pgpkeys.Key{{Text: "$_k\x1b"}}}, `$_k\x1b  not a fingerprint: only the build can check it`},
		{"unreadable", pgpkeys.Report{Unreadable: []int{7}}, "⚠ validpgpkeys at line 7 of the PKGBUILD could not be read: look at it yourself"},
		{"keyring failed", func() pgpkeys.Report { r := key(pgpkeys.Info{}); r.KeyringErr = broken; return r }(), fpr1 + "\n⚠ Could not read your keyring: error reading key: Invalid packet"},
		{"PKGBUILD not read", pgpkeys.Report{ReadErr: errors.New("git:\nboom")}, "⚠ Could not read the PKGBUILD: git: boom"},
	} {
		if got := ansi.Strip((signingKeys{report: &tc.r}).render("Help")); got != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

// A failed read is in the error log, naming the package.
func TestSigningKeysErrorsLogged650(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	broken := &pgpkeys.KeyringError{Detail: "error reading key: Invalid packet", Err: errors.New("exit status 2")}
	_, cmd := signingKeys{}.load(files650(), keyring650{err: broken}, "yay", "reviewed0")
	cmd()
	_, cmd = signingKeys{}.load(files650(), keyring650{}, "yay", "gone")
	cmd()
	text := applogtest.Text(applogtest.Errors(t, root))
	for _, want := range []string{"keyring not read", "Invalid packet", "signing keys not read", "no such commit", "yay"} {
		if !strings.Contains(text, want) {
			t.Errorf("the error log lacks %q:\n%s", want, text)
		}
	}
}

package build

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeKeyFile puts keys/pgp/<name> in workspace.
func writeKeyFile(t *testing.T, workspace, name string) string {
	t.Helper()
	dir := filepath.Join(workspace, "keys", "pgp")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The whole text, literally: the checklist, each missing key with or
// without its file, the imports, the brief; every line but the first
// marked (#621).
func TestMissingKeyLines(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "work", "src")
	fileA := writeKeyFile(t, ws, fprA+".asc")
	srcinfo := "pkgbase = kgamma\n\tpkgver = 6.5.4\n\tpkgrel = 1\n\turl = https://kde.org/plasma-desktop/\n" +
		"\tsource = https://download.kde.org/stable/plasma/6.5.4/kgamma-6.5.4.tar.xz\n" +
		"\tsource = https://download.kde.org/stable/plasma/6.5.4/kgamma-6.5.4.tar.xz.sig\n" +
		"\tvalidpgpkeys = " + fprA + "\n\tvalidpgpkeys = " + fprB + "\n\tvalidpgpkeys = " + fprC + "\n\npkgname = kgamma\n"
	got := missingKeyLines(&MissingKeysError{Missing: []string{fprA, fprB}}, []string{fprA, fprB, fprC}, ws, "kgamma", srcinfo)
	want := []string{
		"validpgpkeys: not in your GnuPG keyring: " + fprA + ", " + fprB,
		"» before importing a key, check that it belongs to whoever signs the sources:",
		"»   1. the upstream's own list names the fingerprint (its website, release announcements or published keyring);",
		"»   2. or a distribution that packages the same upstream lists it (such as Arch's own keys/pgp/);",
		"»   3. a key you already imported for another package was checked then.",
		"»   The package's keys/pgp/ and the PKGBUILD's comments come from its author: they help you find a key, they do not confirm it.",
		"» " + fprA + ": in the package as keys/pgp/" + fprA + ".asc; look at it: gpg --show-keys " + fileA,
		"» " + fprB + ": not in the package's keys/pgp/",
		"» " + fprA + ": once checked, import it: gpg --import " + fileA,
		"» " + fprB + ": once checked, import it: gpg --recv-keys " + fprB,
		"» no trust or signing is needed: makepkg accepts a key in validpgpkeys once it is in your keyring",
		"» package kgamma 6.5.4-1, upstream https://kde.org/plasma-desktop/",
		"» signed sources: https://download.kde.org/stable/plasma/6.5.4/kgamma-6.5.4.tar.xz.sig",
		"» keys not in your keyring: " + fprA + ", " + fprB,
		"» keys already in your keyring: " + fprC,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A key file is found in upper or lower case, and only through real
// directories to a regular file: a link in the author's checkout could
// point the commands anywhere on the host.
func TestKeyFile(t *testing.T) {
	t.Run("upper case", func(t *testing.T) {
		ws := t.TempDir()
		p := writeKeyFile(t, ws, fprA+".asc")
		if got := keyFile(ws, fprA); got != p {
			t.Errorf("keyFile = %q, want %q", got, p)
		}
	})
	t.Run("lower case", func(t *testing.T) {
		ws := t.TempDir()
		p := writeKeyFile(t, ws, strings.ToLower(fprA)+".asc")
		if got := keyFile(ws, fprA); got != p {
			t.Errorf("keyFile = %q, want %q", got, p)
		}
	})
	t.Run("none", func(t *testing.T) {
		ws := t.TempDir()
		writeKeyFile(t, ws, fprB+".asc")
		if got := keyFile(ws, fprA); got != "" {
			t.Errorf("keyFile = %q, want none", got)
		}
	})
	t.Run("file is a link", func(t *testing.T) {
		ws := t.TempDir()
		target := filepath.Join(t.TempDir(), "elsewhere.asc")
		if err := os.WriteFile(target, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(ws, "keys", "pgp"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(ws, "keys", "pgp", fprA+".asc")); err != nil {
			t.Fatal(err)
		}
		if got := keyFile(ws, fprA); got != "" {
			t.Errorf("keyFile = %q, want none for a link", got)
		}
	})
	for _, dir := range []string{"keys", filepath.Join("keys", "pgp")} {
		t.Run(dir+" is a link", func(t *testing.T) {
			ws := t.TempDir()
			real := t.TempDir()
			writeKeyFile(t, real, fprA+".asc")
			// real/keys/pgp/<fpr>.asc, reached through a linked directory.
			src := filepath.Join(real, dir)
			dst := filepath.Join(ws, dir)
			if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(src, dst); err != nil {
				t.Fatal(err)
			}
			if got := keyFile(ws, fprA); got != "" {
				t.Errorf("keyFile = %q, want none through a linked %s", got, dir)
			}
		})
	}
}

func TestShellWord(t *testing.T) {
	for in, want := range map[string]string{
		"/home/dan/aur/.aur-curator/builds/b1/work/src/keys/pgp/A.asc": "/home/dan/aur/.aur-curator/builds/b1/work/src/keys/pgp/A.asc",
		"/home/dan/my aur/keys/pgp/A.asc":                              "'/home/dan/my aur/keys/pgp/A.asc'",
		"/x/$HOME/A.asc":                                               "'/x/$HOME/A.asc'",
	} {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSignedSource(t *testing.T) {
	for entry, want := range map[string]bool{
		"https://example.org/x-1.tar.xz":              false,
		"https://example.org/x-1.tar.xz.sig":          true,
		"https://example.org/x-1.tar.gz.sign":         true,
		"https://example.org/x-1.tar.gz.asc":          true,
		"x.tar.gz.sig::https://example.org/dl?id=7":   true,
		"x.tar.gz::https://example.org/x.tar.gz.sig":  false,
		"x.sig::git+https://example.org/x.git?signed": true,
		"git+https://example.org/x.git?signed=no":     false,
		"git+https://example.org/x.git?signed#tag=v1": true,
		"git+https://example.org/x.git#tag=v1":        false,
		"https://example.org/sig":                     false,
	} {
		if got := signedSource(entry); got != want {
			t.Errorf("signedSource(%q) = %v, want %v", entry, got, want)
		}
	}
}

// The brief with an epoch, no url, signed sources in two arrays (one
// named twice), and no key already in the keyring; a value with a
// control character comes out on one line.
func TestBriefLines(t *testing.T) {
	srcinfo := "pkgbase = x\n\tpkgver = 2.0\n\tpkgrel = 3\n\tepoch = 1\n" +
		"\tsource = a.tar.xz\n\tsource = a.tar.xz.asc\n" +
		"\tsource_x86_64 = b-x86_64.tar.xz.sig\n\tsource_aarch64 = b-aarch64.tar.xz.sig\n" +
		"\tsource_aarch64 = a.tar.xz.asc\n" +
		"\tpkgver = 9.9\n"
	got := briefLines(&MissingKeysError{Missing: []string{fprA}}, []string{fprA}, "x", srcinfo)
	want := []string{
		"package x 1:2.0-3",
		"signed sources: a.tar.xz.asc b-x86_64.tar.xz.sig b-aarch64.tar.xz.sig",
		"keys not in your keyring: " + fprA,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	got = briefLines(&MissingKeysError{Missing: []string{fprA}}, []string{fprA}, "x", "pkgbase = x\n\turl = https://e.org/\x1b[31mred\n")
	if got[0] != "package x, upstream https://e.org/[31mred" || got[1] != "signed sources: none named in .SRCINFO" {
		t.Errorf("got %q", got)
	}
}

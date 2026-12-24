package build

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// #652: a build goes on with the keys the user has, and a source signed by
// a missing one fails it, naming that key.

// id652 is the key ID makepkg prints for fpr: its last 16 digits.
func id652(fpr string) string { return fpr[24:] }

// failSignature652 makes the fake makepkg's download report a signature
// by each of ids as makepkg does.
func (f fixture) failSignature652(t *testing.T, ids ...string) {
	t.Helper()
	var b strings.Builder
	for _, id := range ids {
		b.WriteString("    x.tar.gz ... FAILED (unknown public key " + id + ")\n")
	}
	b.WriteString("==> ERROR: One or more PGP signatures could not be verified!\n")
	if err := os.WriteFile(filepath.Join(f.ws, "fail--verifysource"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Which hint each unknown ID gives, and which keys the advice is on.
func TestSignerHints652(t *testing.T) {
	const other = "1234567890ABCDEF"
	for _, tc := range []struct {
		name             string
		present, missing []string
		ids              []string
		short            []string
		// advised is the keys each hint's lines say how to import; nil
		// for a hint without lines.
		advised [][]string
	}{
		{"no unknown key", []string{fprA}, []string{fprB}, nil, nil, nil},
		{"no keys named", nil, nil, []string{other}, nil, nil},
		{"a missing key signed", []string{fprA}, []string{fprB, fprC}, []string{id652(fprC)},
			[]string{"signed by a key not in your keyring: check it, then import it"}, [][]string{{fprC}}},
		{"two missing keys signed", nil, []string{fprA, fprB, fprC}, []string{id652(fprC), id652(fprA)},
			[]string{"signed by 2 keys not in your keyring: check them, then import them"}, [][]string{{fprC, fprA}}},
		{"a subkey, one key missing", []string{fprA}, []string{fprB}, []string{other},
			[]string{"unknown key " + other + ": perhaps the one not in your keyring: check before importing"}, [][]string{{fprB}}},
		{"a subkey, two keys missing", nil, []string{fprB, fprC}, []string{other},
			[]string{"unknown key " + other + ": perhaps one of 2 not in your keyring: check before importing"}, [][]string{{fprB, fprC}}},
		{"a missing key and a subkey", []string{fprA}, []string{fprB, fprC}, []string{other, id652(fprB)},
			[]string{"signed by a key not in your keyring: check it, then import it",
				"unknown key " + other + ": perhaps one of 2 not in your keyring: check before importing"}, [][]string{nil, {fprB, fprC}}},
		{"no key missing", []string{fprA, fprB}, nil, []string{other}, []string{staleKeyShort([]string{other})}, [][]string{nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hints := keyAdvice{keys: buildKeys{present: tc.present, missing: tc.missing}, workspace: t.TempDir()}.signerHints(tc.ids)
			var short []string
			var advised [][]string
			for _, h := range hints {
				short = append(short, h.Short)
				var keys []string
				for _, l := range h.Lines {
					if _, fpr, ok := strings.Cut(l, "gpg --recv-keys "); ok {
						keys = append(keys, fpr)
					}
				}
				advised = append(advised, keys)
			}
			if !slices.Equal(short, tc.short) || !reflect.DeepEqual(advised, tc.advised) {
				t.Errorf("short   %q\nwant    %q\nadvised %q\nwant    %q", short, tc.short, advised, tc.advised)
			}
		})
	}
}

// The full texts, literally. Only the last cause but one is about a key
// the user has, so it goes when there is none.
func TestMissingKeyHints652(t *testing.T) {
	if got, want := missingSignerHint([]string{fprA, fprB}), "signed by a key not in your GnuPG keyring: "+fprA+", "+fprB+" (check it before importing it)"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	const start = "unknown public key 1234567890ABCDEF: perhaps a subkey of a key not in your GnuPG keyring ("
	const end = ", or the file is signed by a key not in validpgpkeys (check the source before trusting it)"
	ids := []string{"1234567890ABCDEF"}
	if got, want := perhapsMissingHint(ids, buildKeys{missing: []string{fprA, fprB}}), start+fprA+", "+fprB+"; check it before importing it)"+end; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	want := start + fprB + "; check it before importing it), or your copy of " + fprA + " is out of date (upstream signs with a newer subkey; check the key, then refresh it: gpg --refresh-keys " + fprA + ", or the upstream's documented method)" + end
	if got := perhapsMissingHint(ids, buildKeys{present: []string{fprA}, missing: []string{fprB}}); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// With a key missing, or all of them, the build goes on; the Build Log
// names the missing ones before the download, and no advice to import
// anything follows. makepkg is never told to skip a signature.
func TestMakepkgBuilderGoesOn652(t *testing.T) {
	for _, one := range []bool{true, false} {
		f := newFixture(t)
		gnupgHome(t, false)
		srcinfo := "\tvalidpgpkeys = " + fprA + "\n"
		have := ""
		if one {
			have = genKey(t, "Have <have@example.org>")
			srcinfo += "\tvalidpgpkeys = " + have + "\n"
		}
		f.srcinfo(t, srcinfo)
		_, log, err := f.build(t)
		if err != nil {
			t.Fatalf("one key present %v: %v\n%s", one, err, log)
		}
		line := "aur-curator: validpgpkeys: not in your GnuPG keyring: " + fprA + " (going on: makepkg needs only the keys that signed the sources; how to check one: Help, PGP keys)\n"
		before, _, ok := strings.Cut(log, "fake download ran")
		if !ok || !strings.Contains(before, line) {
			t.Errorf("no %q before the download:\n%s", line, log)
		}
		if strings.Contains(log, "» ") {
			t.Errorf("advice on a build that succeeded:\n%s", log)
		}
		// Only the keys the build got are on the line that says so.
		if got := strings.Contains(log, "aur-curator: validpgpkeys: "+have+"\n"); got != one {
			t.Errorf("one key present %v: the line naming it: %v\n%s", one, got, log)
		}
		if got := strings.Contains(log, "keybox-present"); got != one {
			t.Errorf("one key present %v: keybox %v", one, got)
		}
		if strings.Count(log, "ARGS ") != 3 || strings.Contains(strings.ToLower(log), "--skip") {
			t.Errorf("makepkg's arguments:\n%s", log)
		}
	}
}

// A source signed by a missing key fails the download: the row says so,
// the record's hint names the key, and the Build Log says how to check
// and import that key alone, naming the package's own key file in the
// kept workspace, and ends with the brief (#621, #652).
func TestMakepkgBuilderMissingSigner652(t *testing.T) {
	f := newFixture(t)
	gnupgHome(t, false)
	have := genKey(t, "Have <have@example.org>")
	file := writeKeyFile(t, f.ws, fprA+".asc")
	f.srcinfo(t, "pkgbase = x\n\tpkgver = 1\n\tpkgrel = 2\n\tsource = x.tar.gz.sig\n\tvalidpgpkeys = "+fprA+"\n\tvalidpgpkeys = "+fprB+"\n\tvalidpgpkeys = "+have+"\n")
	f.failSignature652(t, id652(fprA))
	_, log, err := f.build(t)
	var me *MakepkgError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want a *MakepkgError", err)
	}
	wantRow := []string{"downloading the sources: One or more PGP signatures could not be verified!", "; signed by a key not in your keyring: check it, then import it", " (see the Build Log)"}
	if got := me.Reason(); !slices.Equal(got, wantRow) {
		t.Errorf("Reason = %q\nwant     %q", got, wantRow)
	}
	checkHintField(t, err, "signed by a key not in your GnuPG keyring: "+fprA+" (check it before importing it)")
	want := "aur-curator: signed by a key not in your GnuPG keyring: " + fprA + " (check it before importing it)\n" +
		"aur-curator: » before importing a key, check that it belongs to whoever signs the sources:\n"
	_, after, ok := strings.Cut(log, want)
	if !ok {
		t.Fatalf("log lacks %q:\n%s", want, log)
	}
	for _, want := range []string{
		"aur-curator: » " + fprA + ": in the package as keys/pgp/" + fprA + ".asc; look at it: gpg --show-keys " + file + "\n",
		"aur-curator: » " + fprA + ": once checked, import it: gpg --import " + file + "\n",
		"aur-curator: » package fixture 1-2\n",
		"aur-curator: » signed sources: x.tar.gz.sig\n",
		"aur-curator: » keys not in your keyring: " + fprA + "\n",
		"aur-curator: » keys already in your keyring: " + have + "\n",
	} {
		if !strings.Contains(after, want) {
			t.Errorf("the advice lacks %q:\n%s", want, after)
		}
	}
	if strings.Contains(after, fprB) {
		t.Errorf("the advice names a key that did not sign:\n%s", after)
	}
	if strings.Contains(log, "out of date") {
		t.Errorf("the stale copy hint for a missing key:\n%s", log)
	}
	if f.makepkgRan() {
		t.Error("makepkg built anyway")
	}
}

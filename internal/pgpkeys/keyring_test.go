package pgpkeys

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	fprA = "ABCDEF0123456789ABCDEF0123456789ABCDEF01"
	fprB = "0123456789ABCDEF0123456789ABCDEF01234567"
)

// gnupgHome makes a throwaway GnuPG home under /tmp (agent socket paths
// must stay short) and sets GNUPGHOME to it.
func gnupgHome(t *testing.T, keyboxd bool) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "g")
	if err != nil {
		t.Fatal(err)
	}
	if keyboxd {
		if err := os.WriteFile(filepath.Join(d, "common.conf"), []byte("use-keyboxd\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GNUPGHOME", d)
	t.Cleanup(func() {
		_ = exec.Command("gpgconf", "--homedir", d, "--kill", "all").Run()
		_ = os.RemoveAll(d)
	})
	return d
}

// gpg runs gpg in the current GNUPGHOME and returns its stdout.
func gpg(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("gpg", append([]string{"--batch", "--passphrase", ""}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("gpg %q: %v: %s", args, err, stderr.String())
	}
	return string(out)
}

// fingerprints lists uid's key and its subkeys, the key's own first.
func fingerprints(t *testing.T, uid string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(gpg(t, "--with-colons", "--with-subkey-fingerprint", "--list-keys", uid), "\n") {
		if f := strings.Split(line, ":"); len(f) > 9 && f[0] == "fpr" {
			out = append(out, f[9])
		}
	}
	return out
}

// Against the real gpg, with a classic keybox and with keyboxd: a key that
// is there, one that is not, and a subkey's fingerprint (#650).
func TestLookup(t *testing.T) {
	for _, keyboxd := range []bool{false, true} {
		name := "classic"
		if keyboxd {
			name = "keyboxd"
		}
		t.Run(name, func(t *testing.T) {
			gnupgHome(t, keyboxd)
			gpg(t, "--quick-gen-key", "Example: Signer <signer@example.org>", "ed25519", "cert", "never")
			fpr := fingerprints(t, "signer@example.org")[0]
			gpg(t, "--quick-add-key", fpr, "ed25519", "sign", "never")
			sub := fingerprints(t, "signer@example.org")[1]

			for _, tc := range []struct {
				name, fpr string
				want      Info
			}{
				{"present", fpr, Info{State: Present, UserID: "Example: Signer <signer@example.org>"}},
				{"missing", fprA, Info{State: Missing}},
				{"subkey", sub, Info{State: Subkey, UserID: "Example: Signer <signer@example.org>", Primary: fpr}},
			} {
				got, err := GnuPG{}.Lookup(context.Background(), tc.fpr)
				if err != nil || got != tc.want {
					t.Errorf("%s: got %+v, %v; want %+v", tc.name, got, err, tc.want)
				}
			}
		})
	}
}

// A revoked key says so.
func TestLookupRevoked(t *testing.T) {
	home := gnupgHome(t, false)
	gpg(t, "--quick-gen-key", "Gone <gone@example.org>", "ed25519", "sign", "never")
	fpr := fingerprints(t, "gone@example.org")[0]
	// gpg writes a revocation certificate with each key, disarmed by a
	// colon before its first line.
	raw, err := os.ReadFile(filepath.Join(home, "openpgp-revocs.d", fpr+".rev"))
	if err != nil {
		t.Fatal(err)
	}
	cert := filepath.Join(home, "r.asc")
	if err := os.WriteFile(cert, []byte(strings.Replace(string(raw), ":-----BEGIN", "-----BEGIN", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	gpg(t, "--import", cert)
	got, err := GnuPG{}.Lookup(context.Background(), fpr)
	if want := (Info{State: Revoked, UserID: "Gone <gone@example.org>"}); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

// A keyring gpg cannot read is an error with gpg's reason, never a missing
// key: no home directory, a corrupt keybox, no gpg at all (#650).
func TestLookupUnreadableKeyring(t *testing.T) {
	check := func(t *testing.T, want string) {
		t.Helper()
		got, err := GnuPG{}.Lookup(context.Background(), fprA)
		var ke *KeyringError
		if !errors.As(err, &ke) || got != (Info{}) {
			t.Fatalf("got %+v, %v; want a KeyringError", got, err)
		}
		if !strings.Contains(ke.Short(), want) || strings.HasPrefix(ke.Short(), "gpg: ") {
			t.Errorf("Short() = %q, want %q in it", ke.Short(), want)
		}
	}
	t.Run("no home", func(t *testing.T) {
		t.Setenv("GNUPGHOME", "/nonexistent")
		check(t, "/nonexistent")
	})
	t.Run("corrupt keybox", func(t *testing.T) {
		home := gnupgHome(t, false)
		if err := os.WriteFile(filepath.Join(home, "pubring.kbx"), []byte(strings.Repeat("not a keybox ", 300)), 0o600); err != nil {
			t.Fatal(err)
		}
		check(t, "error reading key")
	})
	t.Run("no gpg", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		check(t, "executable file not found")
	})
}

// Only a full fingerprint reaches gpg's command line.
func TestLookupRefusesOtherText(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // gpg would fail as a KeyringError
	for _, s := range []string{"", "89ABCDEF", "--output=/tmp/x", strings.ToLower(fprA), fprA + "\n"} {
		_, err := GnuPG{}.Lookup(context.Background(), s)
		var ke *KeyringError
		if err == nil || errors.As(err, &ke) || !strings.Contains(err.Error(), "not a full fingerprint") {
			t.Errorf("Lookup(%q) = %v", s, err)
		}
	}
}

// A gpg that never answers is stopped with the context, before or while it
// runs, and the error is the context's, not the keyring's.
func TestLookupCancelled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gpg"), []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700); err != nil { //nolint:gosec // a fake gpg must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	check := func(ctx context.Context, want error) {
		t.Helper()
		_, err := GnuPG{}.Lookup(ctx, fprA)
		var ke *KeyringError
		if !errors.Is(err, want) || errors.As(err, &ke) {
			t.Errorf("err = %v, want %v and no KeyringError", err, want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	check(ctx, context.Canceled)
	ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	check(ctx, context.DeadlineExceeded)
}

func TestSaysMissing(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      bool
	}{
		{"no public key", "tru::1:1:0:3:1:5\n[GNUPG:] ERROR keylist.getkey 9\n[GNUPG:] FAILURE gpg-exit 33554433\n", true},
		{"no public key, from another component", "[GNUPG:] ERROR keylist.getkey 134217737\n", true},
		{"invalid packet", "[GNUPG:] ERROR keylist.getkey 14\n", false},
		{"keyboxd down", "[GNUPG:] ERROR keylist.getkey 33587249\n", false},
		{"another error with that code", "[GNUPG:] ERROR add_keyblock_resource 9\n", false},
		{"nothing", "", false},
	} {
		if got := saysMissing(tc.out); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseKey(t *testing.T) {
	pub := func(validity string) string {
		return "tru::1:1:0:3:1:5\npub:" + validity + ":255:22:0EA9:1:2::u:::cSC:::::ed25519:::0:\nfpr:::::::::" + fprA + ":\n"
	}
	const sub = "sub:u:255:22:4DFE:1:2:::::s:::::ed25519::\nfpr:::::::::" + fprB + ":\n"
	for _, tc := range []struct {
		name, out string
		want      Info
		ok        bool
	}{
		{"expired", pub("e") + "uid:e::::1::H::Old <o@e.org>::::::::::0:\n" + sub, Info{State: Expired, UserID: "Old <o@e.org>"}, true},
		{"revoked, every user ID with it", pub("r") + "uid:r::::1::H::Gone <g@e.org>::::::::::0:\n", Info{State: Revoked, UserID: "Gone <g@e.org>"}, true},
		{"a revoked user ID first", pub("u") + "uid:r::::1::H::Old name <o@e.org>::::::::::0:\nuid:u::::1::H::New name <n@e.org>::::::::::0:\n", Info{State: Present, UserID: "New name <n@e.org>"}, true},
		{"escapes undone", pub("u") + `uid:u::::1::H::A\x3a B\x1b\x5cx <a@e.org>::::::::::0:` + "\n", Info{State: Present, UserID: "A: B\x1b\\x <a@e.org>"}, true},
		{"no user ID", pub("u"), Info{State: Present}, true},
		{"no key", "tru::1:1:0:3:1:5\n", Info{}, false},
	} {
		got, ok := parseKey(tc.out, fprA)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %+v, %v; want %+v, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestKeyringErrorText(t *testing.T) {
	exit := errors.New("exit status 2")
	e := &KeyringError{Detail: "error reading key: Invalid packet", Err: exit}
	if got, want := e.Error(), "could not read your GnuPG keyring: error reading key: Invalid packet (exit status 2)"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := strings.Join(e.Reason(), "|"), "reading the keys: could not read your keyring: error reading key: Invalid packet| (see the Build Log)"; got != want {
		t.Errorf("Reason() = %q, want %q", got, want)
	}
	if !errors.Is(e, exit) || e.Cause() != "error reading key: Invalid packet" {
		t.Error("the exit or the cause is lost")
	}
	if got := (&KeyringError{Err: exit}).Short(); got != "exit status 2" {
		t.Errorf("Short() without a detail = %q", got)
	}
}

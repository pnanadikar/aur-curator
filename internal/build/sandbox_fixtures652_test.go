//go:build sandboxfixtures

package build

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #652 with the real makepkg and gpg: the PKGBUILD lists keys A and B, the
// keyring has A, or neither, and the sources are signed by either, a subkey
// of B or both. The build fails only when makepkg refuses a signature, and
// then names the signer.
func TestSandboxFixtureMissingKeys652(t *testing.T) {
	const signedBy = "; signed by a key not in your keyring: check it, then import it"
	for _, tc := range []struct {
		name string
		have string // the key in the keyring; "" for neither
		// signers are each file's: "a", "b", "b.sub"; "b,a" is one file
		// with two signatures.
		signers []string
		// hint is the row's hint, <id> standing for the subkey's ID; ""
		// means the build succeeds.
		hint string
		// advised are the keys the Build Log says how to import.
		advised []string
	}{
		{"the signer is present", "a", []string{"a"}, "", nil},
		{"the signer is missing", "a", []string{"b"}, signedBy, []string{"b"}},
		{"a subkey of the missing key signed", "a", []string{"b.sub"}, "; unknown key <id>: perhaps the one not in your keyring: check before importing", []string{"b"}},
		{"two files, one signer missing", "a", []string{"a", "b"}, signedBy, []string{"b"}},
		{"none present, one signed", "", []string{"b"}, signedBy, []string{"b"}},
		{"none present, both signed", "", []string{"a", "b"}, "; signed by 2 keys not in your keyring: check them, then import them", []string{"a", "b"}},
		{"none present, nothing signed", "", nil, "", nil},
		// makepkg goes by a file's last signature.
		{"one file, the missing signature first", "a", []string{"b,a"}, "", nil},
		{"one file, the missing signature last", "a", []string{"a,b"}, signedBy, []string{"b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRealFixture(t, "")
			gnupgHome(t, true)
			gpg := func(args ...string) string {
				t.Helper()
				out, err := exec.Command("gpg", append([]string{"--batch"}, args...)...).Output()
				if err != nil {
					t.Fatalf("gpg %v: %v", args, err)
				}
				return string(out)
			}
			fpr := map[string]string{"a": genKey(t, "A <a@example.org>"), "b": genKey(t, "B <b@example.org>")}
			gpg("--passphrase", "", "--quick-add-key", fpr["b"], "ed25519", "sign", "never")
			signer := map[string]string{"a": fpr["a"], "b": fpr["b"]}
			for _, line := range strings.Split(gpg("--with-colons", "--list-keys", fpr["b"]), "\n") {
				if c := strings.Split(line, ":"); c[0] == "sub" && len(c) > 4 {
					signer["b.sub"] = c[4]
				}
			}

			var sources, sums []string
			for i, s := range tc.signers {
				name := "data" + string(rune('0'+i)) + ".txt"
				data := filepath.Join(f.ws, name)
				if err := os.WriteFile(data, []byte("upstream release\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				var sig []byte
				for _, one := range strings.Split(s, ",") {
					part := filepath.Join(t.TempDir(), "part.sig")
					// "!" signs with exactly this key, never a subkey instead.
					gpg("--local-user", signer[one]+"!", "--output", part, "--detach-sign", data)
					b, err := os.ReadFile(part)
					if err != nil {
						t.Fatal(err)
					}
					sig = append(sig, b...)
				}
				if err := os.WriteFile(data+".sig", sig, 0o600); err != nil {
					t.Fatal(err)
				}
				sources = append(sources, name, name+".sig")
				sums = append(sums, "SKIP", "SKIP")
			}
			for _, k := range []string{"a", "b"} {
				if k != tc.have {
					gpg("--yes", "--delete-secret-and-public-key", fpr[k])
				}
			}
			writePKGBUILD(t, f, `pkgname=signed
pkgver=1
pkgrel=1
arch=(any)
source=(`+strings.Join(sources, " ")+`)
sha256sums=(`+strings.Join(sums, " ")+`)
validpgpkeys=(`+fpr["a"]+` `+fpr["b"]+`)
package() { :; }
`)
			_, log, err := f.build(t)
			if tc.hint == "" {
				if err != nil {
					t.Fatalf("the build failed: %v\n%s", err, log)
				}
				return
			}
			var me *MakepkgError
			if !errors.As(err, &me) {
				t.Fatalf("err = %v, want a *MakepkgError\n%s", err, log)
			}
			want := []string{"downloading the sources: One or more PGP signatures could not be verified!",
				strings.ReplaceAll(tc.hint, "<id>", signer["b.sub"]), " (see the Build Log)"}
			if got := me.Reason(); !slices.Equal(got, want) {
				t.Errorf("Reason = %q\nwant     %q", got, want)
			}
			for _, k := range []string{"a", "b"} {
				advised := strings.Contains(log, "once checked, import it: gpg --recv-keys "+fpr[k]+"\n")
				if want := slices.Contains(tc.advised, k); advised != want {
					t.Errorf("advice on key %s: %v, want %v\n%s", k, advised, want, log)
				}
			}
		})
	}
}

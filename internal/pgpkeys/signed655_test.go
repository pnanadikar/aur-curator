package pgpkeys

import (
	"context"
	"runtime"
	"testing"
)

// #655: the report says whether the keys are used at all, for this
// machine's architecture.
func TestLoadSigning655(t *testing.T) {
	ours := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if ours == "" {
		t.Skip("makepkg's name for this architecture is not known")
	}
	keys := "validpgpkeys=(" + fprA + ")\n"
	for _, tc := range []struct {
		name, source     string
		nothing, unknown bool
	}{
		{"signed", "source=(x.tar{,.sig})\n", false, false},
		{"nothing signed", "source=(x.tar)\n", true, false},
		{"in a variable", "source=(\"$_x\")\n", false, true},
		{"signed for this architecture", "source_" + ours + "=(x.tar{,.sig})\n", false, false},
		{"signed for another", "source_mips=(x.tar{,.sig})\n", true, false},
	} {
		var asked []string
		r := Load(context.Background(), fakeFiles{text: keys + tc.source}, fakeKeyring{asked: &asked}, "yay", "c1")
		if r.NothingSigned != tc.nothing || r.SigningUnknown != tc.unknown {
			t.Errorf("%s: NothingSigned %v, SigningUnknown %v", tc.name, r.NothingSigned, r.SigningUnknown)
		}
		if len(asked) != 1 {
			t.Errorf("%s: the keyring was asked for %q", tc.name, asked)
		}
	}
}

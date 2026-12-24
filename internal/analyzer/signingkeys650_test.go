package analyzer

import (
	"reflect"
	"testing"
)

// The keys a PKGBUILD names, as text: real layouts (kgamma, units), every
// assignment, repeats once, expansions as written (#650).
func TestReadSigningKeys650(t *testing.T) {
	const a, b = "E0A3EB202F8E57528E13E72FD7574483BB57B18D", "0AAC775BB6437A8D9AF7A3ACFE0784117FBCE11D"
	for _, tc := range []struct {
		name, text string
		want       SigningKeys
	}{
		{"none", "pkgname=x\nsource=(a)\n", SigningKeys{}},
		{"empty array", "validpgpkeys=()\n", SigningKeys{}},
		{"comments after each key", "validpgpkeys=('" + a + "'  # Jonathan <jr@jriddell.org>\n              '" + b + "') # Bhushan\n", SigningKeys{Entries: []string{a, b}}},
		{"on lines of their own", "validpgpkeys=(\n  '" + a + "' # Adrian\n)\n", SigningKeys{Entries: []string{a}}},
		{"appended in a branch, repeated", "validpgpkeys=(" + a + ")\nif x; then\n  validpgpkeys+=(" + b + " " + a + ")\nfi\n", SigningKeys{Entries: []string{a, b}}},
		{"a variable, as written", "validpgpkeys=(\"$_key\" ${keys[@]})\n", SigningKeys{Entries: []string{"$_key", "${keys[@]}"}}},
		{"an architecture's is not makepkg's", "validpgpkeys_x86_64=(" + a + ")\n", SigningKeys{}},
		{"unreadable, beside a readable one", "validpgpkeys=(" + a + ")\nvalidpgpkeys+=(x <(y))\nsource=(z <(y))\nvalidpgpkeys_i686=(<(y))\n", SigningKeys{Entries: []string{a}, Unreadable: []int{2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReadSigningKeys(tc.text); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

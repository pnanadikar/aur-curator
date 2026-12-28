package analyzer

import (
	"reflect"
	"strings"
	"testing"
)

// makepkg's own answers, from its get_filename, get_protocol and
// get_uri_query (6.0.2, the same in 7), then text only a PKGBUILD has.
func TestSourceSignature654(t *testing.T) {
	for entry, want := range map[string]Signature{
		"https://e.org/x-1.tar.xz":                    NotSigned,
		"https://e.org/x-1.tar.xz.sig":                Signed,
		"https://e.org/x-1.tar.gz.sign":               Signed,
		"https://e.org/x-1.tar.gz.asc":                Signed,
		"https://e.org/sig":                           NotSigned,
		"https://e.org/x-1.tar.xz.sig?raw=1":          NotSigned,
		"https://e.org/x-1.tar.xz.sig#a":              NotSigned,
		"https://e.org/x-1.tar.xz.sig?signed":         NotSigned,
		"https://e.org/x-1.tar.xz?signed":             NotSigned,
		"https://e.org/get?f=/x.sig":                  Signed,
		"git+https://e.org/x.git":                     NotSigned,
		"git+https://e.org/x.git?signed":              Signed,
		"git://e.org/x.git?signed":                    Signed,
		"git+https://e.org/x.git?signed#tag=v1":       Signed,
		"git+https://e.org/x.git#tag=v1?signed":       Signed,
		"x::git+https://e.org/x.git#tag=v1?signed":    Signed,
		"git+https://e.org/x.git?signed=no":           NotSigned,
		"git+https://e.org/x.git#tag=v1":              NotSigned,
		"x.sig::git+https://e.org/x.git#tag=v1":       NotSigned,
		"hg+https://e.org/x?signed":                   NotSigned,
		"x.tar.gz.sig::https://e.org/dl?id=7":         Signed,
		"x.tar.gz::https://e.org/x.tar.gz.sig":        NotSigned,
		"local.sig":                                   Signed,
		"$url/x-$pkgver.tar.gz.sig":                   Signed,
		"${_src}.sig":                                 Signed,
		"${_src}":                                     SignatureUnknown,
		"https://e.org/$_file":                        SignatureUnknown,
		"https://e.org/x$(ext)":                       SignatureUnknown,
		"https://e.org/x`ext`":                        SignatureUnknown,
		"https://e.org/${_f/.sig/}.tar.gz":            NotSigned,
		"git+$url?signed#tag=$pkgver":                 Signed,
		"git+$url.git#tag=$pkgver":                    NotSigned,
		"git+$url":                                    SignatureUnknown,
		"git+https://e.org/x.git?$_query#tag=1":       SignatureUnknown,
		"git+https://e.org/${_n:?$_e}.git#tag=1":      NotSigned,
		"$_repo?signed#tag=v1":                        SignatureUnknown,
		"git+https://e.org/${pkgname#x?}.git#tag=$_t": NotSigned,
	} {
		if got := SourceSignature(entry); got != want {
			t.Errorf("SourceSignature(%q) = %v, want %v", entry, got, want)
		}
	}
}

// The name says which file a signature is for.
func TestSourceName654(t *testing.T) {
	for entry, want := range map[string]string{
		"https://e.org/a/x-1.tar.xz.sig":                         "x-1.tar.xz",
		"n.tar.gz.asc::https://e.org/dl":                         "n.tar.gz",
		"https://e.org/${pkgname/-selinux}-${pkgver}.tar.gz.sig": "${pkgname/-selinux}-${pkgver}.tar.gz",
		"git+https://e.org/coreutils.git?signed#tag=v1":          "coreutils",
		"git+https://e.org/linux-rt/#tag=v1?signed":              "linux-rt",
		"$_n::git+https://e.org/x.git?signed#tag=${pkgver/./_}":  "$_n",
		"${x/a::b/c}.tar.gz.sig":                                 "${x/a::b/c}.tar.gz",
		"https://e.org/x.tar.sign":                               "x.tar",
	} {
		if got := parseSource(entry).Name; got != want {
			t.Errorf("name of %q = %q, want %q", entry, got, want)
		}
	}
}

func TestExpandBraces654(t *testing.T) {
	for word, want := range map[string][]string{
		"x":                      {"x"},
		"x{,.sig}":               {"x", "x.sig"},
		"x.tar.{xz,sign}":        {"x.tar.xz", "x.tar.sign"},
		"l_{a.ppm,b.pbm}{,.sig}": {"l_a.ppm", "l_a.ppm.sig", "l_b.pbm", "l_b.pbm.sig"},
		"x{a,b{c,d}}y":           {"xay", "xbcy", "xbdy"},
		"${x}{,.asc}":            {"${x}", "${x}.asc"},
		"${x:-{a,b}}":            {"${x:-{a,b}}"},
		"x{a}":                   {"x{a}"},
		"x{a}{b,c}":              {"x{a}b", "x{a}c"},
		"x{1..3}":                {"x{1..3}"},
		"x{a,b":                  {"x{a,b"},
		"x{${a,,},b}":            {"x${a,,}", "xb"},
	} {
		got, ok := expandBraces(word)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("expandBraces(%q) = %q, %v; want %q", word, got, ok, want)
		}
	}
}

// The PKGBUILD is not trusted: braces that double 5,000 times are given
// up on, and the entry counts as one that cannot be read.
func TestExpandBracesBounded654(t *testing.T) {
	bomb := strings.Repeat("{a,b}", 5000)
	if words, ok := expandBraces(bomb); ok || words != nil {
		t.Fatalf("expanded to %d words", len(words))
	}
	got := readSources(parsePKGBUILDFile("source=(" + bomb + ")"))
	if len(got) != 1 || got[0].Signature != SignatureUnknown || got[0].Line != 1 {
		t.Fatalf("got %d sources, want one unknown at line 1", len(got))
	}
}

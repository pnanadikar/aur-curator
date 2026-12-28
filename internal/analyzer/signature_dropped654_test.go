package analyzer

import (
	"context"
	"strings"
	"testing"
)

const (
	keys654   = "\nvalidpgpkeys=('4F3BA9AB6D1F8D683DC2DFB56AD860EED4598027')"
	unsure654 = "array_unreadable: source: cannot tell if a signature was dropped: see Help, Review findings"
	none654   = "pgp_removed: PGP signature check removed (source): no signed source is left"
)

// pgp654 runs every analyzer on an update and returns its findings about
// PGP or an unreadable array, as "category: summary @ location".
func pgp654(t *testing.T, old, new string) []string {
	t.Helper()
	findings, err := New().Run(context.Background(), loaded484(old, new))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range findings {
		switch f.Category {
		case CategoryPGPRemoved, CategoryPGPKeyChanged, CategoryArrayUnreadable:
			got = append(got, f.Category+": "+f.Summary+" @ "+f.Location)
		}
	}
	return got
}

// The updates marked "real" are the source arrays of AUR commits.
func TestSignatureDropped654(t *testing.T) {
	const removed = "pgp_removed: PGP signature check removed (source): "
	for _, tc := range []struct {
		name     string
		old, new string
		want     []string
	}{
		// Dropped: the issue's updates.
		{"the issue: .sig dropped, new version",
			"pkgver=1\nsource=(\"https://x.org/x-$pkgver.tar.gz\" \"https://x.org/x-$pkgver.tar.gz.sig\")" + keys654,
			"pkgver=2\nsource=(\"https://x.org/x-$pkgver.tar.gz\")" + keys654,
			[]string{none654 + " @ PKGBUILD:2"}},
		{"dropped from {,.sig}",
			"source=(https://x.org/x-$pkgver.tar.gz{,.sig})" + keys654,
			"source=(https://x.org/x-$pkgver.tar.gz)" + keys654,
			[]string{none654 + " @ PKGBUILD:1"}},
		{"?signed dropped",
			"source=(git+https://x.org/x.git?signed#tag=v1)" + keys654,
			"source=(git+https://x.org/x.git#tag=v2)" + keys654,
			[]string{none654 + " @ PKGBUILD:1"}},
		{"signature and keys both dropped: one finding",
			"source=(https://x.org/x-1.tar.gz{,.sig})" + keys654,
			"source=(https://x.org/x-1.tar.gz)",
			[]string{"pgp_removed: PGP key verification removed (validpgpkeys); signature check removed (source): no signed source is left @ PKGBUILD"}},
		{"keys dropped, signature kept: as before",
			"source=(x{,.sig})" + keys654, "source=(x{,.sig})",
			[]string{"pgp_removed: PGP key verification removed (validpgpkeys) @ PKGBUILD"}},
		{"never had keys",
			"source=(x-1.tar.gz{,.sig})", "source=(x-1.tar.gz)",
			[]string{none654 + " @ PKGBUILD:1"}},
		{"downloaded still, but no longer as a signature",
			"source=(https://x.org/x.tar.gz{,.sig})" + keys654,
			"source=(https://x.org/x.tar.gz\n  s.txt::https://x.org/x.tar.gz.sig)" + keys654,
			[]string{none654 + " @ PKGBUILD:1"}},
		{"?raw=1 after .sig",
			"source=(https://x.org/x.tar.gz{,.sig})" + keys654,
			"source=(https://x.org/x.tar.gz{,.sig?raw=1})" + keys654,
			[]string{none654 + " @ PKGBUILD:1"}},
		{"every source gone", "source=(x{,.sig})" + keys654, "pkgver=1" + keys654,
			[]string{none654 + " @ PKGBUILD"}},
		{"real (binutils): a signed tarball becomes an unsigned git source",
			"source=(https://ftp.gnu.org/gnu/binutils/binutils-${pkgver}.tar.xz{,.sig})" + keys654,
			"source=(git+https://sourceware.org/git/binutils-gdb.git#commit=${_commit})" + keys654,
			[]string{none654 + " @ PKGBUILD:1"}},

		// Dropped, with others still signed.
		{"real (gcc): one of several",
			"source=(https://e.org/gcc-${pkgver}.tar.xz{,.sig}\n  https://e.org/mpc-${_mpcver}.tar.gz{,.sig})" + keys654,
			"source=(https://e.org/gcc-${pkgver}.tar.xz{,.sig}\n  https://e.org/mpc-${_mpcver}.tar.gz)" + keys654,
			[]string{removed + "mpc-${_mpcver}.tar.gz @ PKGBUILD:2"}},
		{"two of three, new versions",
			"source=(a-1.tar.gz{,.sig} b-1.tar.gz{,.sig} c-1.tar.gz{,.sig})" + keys654,
			"source=(a-2.tar.gz{,.sig}\nb-2.0.tar.gz\nc-2.tar.gz)" + keys654,
			[]string{removed + "b-2.0.tar.gz, c-2.tar.gz @ PKGBUILD:2"}},
		{"numbered patches: the exact file",
			"source=(bash52-001{,.sig} bash52-002{,.sig} bash52-003{,.sig})" + keys654,
			"source=(bash52-001{,.sig}\nbash52-002\nbash52-003{,.sig})" + keys654,
			[]string{removed + "bash52-002 @ PKGBUILD:2"}},
		{"one architecture's",
			"source_x86_64=(n::https://e.org/a{,.sig})\nsource_aarch64=(n.tar::https://e.org/b n.tar.sig::https://e.org/b.sig)\nsource_i686=(n.tar::https://e.org/c n.tar.sig::https://e.org/c.sig)" + keys654,
			"source_x86_64=(n::https://e.org/a{,.sig})\nsource_aarch64=(n.tar::https://e.org/b)\nsource_i686=(n.tar::https://e.org/c n.tar.sig::https://e.org/c.sig)" + keys654,
			[]string{removed + "n.tar @ PKGBUILD:2"}},
		{"real (gcc): a signed source swapped for an unsigned download",
			"source=(https://e.org/gcc-${pkgver}.tar.xz{,.sig}\n  https://e.org/mpc-1.tar.gz{,.sig})" + keys654,
			"source=(git+https://e.org/gcc.git#commit=${_commit}\n  https://e.org/mpc-1.tar.gz{,.sig})" + keys654,
			[]string{removed + "gcc-${pkgver}.tar.xz is gone, new source gcc is not signed @ PKGBUILD:1"}},
		{"moved to source without its signature",
			"source=(a{,.sig})\nsource_x86_64=(x{,.sig})", "source=(a{,.sig}\nx)",
			[]string{removed + "x @ PKGBUILD:2"}},
		{"a swap names the file, not the signature",
			"source=(a{,.sig} https://e.org/linux.tar.{xz,sign})", "source=(a{,.sig}\nhttps://evil.example/k.tgz)",
			[]string{removed + "linux.tar.xz is gone, new source k.tgz is not signed @ PKGBUILD:2"}},

		// Harmless: a signature that moved, was renamed, or went with its
		// source.
		{"new version", "source=(https://e.org/x-1.9.tar.gz{,.sig})", "source=(https://e.org/x-1.10.1.tar.gz{,.sig})", nil},
		{".asc to .sig, .gz to .xz", "source=(a{,.sig} x-1.tar.gz{,.asc})", "source=(a{,.sig} x-1.tar.xz{,.sig})", nil},
		{"braces written out", "source=(a{,.sig} x-1.tar.{xz,sign})", "source=(a{,.sig} x-1.tar.xz x-1.tar.sign)", nil},
		{"$x written ${x}", "source=(a{,.sig} $n-$v.tgz{,.sig})", "source=(a{,.sig} $n-$v.tgz ${n}-$v.tgz.sig)", nil},
		{"real (dropbox): source_x86_64 to source, i686 dropped",
			"source_x86_64=(https://e.org/d.x86_64-$pkgver.tar.gz{,.asc})\nsource_i686=(https://e.org/d.x86-205.4.tar.gz{,.asc})" + keys654,
			"source=(https://e.org/d.x86_64-$pkgver.tar.gz{,.asc})" + keys654, nil},
		{"source to source_x86_64", "source=(b{,.sig} x{,.sig})", "source=(b{,.sig})\nsource_x86_64=(x{,.sig})", nil},
		{"real (linux-libre): no patch file in a new major version",
			"source=(https://e.org/linux-${_base}.tar.xz{,.sign} https://e.org/patch-${_base}-${pkgver}.xz{,.sign})" + keys654,
			"source=(https://e.org/linux-${_base}.tar.xz{,.sign} fix.patch)" + keys654, nil},
		{"real (linux-rt): tarballs and signatures become one signed git source",
			"source=(https://e.org/linux-${_pkgver}.tar.{xz,sign} https://e.org/patch-${_pkgver}.patch.{xz,sign})" + keys654,
			"source=(git+https://e.org/linux-rt#tag=v${pkgver}?signed)" + keys654, nil},
		{"a new unsigned download beside signed ones", "source=(a{,.sig})", "source=(a{,.sig} https://e.org/b)", nil},
		{"one signed source for another, and a new download",
			"source=(a{,.sig} b{,.sig})", "source=(a{,.sig} c{,.sig} https://e.org/d)", nil},
		{"never signed", "source=(https://e.org/a-1)" + keys654, "source=(https://e.org/b-2)" + keys654, nil},
		{"Import", "", "source=(https://e.org/a)\n", nil},

		// Not in the text: never called removed.
		{"real (librewolf-bin): the signature is in a variable",
			"source_x86_64=(\"${_path}\" \"$n-$v.tar.xz.sig\")" + keys654,
			"source_x86_64=(\"${_path}\"\n\"${_path_sig}\")" + keys654,
			[]string{unsure654 + " @ PKGBUILD:2"}},
		{"real (xen): the sources are in another array",
			"source=(https://e.org/xen-$pkgver.tar.gz{,.sig})" + keys654,
			"_source=(https://e.org/xen-$pkgver.tar.gz{,.sig})\nsource=(\"${_source[@]}\" \"${_patches[@]}\")" + keys654,
			[]string{unsure654 + " @ PKGBUILD:2"}},
		{"a signature whose name matches no source as text",
			"source=(a{,.sig} x-$pkgver.tgz{,.sig})", "source=(a{,.sig} x-$pkgver.tgz\nx-1.2.tgz.sig)",
			[]string{unsure654 + " @ PKGBUILD:2"}},
		{"a swap for a variable, others signed",
			"source=(a{,.sig} https://e.org/x.tgz{,.sig})", "source=(a{,.sig}\nhttps://e.org/$_f)",
			[]string{unsure654 + " @ PKGBUILD:2"}},
		{"a variable that was there before hides nothing",
			"source=(\"$_extra\" x{,.sig})", "source=(\"$_extra\" x)", []string{none654 + " @ PKGBUILD:1"}},
		{"a new variable, nothing lost", "source=(x{,.sig})", "source=(x{,.sig} \"$_extra\")", nil},
		{"cannot tell, and the keys are gone: one finding",
			"source=(x{,.sig})" + keys654, "source=(\"$_x\")",
			[]string{"pgp_removed: PGP key verification removed (validpgpkeys) @ PKGBUILD"}},
		{"source itself unreadable: that finding only",
			"source=(x{,.sig})" + keys654, "source=(x; )" + keys654,
			[]string{"array_unreadable: source: could not read line 1; findings for it may be missing. Check the diff. @ PKGBUILD:1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := pgp654(t, tc.old, tc.new)
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

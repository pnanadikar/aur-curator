package analyzer

import "testing"

// #655: whether makepkg checks any signature, for a whole PKGBUILD.
func TestSourcesSigned655(t *testing.T) {
	for _, tc := range []struct {
		name, text, arch string
		want             Signature
	}{
		{"real (python310, d4a76ea2): nothing signed", `source=("https://www.python.org/ftp/python/${pkgver%rc*}/Python-${pkgver}.tar.xz")` + "\n", "x86_64", NotSigned},
		{"real (python310, now): the signature is commented out", "source=(\n\thttps://www.python.org/ftp/python/${pkgver%%[a-z]*}/Python-${pkgver}.tar.xz #{,.asc}\n\tEXTERNALLY-MANAGED\n)\n", "x86_64", NotSigned},
		{"real (kgamma): signed", "source=(https://download.kde.org/stable/plasma/$_dirver/$pkgname-$pkgver.tar.xz{,.sig})\n", "x86_64", Signed},
		{"real (tor-browser-bin): signed for this architecture", `source_x86_64=("${_urlbase}/${_appname}-${_tag_x86_64}-${pkgver}.tar.xz"{,.asc})` + "\nsource=(\"${_appname}.png\")\n", "x86_64", Signed},
		{"real (librewolf-bin): in a variable", `source=("$pkgname.desktop")` + "\n" + `source_x86_64=("${_uploadpath_x86_64}" "${_uploadpath_sig_x86_64}")` + "\n", "x86_64", SignatureUnknown},
		{"no sources", "pkgname=x\n", "x86_64", NotSigned},
		{"signed git", "source=('git+https://e.org/x.git#tag=v1?signed')\n", "x86_64", Signed},
		{"signed beside a variable", "source=(\"$_a\" x.tar.sig \"$_b\")\n", "x86_64", Signed},
		{"signed for another architecture only", "source_aarch64=(x.tar{,.sig})\nsource_x86_64=(y.tar)\n", "x86_64", NotSigned},
		{"a variable for another architecture only", "source_aarch64=(\"$_a\")\nsource_x86_64=(y.tar)\n", "x86_64", NotSigned},
		{"plain source signed, this architecture's not", "source=(x.tar.sig)\nsource_x86_64=(y.tar)\n", "x86_64", Signed},
		{"source cannot be read", "source=(x.tar <(y))\n", "x86_64", SignatureUnknown},
		{"source cannot be read, this architecture's signed", "source=(x.tar <(y))\nsource_x86_64=(y.sig)\n", "x86_64", Signed},
		{"another architecture's cannot be read", "source_aarch64=(x.tar <(y))\nsource=(x.tar)\n", "x86_64", NotSigned},
		{"another array cannot be read", "depends=(x <(y))\nsource=(x.tar)\n", "x86_64", NotSigned},
		{"unknown machine, nothing signed", "source_aarch64=(x.tar)\nsource=(y.tar)\n", "", NotSigned},
		{"unknown machine, plain source signed", "source_aarch64=(x.tar)\nsource=(y.sig)\n", "", Signed},
		{"unknown machine, one architecture signed", "source_aarch64=(x.sig)\nsource=(y.tar)\n", "", SignatureUnknown},
		{"unknown machine, one architecture cannot be read", "source_aarch64=(<(y))\nsource=(y.tar)\n", "", SignatureUnknown},
	} {
		if got := SourcesSigned(tc.text, tc.arch); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMakepkgArch655(t *testing.T) {
	for goarch, want := range map[string]string{"amd64": "x86_64", "arm64": "aarch64", "riscv64": "", "386": ""} {
		if got := makepkgArch(goarch); got != want {
			t.Errorf("%s: %q, want %q", goarch, got, want)
		}
	}
}

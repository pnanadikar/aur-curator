package analyzer

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// signatureLoss is what an update did to the signatures in source
// (analyzer-specs.md § pgp_removed).
type signatureLoss struct {
	// Detail names what lost its signature; "" when nothing did.
	Detail string
	Line   int
	// Unsure: a new entry cannot be read as text and may be the
	// signature, so nothing may be called removed.
	Unsure bool
}

// signatureDropped compares the signatures in source of the old and new
// PKGBUILD (#654). Counting them is not enough: a package may drop a
// signed source for good reasons (the kernel's patch file, absent from a
// new major version). So a signature is lost when
//   - none is left;
//   - a file is still a source and its signature is not; or
//   - a signed source is gone, fewer are signed, and there is a new
//     download without a signature: a swapped source.
func signatureDropped(oldFile, newFile pkgbuildFile) signatureLoss {
	before, after := sourceSet(readSources(oldFile)), sourceSet(readSources(newFile))
	oldSigned, newSigned := before.signed(), after.signed()
	if len(oldSigned) == 0 {
		return signatureLoss{}
	}
	if slices.ContainsFunc(newFile.Unreadable, func(u unreadableArray) bool { return u.Name == "source" }) {
		return signatureLoss{} // array_unreadable reports it
	}

	// The files whose signature went, and the signed sources that went
	// altogether.
	var bare []sourceEntry
	var gone []sourceEntry
	for _, s := range oldSigned {
		files := after.filesLike(s)
		switch {
		case len(files) == 0:
			gone = append(gone, s)
		case !slices.ContainsFunc(files, after.covered):
			bare = append(bare, files[0])
		}
	}

	loss := signatureLoss{}
	added := after.newDownload(before)
	switch {
	case len(newSigned) == 0:
		loss.Detail = "no signed source is left"
		loss.Line = firstLine(bare, added, after)
	case len(bare) > 0:
		var names []string
		for _, f := range bare {
			if !slices.Contains(names, f.Name) {
				names = append(names, f.Name)
			}
		}
		loss.Detail = strings.Join(names, ", ")
		loss.Line = bare[0].Line
	case len(gone) > 0 && len(newSigned) < len(oldSigned) && len(added) > 0:
		loss.Detail = fmt.Sprintf("%s is gone, new source %s is not signed", before.fileName(gone[0]), added[0].Name)
		loss.Line = added[0].Line
	default:
		return signatureLoss{}
	}
	if e, ok := after.unreadSince(before); ok {
		return signatureLoss{Unsure: true, Line: e.Line}
	}
	return loss
}

// signatureFile reports whether e is a .sig, .sign or .asc file, rather
// than a source of its own.
func (e sourceEntry) signatureFile() bool { return e.Signature == Signed && !e.Git }

// download reports whether e comes from elsewhere than the package's own
// repository.
func (e sourceEntry) download() bool { return e.Git || strings.Contains(e.Text, "://") }

// firstLine is the line of the first entry in lists; 0 when there is none.
func firstLine(lists ...[]sourceEntry) int {
	for _, l := range lists {
		if len(l) > 0 {
			return l[0].Line
		}
	}
	return 0
}

// sourceSet is every source of one PKGBUILD.
type sourceSet []sourceEntry

// signed returns the entries with a signature, each once.
func (s sourceSet) signed() []sourceEntry {
	var out []sourceEntry
	for _, e := range s {
		same := func(o sourceEntry) bool { return o.Text == e.Text && o.Arch == e.Arch }
		if e.Signature == Signed && !slices.ContainsFunc(out, same) {
			out = append(out, e)
		}
	}
	return out
}

// covered reports whether file has a signature in s: its own ?signed, or a
// signature file makepkg would check it with.
func (s sourceSet) covered(file sourceEntry) bool {
	if file.Git {
		return file.Signature == Signed
	}
	return slices.ContainsFunc(s, func(e sourceEntry) bool {
		return e.signatureFile() && sameArch(e, file) && exactName(e.Name) == exactName(file.Name)
	})
}

// filesLike returns the files of s that are what the signed entry signs:
// those of the same name, else those of the same name but for the version.
func (s sourceSet) filesLike(signed sourceEntry) []sourceEntry {
	for _, key := range []func(string) string{exactName, anyVersion} {
		var out []sourceEntry
		for _, f := range s {
			if !f.signatureFile() && sameArch(f, signed) && key(f.Name) == key(signed.Name) {
				out = append(out, f)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// newDownload returns the downloads of s without a signature that before
// has no file for, whatever the version or architecture.
func (s sourceSet) newDownload(before sourceSet) []sourceEntry {
	var out []sourceEntry
	for _, f := range s {
		known := func(o sourceEntry) bool {
			return !o.signatureFile() && anyVersion(o.Name) == anyVersion(f.Name)
		}
		if !f.signatureFile() && f.download() && !s.covered(f) && !slices.ContainsFunc(before, known) {
			out = append(out, f)
		}
	}
	return out
}

// unreadSince returns the first entry of s, not in before, that may be the
// signature that seems lost: one whose text does not say whether it is
// signed, or a signature file whose name matches no source ("x-1.2.tar.gz"
// and "x-$pkgver.tar.gz.sig").
func (s sourceSet) unreadSince(before sourceSet) (sourceEntry, bool) {
	for _, e := range s {
		if slices.ContainsFunc(before, func(o sourceEntry) bool { return o.Text == e.Text }) {
			continue
		}
		signs := func(f sourceEntry) bool {
			return !f.signatureFile() && sameArch(e, f) && exactName(f.Name) == exactName(e.Name)
		}
		if e.Signature == SignatureUnknown || e.signatureFile() && !slices.ContainsFunc(s, signs) {
			return e, true
		}
	}
	return sourceEntry{}, false
}

// fileName is the name of the file signed signs, as s has it: "x.tar.xz"
// for "x.tar.sign".
func (s sourceSet) fileName(signed sourceEntry) string {
	if files := s.filesLike(signed); len(files) > 0 {
		return files[0].Name
	}
	return signed.Name
}

// sameArch reports whether makepkg can use a and b in one build: source is
// used on every architecture, source_x86_64 only there.
func sameArch(a, b sourceEntry) bool {
	return a.Arch == b.Arch || a.Arch == "" || b.Arch == ""
}

var (
	// compressionRe are the endings makepkg tries after the name of a
	// signature file: x.tar.sign signs x.tar.xz.
	compressionRe = regexp.MustCompile(`\.(gz|bz2|xz|lrz|lzo|Z|zst)$`)
	bareVarRe     = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`)
	versionRe     = regexp.MustCompile(`[0-9]+([._-]?[0-9]+)*`)
)

// exactName is a file name to compare: without its compression, and with
// $x written as ${x}.
func exactName(name string) string {
	return bareVarRe.ReplaceAllString(compressionRe.ReplaceAllString(name, ""), "$${$1}")
}

// anyVersion is exactName with every version number the same.
func anyVersion(name string) string {
	return versionRe.ReplaceAllString(exactName(name), "0")
}

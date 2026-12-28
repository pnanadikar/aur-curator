package analyzer

import (
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// This file says which source entries have a PGP signature makepkg
// checks, from the text alone (analyzer-specs.md § Signed Sources, #654).

// Signature is whether makepkg checks a signature for a source entry.
type Signature int

const (
	// NotSigned is an entry makepkg checks no signature with.
	NotSigned Signature = iota
	// Signed is a .sig, .sign or .asc file, or a git source with ?signed.
	Signed
	// SignatureUnknown is an entry whose text does not say: the part that
	// decides is a variable or $(…).
	SignatureUnknown
)

// SourceSignature applies makepkg's rule (libmakepkg's
// integrity/verify_signature.sh and util/source.sh, the same in 6.0.2 and
// 7) to one source entry, its braces already expanded. A git source is
// signed when its query is "signed", before or after the #fragment; any
// other when its file name ends in .sig, .sign or .asc. That name is the
// part before "::", else all that follows the last "/": "x.sig?raw=1" is
// not a signature.
func SourceSignature(entry string) Signature {
	s := parseSource(entry)
	return s.Signature
}

// sourceEntry is one source, after brace expansion.
type sourceEntry struct {
	Text      string // the entry, as written but for its braces
	Arch      string // of the source array; "" for source itself
	Line      int
	Signature Signature
	Git       bool
	// Name is the file's name. For a signature file, that of the file it
	// signs: the ending is left out.
	Name string
}

// parseSource reads one entry; Arch and Line are the caller's to set.
func parseSource(text string) sourceEntry {
	e := sourceEntry{Text: text}
	url := text
	if i := indexOutside(text, "::"); i >= 0 {
		e.Name, url = text[:i], text[i+2:]
	}
	proto := sourceProtocol(url)
	e.Git = proto == "git"

	if e.Name == "" {
		path := url
		switch proto {
		case "git", "bzr", "fossil", "hg", "svn":
			for _, sep := range []string{"#", "?"} {
				if i := indexOutside(path, sep); i >= 0 {
					path = path[:i]
				}
			}
			path = strings.TrimSuffix(path, "/")
		}
		e.Name = path[lastSlash(path)+1:]
		if e.Git {
			e.Name = strings.TrimSuffix(e.Name, ".git")
		}
	}

	if e.Git || strings.HasPrefix(url, "$") {
		if q := sourceQuery(url); q == "signed" && e.Git {
			e.Signature = Signed
			return e
		} else if q == "signed" || strings.ContainsAny(q, "$`") {
			// "$_repo?signed" is signed if $_repo is a git URL.
			e.Signature = SignatureUnknown
			return e
		}
	}
	if e.Git {
		// "git+$url" may bring a query with it. A variable after "#" is a
		// tag or commit.
		if indexOutside(url, "#") < 0 && endsInExpansion(url) {
			e.Signature = SignatureUnknown
		}
		return e
	}
	for _, ext := range []string{".sig", ".sign", ".asc"} {
		if name, ok := strings.CutSuffix(e.Name, ext); ok {
			e.Name, e.Signature = name, Signed
			return e
		}
	}
	if endsInExpansion(e.Name) {
		e.Signature = SignatureUnknown
	}
	return e
}

// sourceProtocol is makepkg's get_protocol: "git" for git://… and
// git+https://…, "" for a file of the package's own. "git+$url" has no
// "://" in its text and is git too.
func sourceProtocol(url string) string {
	proto, _, remote := strings.Cut(url, "://")
	proto, _, plus := strings.Cut(proto, "+")
	if !remote && !plus {
		return ""
	}
	return proto
}

// sourceQuery is makepkg's get_uri_query: from the first "?" to the last
// "#" after it.
func sourceQuery(url string) string {
	i := indexOutside(url, "?")
	if i < 0 {
		return ""
	}
	q := url[i+1:]
	if j := strings.LastIndexByte(q, '#'); j >= 0 {
		q = q[:j]
	}
	return q
}

// readSources returns the sources of every readable source array, each
// brace alternative ("{,.sig}", "{xz,sign}") as its own entry.
func readSources(f pkgbuildFile) []sourceEntry {
	var out []sourceEntry
	for _, arr := range f.arraysNamed("source") {
		for _, v := range arr.values() {
			words, ok := expandBraces(v.Value)
			if !ok {
				out = append(out, sourceEntry{Text: v.Value, Arch: arr.Arch, Line: v.Line, Signature: SignatureUnknown, Name: v.Value})
				continue
			}
			for _, w := range words {
				e := parseSource(w)
				e.Arch, e.Line = arr.Arch, v.Line
				out = append(out, e)
			}
		}
	}
	return out
}

// MachineArch is the architecture makepkg builds for on this machine, from
// the one aur-curator was built for; "" when makepkg's name for it is not
// known. makepkg's own setting is in makepkg.conf, a shell file.
func MachineArch() string { return makepkgArch(runtime.GOARCH) }

// makepkgArch is makepkg's name for one of Go's architectures.
func makepkgArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	}
	return ""
}

// SourcesSigned says whether makepkg checks any signature when it builds
// pkgbuild on arch (analyzer-specs.md § Signed Sources, A Whole PKGBUILD,
// #655): Signed when a source is, NotSigned when none is, and
// SignatureUnknown when the text does not say. Only source and arch's own
// source_<arch> count. With arch "" all do, and a signature in a
// source_<arch> does not say that it is this machine's.
func SourcesSigned(pkgbuild, arch string) Signature {
	f := parsePKGBUILDFile(pkgbuild)
	counts := func(a string) bool { return a == "" || arch == "" || a == arch }
	answer := NotSigned
	for _, u := range f.Unreadable {
		if u.Name == "source" && counts(u.Arch) {
			answer = SignatureUnknown
		}
	}
	for _, e := range readSources(f) {
		switch {
		case !counts(e.Arch) || e.Signature == NotSigned:
		case e.Signature == Signed && (e.Arch == "" || e.Arch == arch):
			return Signed
		default:
			answer = SignatureUnknown
		}
	}
	return answer
}

// maxBraceWords bounds expandBraces: a few "{a,b}" in a row double the
// words each time, and the PKGBUILD is not trusted.
const maxBraceWords = 256

// expandBraces expands bash's comma braces ("x{,.sig}" to "x" and
// "x.sig"), nested ones too, leaving ${…} and the other expansions alone.
// ok is false when there would be more than maxBraceWords.
func expandBraces(word string) (words []string, ok bool) {
	todo := []string{word}
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		alts := firstBrace(s)
		if alts == nil {
			words = append(words, s)
		}
		slices.Reverse(alts)
		todo = append(todo, alts...)
		if len(words)+len(todo) > maxBraceWords {
			return nil, false
		}
	}
	return words, true
}

// firstBrace returns s once for each alternative of its first comma brace;
// nil when it has none.
func firstBrace(s string) []string {
	for i := 0; i < len(s); i = nextChar(s, i) {
		if s[i] != '{' {
			continue
		}
		depth, start := 0, i+1
		var parts []string
		for j := i + 1; j < len(s) && depth >= 0; j = nextChar(s, j) {
			switch {
			case s[j] == '{':
				depth++
			case s[j] == ',' && depth == 0:
				parts = append(parts, s[start:j])
				start = j + 1
			case s[j] == '}' && depth > 0:
				depth--
			case s[j] == '}':
				depth = -1
				if parts == nil {
					break // "{x}" is literal
				}
				parts = append(parts, s[start:j])
				for k, p := range parts {
					parts[k] = s[:i] + p + s[j+1:]
				}
				return parts
			}
		}
	}
	return nil
}

// nextChar is the offset after the character at i, or after the whole
// expansion that starts there: $name, ${…}, $(…), `…`.
func nextChar(s string, i int) int {
	if s[i] != '$' && s[i] != '`' {
		return i + 1
	}
	if m := varNameRe.FindString(s[i:]); m != "" {
		return i + len(m)
	}
	end, _ := fileParser{text: s}.scanExpansion(i)
	return end
}

// varNameRe is a variable without braces: $name, $1, $@.
var varNameRe = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*|[0-9@*])`)

// indexOutside is strings.Index, outside expansions: the "/" and "#" of
// ${pkgname/-selinux} and ${x#v} are not the URL's.
func indexOutside(s, sub string) int {
	for i := 0; i < len(s); i = nextChar(s, i) {
		if strings.HasPrefix(s[i:], sub) {
			return i
		}
	}
	return -1
}

// lastSlash is the offset of the last "/" outside expansions, or -1.
func lastSlash(s string) int {
	last := -1
	for i := 0; i < len(s); i = nextChar(s, i) {
		if s[i] == '/' {
			last = i
		}
	}
	return last
}

// endsInExpansion reports whether the last thing in s is an expansion, so
// that its ending is not in the text.
func endsInExpansion(s string) bool {
	expansion := false
	for i := 0; i < len(s); i = nextChar(s, i) {
		expansion = s[i] == '$' || s[i] == '`'
	}
	return expansion
}

package build

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// missingKeyLines are the Build Log's lines for a build stopped by keys
// the user's keyring does not have (#621), without the "aur-curator: "
// prefix: what is missing; how to check a key before importing it,
// strongest evidence first; each missing key, whether the package ships
// it in keys/pgp/ and the command to look at it; how to import it once
// checked; and a brief, for pasting into a search. Every line after the
// first starts with blockMark, so the block stands out from makepkg's
// own lines and copies as one piece. aur-curator never
// reads, imports or fetches a key file itself: importing is the user's
// decision to trust the key.
//
// keys are validpgpkeys, in order; workspace is the build's checkout,
// kept after a failure (#360), so the commands name exactly the files
// that were built; srcinfo is makepkg --printsrcinfo's output.
func missingKeyLines(e *MissingKeysError, keys []string, workspace string, pkg string, srcinfo string) []string {
	lines := []string{
		"validpgpkeys: not in your GnuPG keyring: " + strings.Join(e.Missing, ", "),
		"before importing a key, check that it belongs to whoever signs the sources:",
		"  1. the upstream's own list names the fingerprint (its website, release announcements or published keyring);",
		"  2. or a distribution that packages the same upstream lists it (such as Arch's own keys/pgp/);",
		"  3. a key you already imported for another package was checked then.",
		"  The package's keys/pgp/ and the PKGBUILD's comments come from its author: they help you find a key, they do not confirm it.",
	}
	files := map[string]string{}
	for _, fpr := range e.Missing {
		if f := keyFile(workspace, fpr); f != "" {
			files[fpr] = f
			lines = append(lines, fpr+": in the package as "+relKeyFile(workspace, f)+"; look at it: gpg --show-keys "+shellWord(f))
		} else {
			lines = append(lines, fpr+": not in the package's keys/pgp/")
		}
	}
	for _, fpr := range e.Missing {
		if f, ok := files[fpr]; ok {
			lines = append(lines, fpr+": once checked, import it: gpg --import "+shellWord(f))
		} else {
			lines = append(lines, fpr+": once checked, import it: gpg --recv-keys "+fpr)
		}
	}
	lines = append(lines, "no trust or signing is needed: makepkg accepts a key in validpgpkeys once it is in your keyring")
	lines = append(lines, briefLines(e, keys, pkg, srcinfo)...)
	for i := 1; i < len(lines); i++ {
		lines[i] = blockMark + lines[i]
	}
	return lines
}

// blockMark starts each line of the advice for missing keys: a Latin-1
// character, so every terminal font has it, one column wide (#621).
const blockMark = "» "

// keyFile is the package's keys/pgp/<fingerprint>.asc in workspace (the
// name in upper or lower case), or "" if there is none. Every part of
// the path must be what it says, never a symbolic link: the checkout is
// the PKGBUILD author's, and a link could point the commands at any file
// on the host.
func keyFile(workspace, fpr string) string {
	for _, dir := range []string{"keys", filepath.Join("keys", "pgp")} {
		fi, err := os.Lstat(filepath.Join(workspace, dir))
		if err != nil || !fi.IsDir() {
			return ""
		}
	}
	for _, name := range []string{fpr, strings.ToLower(fpr)} {
		p := filepath.Join(workspace, "keys", "pgp", name+".asc")
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// relKeyFile is f as the package names it: keys/pgp/<file>.
func relKeyFile(workspace, f string) string {
	if r, err := filepath.Rel(workspace, f); err == nil {
		return filepath.ToSlash(r)
	}
	return f
}

// plainWord is a path that needs no quoting in fish or bash.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

// shellWord is s as one word for a command the user copies: as it is
// when it needs no quoting, else in single quotes (the same in fish and
// bash, as long as s has none itself; aur-curator's own paths do not).
func shellWord(s string) string {
	if plainWord.MatchString(s) || strings.Contains(s, "'") {
		return s
	}
	return "'" + s + "'"
}

// briefLines are the brief: the package, its upstream, the sources whose
// signatures makepkg checks, and the keys, missing ones first. All of it
// is from .SRCINFO, written by the PKGBUILD, so each value is cleaned to
// one line.
func briefLines(e *MissingKeysError, keys []string, pkg, srcinfo string) []string {
	info := readSrcinfo(srcinfo)
	version := info.pkgver
	if info.pkgrel != "" {
		version += "-" + info.pkgrel
	}
	if info.epoch != "" {
		version = info.epoch + ":" + version
	}
	head := "package " + pkg
	if version != "" {
		head += " " + version
	}
	if info.url != "" {
		head += ", upstream " + info.url
	}
	signed := "none named in .SRCINFO"
	if len(info.signed) > 0 {
		signed = strings.Join(info.signed, " ")
	}
	lines := []string{
		head,
		"signed sources: " + signed,
		"keys not in your keyring: " + strings.Join(e.Missing, ", "),
	}
	var have []string
	for _, k := range keys {
		if !slices.Contains(e.Missing, k) {
			have = append(have, k)
		}
	}
	if len(have) > 0 {
		lines = append(lines, "keys already in your keyring: "+strings.Join(have, ", "))
	}
	return lines
}

// srcinfoBrief is what the brief takes from .SRCINFO.
type srcinfoBrief struct {
	pkgver, pkgrel, epoch, url string
	// signed are the source entries makepkg checks a signature for: a
	// .sig, .sign or .asc file, or a git source with ?signed.
	signed []string
}

// readSrcinfo reads "key = value" lines, as validPGPKeys does: the
// first pkgver, pkgrel, epoch and url (the pkgbase section's), and every
// source array, architecture-specific ones included.
func readSrcinfo(srcinfo string) srcinfoBrief {
	var b srcinfoBrief
	s := bufio.NewScanner(strings.NewReader(srcinfo))
	for s.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(s.Text()), " = ")
		if !ok {
			continue
		}
		v = sanitize.ForMessage(v)
		switch {
		case k == "pkgver" && b.pkgver == "":
			b.pkgver = v
		case k == "pkgrel" && b.pkgrel == "":
			b.pkgrel = v
		case k == "epoch" && b.epoch == "":
			b.epoch = v
		case k == "url" && b.url == "":
			b.url = v
		case k == "source" || strings.HasPrefix(k, "source_"):
			if signedSource(v) && !slices.Contains(b.signed, v) {
				b.signed = append(b.signed, v)
			}
		}
	}
	return b
}

// signedSource is a source entry whose signature makepkg checks, as
// libmakepkg's integrity/verify_signature.sh decides: a git source whose
// query is "signed", or a file whose name ends in .sig, .sign or .asc.
// The file's name is the part before "::" when there is one, else the
// URL's last path element (get_filename).
func signedSource(entry string) bool {
	name, url := "", entry
	if n, u, ok := strings.Cut(entry, "::"); ok {
		name, url = n, u
	}
	url, _, _ = strings.Cut(url, "#")
	url, query, _ := strings.Cut(url, "?")
	if query == "signed" {
		return true
	}
	if name == "" {
		name = url[strings.LastIndex(url, "/")+1:]
	}
	for _, ext := range []string{".sig", ".sign", ".asc"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

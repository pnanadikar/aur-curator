package build

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// keyAdvice is what the advice on missing keys is made from: the
// package, the build's checkout, makepkg --printsrcinfo's output and the
// keys.
type keyAdvice struct {
	keys buildKeys
	// workspace is the build's checkout, kept after a failure (#360), so
	// the commands name exactly the files that were built.
	workspace string
	pkg       string
	srcinfo   string
}

// signerHints are the hints for a makepkg run that reported unknown public
// keys, by the IDs it printed (#652):
//
//   - an ID that ends a missing key's fingerprint: that key signed. The
//     advice is for it alone;
//   - any other ID, with keys missing: perhaps a subkey of one of them,
//     since a signature by a subkey names only the subkey; or #514's
//     causes. The advice is for every missing key;
//   - any other ID, with none missing: #514's hint.
//
// With IDs of the first two kinds, the advice comes once, for every
// missing key.
//
// None when the PKGBUILD names no keys. The match only chooses the
// advice: makepkg compares whole fingerprints.
func (a keyAdvice) signerHints(ids []string) []Hint {
	if len(a.keys.present)+len(a.keys.missing) == 0 {
		return nil
	}
	var signers, others []string
	for _, id := range ids {
		i := slices.IndexFunc(a.keys.missing, func(fpr string) bool { return strings.HasSuffix(fpr, id) })
		if i < 0 {
			others = append(others, id)
		} else {
			signers = append(signers, a.keys.missing[i])
		}
	}
	var hints []Hint
	if len(signers) > 0 {
		h := Hint{Full: missingSignerHint(signers), Short: missingSignerShort(len(signers))}
		if len(others) == 0 {
			h.Lines = a.lines(signers)
		}
		hints = append(hints, h)
	}
	switch {
	case len(others) == 0:
	case len(a.keys.missing) > 0:
		hints = append(hints, Hint{Full: perhapsMissingHint(others, a.keys), Short: perhapsMissingShort(others, len(a.keys.missing)), Lines: a.lines(a.keys.missing)})
	default:
		hints = append(hints, Hint{Full: staleKeyHint(others, a.keys.present), Short: staleKeyShort(others)})
	}
	return hints
}

// missingSignerHint names the missing keys the signatures are by.
func missingSignerHint(signers []string) string {
	return "signed by a key not in your GnuPG keyring: " + strings.Join(signers, ", ") + " (check it before importing it)"
}

// missingSignerShort is missingSignerHint's short form, for the one row on
// screen; the fingerprints are in the Build Log: three fill a row (#621).
func missingSignerShort(n int) string {
	if n == 1 {
		return "signed by a key not in your keyring: check it, then import it"
	}
	return fmt.Sprintf("signed by %d keys not in your keyring: check them, then import them", n)
}

// perhapsMissingHint explains unknown key IDs that end no missing key's
// fingerprint while keys are missing: all that can be the cause.
func perhapsMissingHint(ids []string, k buildKeys) string {
	s := fmt.Sprintf("unknown public key %s: perhaps a subkey of a key not in your GnuPG keyring (%s; check it before importing it)",
		strings.Join(ids, ", "), strings.Join(k.missing, ", "))
	if len(k.present) > 0 {
		s += fmt.Sprintf(", or your copy of %s is out of date (upstream signs with a newer subkey; check the key, then refresh it: gpg --refresh-keys %s, or the upstream's documented method)",
			strings.Join(k.present, " or "), strings.Join(k.present, " "))
	}
	return s + ", or the file is signed by a key not in validpgpkeys (check the source before trusting it)"
}

// perhapsMissingShort is perhapsMissingHint's short form.
func perhapsMissingShort(ids []string, missing int) string {
	which := "the one"
	if missing > 1 {
		which = fmt.Sprintf("one of %d", missing)
	}
	return fmt.Sprintf("unknown key %s: perhaps %s not in your keyring: check before importing", strings.Join(ids, ", "), which)
}

// lines are the Build Log's advice on the missing keys fprs (#621),
// without the "aur-curator: " prefix: how to check a key before importing
// it, strongest evidence first; each key, whether the package ships it in
// keys/pgp/ and the command to look at it; how to import it once checked;
// and a brief, for pasting into a search. Every line starts with
// blockMark, so the block stands out from makepkg's own lines and copies
// as one piece. aur-curator never reads, imports or fetches a key file
// itself: importing is the user's decision to trust the key.
func (a keyAdvice) lines(fprs []string) []string {
	lines := []string{
		"before importing a key, check that it belongs to whoever signs the sources:",
		"  1. the upstream's own list names the fingerprint (its website, release announcements or published keyring);",
		"  2. or a distribution that packages the same upstream lists it (such as Arch's own keys/pgp/);",
		"  3. a key you already imported for another package was checked then.",
		"  The package's keys/pgp/ and the PKGBUILD's comments come from its author: they help you find a key, they do not confirm it.",
	}
	files := map[string]string{}
	for _, fpr := range fprs {
		if f := keyFile(a.workspace, fpr); f != "" {
			files[fpr] = f
			lines = append(lines, fpr+": in the package as "+relKeyFile(a.workspace, f)+"; look at it: gpg --show-keys "+shellWord(f))
		} else {
			lines = append(lines, fpr+": not in the package's keys/pgp/")
		}
	}
	for _, fpr := range fprs {
		if f, ok := files[fpr]; ok {
			lines = append(lines, fpr+": once checked, import it: gpg --import "+shellWord(f))
		} else {
			lines = append(lines, fpr+": once checked, import it: gpg --recv-keys "+fpr)
		}
	}
	lines = append(lines, "no trust or signing is needed: makepkg accepts a key in validpgpkeys once it is in your keyring")
	lines = append(lines, a.brief(fprs)...)
	for i := range lines {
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

// brief is the package, its upstream, the sources whose signatures
// makepkg checks, the missing keys fprs the advice is on, and the keys in
// the keyring. All of it is from .SRCINFO, written by the PKGBUILD, so
// each value is cleaned to one line.
func (a keyAdvice) brief(fprs []string) []string {
	info := readSrcinfo(a.srcinfo)
	version := info.pkgver
	if info.pkgrel != "" {
		version += "-" + info.pkgrel
	}
	if info.epoch != "" {
		version = info.epoch + ":" + version
	}
	head := "package " + a.pkg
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
		"keys not in your keyring: " + strings.Join(fprs, ", "),
	}
	if len(a.keys.present) > 0 {
		lines = append(lines, "keys already in your keyring: "+strings.Join(a.keys.present, ", "))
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

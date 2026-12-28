package pgpkeys

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pramod/aur-curator/internal/analyzer"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// lookupTimeout is how long all of a package's lookups may take together:
// gpg answers in milliseconds, so more means it is stuck on a lock or a
// daemon.
const lookupTimeout = 10 * time.Second

// Files reads a file of a package at a commit; git.Provider is one.
type Files interface {
	FileAtCommit(ctx context.Context, pkg domain.PackageName, commit, path string) (string, error)
}

// Key is one entry of validpgpkeys.
type Key struct {
	// Text is the entry as the PKGBUILD writes it: the maintainer's text,
	// to show escaped.
	Text string
	// Literal reports a full fingerprint. Anything else, such as a
	// variable, is not looked up: its value is known only to the build.
	Literal bool
	// Info is what the keyring has; its State is Unknown when the key was
	// not looked up, because it is not Literal or the keyring could not
	// be read.
	Info Info
}

// Report is the keys one PKGBUILD names, and whether they are used.
type Report struct {
	Commit string
	Keys   []Key
	// Unreadable are the first lines of validpgpkeys assignments that
	// could not be read, so their keys are not in Keys.
	Unreadable []int
	// NothingSigned: no source is signed, so makepkg checks no signature
	// and the keys do nothing (#655).
	NothingSigned bool
	// SigningUnknown: the PKGBUILD's text does not say whether a source is
	// signed. Neither this nor NothingSigned is set when one is.
	SigningUnknown bool
	// ReadErr is the PKGBUILD not read; nothing else is set then.
	ReadErr error
	// KeyringErr is the keyring not read. The keys looked up before it
	// failed keep their Info.
	KeyringErr error
}

// Missing reports whether the keyring lacks one of the keys.
func (r Report) Missing() bool {
	for _, k := range r.Keys {
		if k.Info.State == Missing {
			return true
		}
	}
	return false
}

// Usable reports whether makepkg would accept a signature by one of the
// keys as the keyring has it: an expired key's too, with a warning, but
// not a revoked one's, nor one listed by a subkey's fingerprint. Then a
// missing key may never be needed (#652).
func (r Report) Usable() bool {
	for _, k := range r.Keys {
		if k.Info.State == Present || k.Info.State == Expired {
			return true
		}
	}
	return false
}

// Load reads the keys pkg's PKGBUILD names at commit and looks each up in
// kr. It never fails as a whole: a failed read is in the report, beside
// what was read. It does I/O: call it from a tea.Cmd only.
func Load(ctx context.Context, files Files, kr Keyring, pkg domain.PackageName, commit string) Report {
	r := Report{Commit: commit}
	readCtx, readDone := git.GitTimeoutCtx(ctx)
	defer readDone()
	text, err := files.FileAtCommit(readCtx, pkg, commit, "PKGBUILD")
	if err != nil {
		r.ReadErr = err
		return r
	}
	read := analyzer.ReadSigningKeys(text)
	r.Unreadable = read.Unreadable
	signed := analyzer.SourcesSigned(text, analyzer.MachineArch())
	r.NothingSigned = signed == analyzer.NotSigned
	r.SigningUnknown = signed == analyzer.SignatureUnknown

	lookCtx, lookDone := context.WithTimeout(ctx, lookupTimeout)
	defer lookDone()
	for _, e := range read.Entries {
		k := Key{Text: e}
		fpr := strings.ToUpper(e) // as the build reads it
		k.Literal = IsFingerprint(fpr)
		if k.Literal && r.KeyringErr == nil {
			k.Info, r.KeyringErr = kr.Lookup(lookCtx, fpr)
			if errors.Is(r.KeyringErr, context.DeadlineExceeded) {
				r.KeyringErr = &KeyringError{Detail: fmt.Sprintf("gpg did not answer in %s", lookupTimeout), Err: r.KeyringErr}
			}
		}
		r.Keys = append(r.Keys, k)
	}
	return r
}

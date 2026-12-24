package pgpkeys

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pramod/aur-curator/internal/procgroup"
	"github.com/pramod/aur-curator/internal/sanitize"
)

// State is what the user's keyring says about a key.
type State int

const (
	// Unknown is the zero value: not looked up.
	Unknown State = iota
	// Present is a key in the keyring.
	Present
	// Missing is a key gpg says the keyring does not have.
	Missing
	// Expired is in the keyring, past its expiry date. makepkg accepts
	// its signatures, with a warning.
	Expired
	// Revoked is in the keyring, withdrawn by its owner. makepkg refuses
	// its signatures.
	Revoked
	// Subkey is the fingerprint of a subkey, not of the key it belongs
	// to. makepkg compares signatures with the main key's fingerprint, so
	// it refuses them.
	Subkey
)

// Info is one key as the user's keyring has it.
type Info struct {
	State State
	// UserID is the key's name in the keyring, "Name <address>"; "" when
	// the key is missing or has none. It is text whoever made the key
	// chose: show it escaped.
	UserID string
	// Primary is the fingerprint of the key a Subkey belongs to.
	Primary string
}

// Keyring looks keys up in the user's keyring.
type Keyring interface {
	// Lookup says what the keyring has for fpr, a full fingerprint. A
	// missing key is an answer (Missing), not an error: an error means
	// the keyring could not be read, so nothing is known about the key.
	Lookup(ctx context.Context, fpr string) (Info, error)
}

// GnuPG is the user's own GnuPG, whatever it keeps keys in: a classic
// keybox or keyboxd.
type GnuPG struct{}

// fingerprintRE is a full OpenPGP v4 fingerprint, the only form makepkg
// accepts in validpgpkeys.
var fingerprintRE = regexp.MustCompile(`^[0-9A-F]{40}$`)

// IsFingerprint reports whether s is a full fingerprint in upper case,
// safe to pass to gpg.
func IsFingerprint(s string) bool { return fingerprintRE.MatchString(s) }

// KeyringError is a keyring gpg could not read, or a gpg that did not
// run. It is never to be shown as a missing key: the advice for one
// (check it, import it) would be wrong (#650).
type KeyringError struct {
	// Detail is gpg's last line, without its "gpg: " prefix; "" when gpg
	// wrote nothing.
	Detail string
	// Err is how gpg ended.
	Err error
}

// Error is the whole failure, for the logs.
func (e *KeyringError) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("could not read your GnuPG keyring: %v", e.Err)
	}
	return fmt.Sprintf("could not read your GnuPG keyring: %s (%v)", e.Detail, e.Err)
}

// Cause is gpg's own words, the record's "cause" (errorlog.Causer).
func (e *KeyringError) Cause() string { return e.Detail }

// Unwrap is how gpg ended.
func (e *KeyringError) Unwrap() error { return e.Err }

// Reason is the build failure's row, in parts for widgets.FitLine.
func (e *KeyringError) Reason() []string {
	return []string{"reading the keys: could not read your keyring: " + e.Short(), " (see the Build Log)"}
}

// Short is the failure in a few words: gpg's, or how it ended.
func (e *KeyringError) Short() string {
	if e.Detail != "" {
		return e.Detail
	}
	return e.Err.Error()
}

// noPubkey is libgpg-error's GPG_ERR_NO_PUBKEY, "No public key".
const noPubkey = 9

// Lookup implements Keyring with gpg --list-keys. One key per call: asked
// for several, gpg succeeds when it finds any of them. gpg's exit is the
// same for a missing key and a keyring it cannot read, so its status
// lines tell them apart.
func (GnuPG) Lookup(ctx context.Context, fpr string) (Info, error) {
	if !IsFingerprint(fpr) {
		return Info{}, fmt.Errorf("not a full fingerprint: %s", sanitize.ForMessage(fpr))
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "gpg", "--batch", "--no-auto-check-trustdb", "--status-fd", "1", "--with-colons", "--list-keys", "--", fpr) //nolint:gosec // gpg itself; fpr is a checked fingerprint
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second // a daemon gpg started may hold the pipes
	err := procgroup.Run(ctx, cmd, "to", "subprocess", "from", "pgpkeys", "cmd", "gpg")
	if ctx.Err() != nil {
		return Info{}, fmt.Errorf("gpg --list-keys: %w", ctx.Err())
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && saysMissing(stdout.String()) {
			return Info{State: Missing}, nil
		}
		return Info{}, &KeyringError{Detail: lastLine(stderr.String()), Err: err}
	}
	info, ok := parseKey(stdout.String(), fpr)
	if !ok {
		return Info{}, &KeyringError{Detail: "gpg listed no key", Err: errors.New("unexpected output")}
	}
	return info, nil
}

// saysMissing reports whether gpg's status lines say the key is not in
// the keyring: "[GNUPG:] ERROR keylist.getkey <code>", whose low 16 bits
// are the reason and the rest the component that raised it.
func saysMissing(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "[GNUPG:]" || f[1] != "ERROR" || f[2] != "keylist.getkey" {
			continue
		}
		code, err := strconv.ParseUint(f[3], 10, 32)
		return err == nil && code&0xffff == noPubkey
	}
	return false
}

// parseKey reads the one key in gpg's --with-colons output. fpr is the
// fingerprint asked for; when the key's own is another, fpr is one of its
// subkeys'. ok is false when there is no key.
func parseKey(out, fpr string) (info Info, ok bool) {
	var primary, validity, firstID string
	s := bufio.NewScanner(strings.NewReader(out))
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		f := strings.Split(s.Text(), ":")
		if len(f) < 10 {
			continue
		}
		switch f[0] {
		case "pub":
			validity = f[1]
		case "fpr":
			if primary == "" {
				primary = f[9] // the main key's comes first
			}
		case "uid":
			if firstID == "" {
				firstID = f[9]
			}
			if info.UserID == "" && f[1] != "r" {
				info.UserID = unescape(f[9])
			}
		}
	}
	if primary == "" {
		return Info{}, false
	}
	if info.UserID == "" { // every user ID is revoked
		info.UserID = unescape(firstID)
	}
	switch {
	case primary != fpr:
		info.State, info.Primary = Subkey, primary
	case validity == "r":
		info.State = Revoked
	case validity == "e":
		info.State = Expired
	default:
		info.State = Present
	}
	return info, true
}

// escapedByte is a byte gpg writes as \xNN in --with-colons output: a
// colon, a backslash or a control character.
var escapedByte = regexp.MustCompile(`\\x[0-9a-fA-F]{2}`)

// unescape undoes gpg's \xNN escapes.
func unescape(s string) string {
	return escapedByte.ReplaceAllStringFunc(s, func(e string) string {
		n, err := strconv.ParseUint(e[2:], 16, 8)
		if err != nil {
			return e
		}
		return string([]byte{byte(n)})
	})
}

// lastLine is gpg's last line that says something, cleaned, without
// "gpg: ".
func lastLine(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	return sanitize.ForMessage(strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "gpg: "))
}

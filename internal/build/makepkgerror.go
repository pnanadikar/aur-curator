package build

import (
	"fmt"
	"strings"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// Hint is a line aur-curator adds to a failed build: Full for the build
// log and the error record's "hint" (#607), Short for the one row the
// Operations lane and the banner have (domain.md § Build, #581).
type Hint struct {
	Full  string
	Short string
	// Lines follow Full in the build log only: the advice on a missing key
	// (#621, #652).
	Lines []string
}

// MakepkgError is a makepkg run that failed. Error is the whole text, for
// the error log: Failed, makepkg's exit and the last 200 characters of its
// stderr. The hints are not in it; the record carries them as "hint"
// (LogFields, #607).
// Reason is the one row the screen shows: makepkg's last "==> ERROR:"
// line, the hints' short forms and a pointer to the Build Log.
type MakepkgError struct {
	// Failed starts Error: "makepkg failed", "makepkg failed downloading
	// the sources", "makepkg --printsrcinfo failed".
	Failed string
	// Step starts Reason when the failed run is not the build itself:
	// "downloading the sources", "reading the PKGBUILD". Empty for the
	// build.
	Step   string
	Err    error  // makepkg's exit
	Stderr string // makepkg's whole stderr
	Hints  []Hint
}

// Error is the whole failure, for the logs: what failed, makepkg's exit
// and its stderr. The hints are not part of it: a hint is a possibility,
// not the cause, and the record carries it as "hint" (LogFields, #607).
func (e *MakepkgError) Error() string {
	return fmt.Sprintf("%s: %v: %s", e.Failed, e.Err, sanitize.ForMessage(e.Stderr))
}

// Cause is makepkg's last "==> ERROR:" line, the record's "cause"
// (errorlog.Causer, #607); with none, its last stderr line that says
// something.
func (e *MakepkgError) Cause() string { return errorLine(e.Stderr) }

// LogFields is the hints' full forms, as "hint" (errorlog.Fielder,
// #607): none when there are none.
func (e *MakepkgError) LogFields() []any {
	if len(e.Hints) == 0 {
		return nil
	}
	full := make([]string, len(e.Hints))
	for i, h := range e.Hints {
		full[i] = h.Full
	}
	return []any{"hint", strings.Join(full, "; ")}
}

// Unwrap returns makepkg's exit error.
func (e *MakepkgError) Unwrap() error { return e.Err }

// buildLogPointer ends a failed build's row: the whole output is in the
// Build Log (messages.md P3).
const buildLogPointer = " (see the Build Log)"

// Reason is the failure's row, in parts that widgets.FitLine cuts first
// to last: the step and makepkg's line, each hint's short form, the
// pointer (domain.md § Build, #581).
func (e *MakepkgError) Reason() []string {
	// One full stop off, so the hints' "; " follows the words:
	// "A failure occurred in build(); no network: …".
	line := strings.TrimSuffix(errorLine(e.Stderr), ".")
	if line == "" {
		line = e.Err.Error()
	}
	if e.Step != "" {
		line = e.Step + ": " + line
	}
	parts := []string{line}
	for _, h := range e.Hints {
		parts = append(parts, "; "+h.Short)
	}
	return append(parts, buildLogPointer)
}

// makepkg's own marks: error() prints "==> ERROR: <text>" to stderr, and
// most failures then print "    Aborting..." last, which says nothing
// (libmakepkg util/message.sh; makepkg's error_function). Matched in
// English, like #514's "unknown public key".
const (
	errorMark = "==> ERROR: "
	aborting  = "Aborting..."
)

// errorLine is the line that says why makepkg failed: its last
// "==> ERROR:" line without the mark; with none, its last stderr line
// that is not "Aborting..."; "" when stderr is empty. makepkg colours
// only a terminal, and its stderr here is a pipe, so there are no
// colour codes to strip.
func errorLine(stderr string) string {
	lines := strings.Split(stderr, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, errorMark) {
			return strings.TrimSpace(strings.TrimPrefix(l, errorMark))
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" && l != aborting {
			return l
		}
	}
	return ""
}

package git

import (
	"fmt"
	"slices"
)

// Error is a git command that failed: what was run, what git said, and
// how the run ended. ExecRunner returns it for every failed command
// (#599).
//
// Its text is the one git failures have always had, "git [args]: <err>:
// <stderr>", or "git [args]: <err>" when git said nothing, so nothing on
// screen or in the logs changes with it. It has no Reason method yet:
// widgets.FailureReason would show it in place of the whole text. That
// comes with the v2 error records (docs/plans/599-logging.md, step 4).
type Error struct {
	// Args are git's arguments, without "git".
	Args []string
	// Stderr is what git wrote to stderr, made safe for one message
	// (sanitize.ForMessage) and trimmed; empty when git wrote nothing.
	Stderr string
	// Err is how the run ended: an *exec.ExitError, an *exec.Error when
	// git could not start (CannotStart), or an *InterruptedError when its
	// context ended (#417).
	Err error
}

// newError is the Error for a failed run of git with args. args is
// copied: a caller may reuse its slice.
func newError(args []string, stderr string, err error) *Error {
	return &Error{Args: slices.Clone(args), Stderr: stderr, Err: err}
}

// Error is "git [args]: <err>: <stderr>", or "git [args]: <err>" when
// Stderr is empty.
func (e *Error) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("git %v: %v", e.Args, e.Err)
	}
	return fmt.Sprintf("git %v: %v: %s", e.Args, e.Err, e.Stderr)
}

// Reason is what a lane or Package Details shows for the failure
// (widgets.FailureReason, #607): git's stderr, or the command and how it
// ended when git wrote none ("git merge-base: exit status 128"). The
// error log keeps the whole text.
func (e *Error) Reason() []string {
	if e.Stderr != "" {
		return []string{e.Stderr}
	}
	cmd := "git"
	if len(e.Args) > 0 {
		cmd += " " + e.Args[0]
	}
	return []string{fmt.Sprintf("%s: %v", cmd, e.Err)}
}

// Cause is git's stderr, the record's "cause" (errorlog.Causer, #607);
// empty when git wrote none.
func (e *Error) Cause() string { return e.Stderr }

// Unwrap returns Err, so errors.Is and errors.As see how the run ended:
// an exit code (isExitCode), a git that could not start (CannotStart), a
// timeout or a cancel.
func (e *Error) Unwrap() error { return e.Err }

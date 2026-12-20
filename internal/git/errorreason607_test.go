package git

import (
	"errors"
	"slices"
	"testing"
)

// TestErrorReasonCause607: Reason and Cause are git's stderr; with none,
// Reason is the command and how it ended and Cause is empty (so the
// record's cause is the innermost error). The text is unchanged (#599).
func TestErrorReasonCause607(t *testing.T) {
	exit := errors.New("exit status 128")
	e := newError([]string{"merge-base", "a", "b"}, "fatal: no", exit)
	if got := e.Reason(); !slices.Equal(got, []string{"fatal: no"}) || e.Cause() != "fatal: no" {
		t.Errorf("Reason %q, Cause %q, want git's stderr", got, e.Cause())
	}
	quiet := newError([]string{"merge-base", "a", "b"}, "", exit)
	if got := quiet.Reason(); !slices.Equal(got, []string{"git merge-base: exit status 128"}) || quiet.Cause() != "" {
		t.Errorf("no stderr: Reason %q, Cause %q", got, quiet.Cause())
	}
	if e.Error() != "git [merge-base a b]: exit status 128: fatal: no" {
		t.Errorf("Error = %q, want #599's text", e.Error())
	}
}

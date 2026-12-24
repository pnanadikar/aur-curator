package build

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// TestErrorLine581: the line that says why makepkg failed is its last
// "==> ERROR:" line, not its last line, which is nearly always
// "Aborting..." (domain.md § Build, #581).
func TestErrorLine581(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, stderr, want string
	}{
		{"a function failed",
			"error: linker `cc` not found\n==> ERROR: A failure occurred in build().\n    Aborting...\n",
			"A failure occurred in build()."},
		{"the last ERROR line",
			"==> ERROR: first\n==> WARNING: w\n==> ERROR: One or more PGP signatures could not be verified!\n    Aborting...\n",
			"One or more PGP signatures could not be verified!"},
		{"carriage returns", "==> ERROR: Failure while downloading x\r\n    Aborting...\r\n", "Failure while downloading x"},
		{"no ERROR line: the last that is not Aborting", "something broke\n\n    Aborting...\n\n", "something broke"},
		{"only Aborting", "    Aborting...\n", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		if got := errorLine(tt.stderr); got != tt.want {
			t.Errorf("%s: errorLine = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestMakepkgErrorReason581: the reason is the step, makepkg's line, the
// hints' short forms and the pointer; Error keeps the whole text.
func TestMakepkgErrorReason581(t *testing.T) {
	t.Parallel()
	exit := errors.New("exit status 4")
	stderr := "==> ERROR: A failure occurred in build().\n    Aborting...\n"
	e := &MakepkgError{Failed: "makepkg failed", Err: exit, Stderr: stderr, Hints: []Hint{noNetwork("fd")}}
	want := []string{
		"A failure occurred in build()",
		"; no network: if it needs it, check why, then add fd to buildNetwork",
		" (see the Build Log)",
	}
	if got := e.Reason(); !reflect.DeepEqual(got, want) {
		t.Errorf("Reason = %q\nwant     %q", got, want)
	}
	// The hints are not the failure: the record carries them (#607).
	if got, want := e.Error(), "makepkg failed: exit status 4: ==> ERROR: A failure occurred in build().     Aborting..."; got != want {
		t.Errorf("Error = %q\nwant    %q", got, want)
	}
	if got, want := e.LogFields(), []any{"hint", noNetworkHint("fd")}; !reflect.DeepEqual(got, want) {
		t.Errorf("LogFields = %q\nwant         %q", got, want)
	}
	if got, want := e.Cause(), "A failure occurred in build()."; got != want {
		t.Errorf("Cause = %q, want makepkg's ==> ERROR line %q", got, want)
	}
	if !errors.Is(e, exit) {
		t.Error("Unwrap does not give makepkg's exit")
	}

	step := &MakepkgError{Failed: "makepkg failed downloading the sources", Step: "downloading the sources", Err: exit}
	if got, want := step.Reason(), []string{"downloading the sources: exit status 4", " (see the Build Log)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no stderr: Reason = %q, want %q", got, want)
	}
}

// TestStaleKeyShort581: the stale key hint's short form keeps both
// causes and the trust warning.
func TestStaleKeyShort581(t *testing.T) {
	t.Parallel()
	const want = "unknown key 1234567890ABCDEF: stale copy (refresh it) or another signer (check before trusting)"
	if got := staleKeyShort([]string{"1234567890ABCDEF"}); got != want {
		t.Errorf("staleKeyShort = %q\nwant           %q", got, want)
	}
}

// TestMakepkgBuilderReason581: each failing makepkg run gives a
// *MakepkgError whose reason names its step and carries its hints.
func TestMakepkgBuilderReason581(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		opts BuildOptions
		want []string
	}{
		{"build, offline", "--holdver", BuildOptions{Package: "yay"},
			[]string{"FAKE FAILURE in --holdver", "; no network: if it needs it, check why, then add yay to buildNetwork", " (see the Build Log)"}},
		{"build, buildNetwork", "--holdver", BuildOptions{Package: "yay", Network: true},
			[]string{"FAKE FAILURE in --holdver", " (see the Build Log)"}},
		{"download", "--verifysource", BuildOptions{Package: "yay"},
			[]string{"downloading the sources: FAKE FAILURE in --verifysource", " (see the Build Log)"}},
		{"PKGBUILD, offline", "--printsrcinfo", BuildOptions{Package: "yay"},
			[]string{"reading the PKGBUILD: FAKE FAILURE in --printsrcinfo", "; no network: if it needs it, check why, then add yay to buildNetwork", " (see the Build Log)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.failRun(t, tt.arg)
			log, err := f.buildWith(t, tt.opts)
			var me *MakepkgError
			if !errors.As(err, &me) {
				t.Fatalf("err = %v (%T), want a *MakepkgError\n%s", err, err, log)
			}
			if got := me.Reason(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Reason = %q\nwant     %q", got, tt.want)
			}
			if !strings.Contains(err.Error(), "FAKE FAILURE in "+tt.arg) {
				t.Errorf("Error = %q lacks the stderr", err.Error())
			}
		})
	}
}

// TestMakepkgStaleKeyReason581: an unknown key gives the #514 hint, full
// for the error and short for the reason, before the no-network hint;
// no hint without the PKGBUILD's keys.
func TestMakepkgStaleKeyReason581(t *testing.T) {
	t.Parallel()
	ids, keys := []string{"1234567890ABCDEF"}, []string{"FPR1"}
	advice := keyAdvice{keys: buildKeys{present: keys}}
	nn := noNetwork("yay")
	got := failureHints(ids, advice, &nn)
	want := []Hint{{Full: staleKeyHint(ids, keys), Short: staleKeyShort(ids)}, nn}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("failureHints = %q\nwant           %q", got, want)
	}
	e := &MakepkgError{Failed: "makepkg failed downloading the sources", Step: "downloading the sources",
		Err: errors.New("exit status 1"), Stderr: "==> ERROR: One or more PGP signatures could not be verified!\n", Hints: got[:1]}
	if r := e.Reason(); len(r) != 3 || r[1] != "; "+staleKeyShort(ids) {
		t.Errorf("Reason = %q, want the short #514 hint", r)
	}
	if f := e.LogFields(); len(f) != 2 || f[0] != "hint" || !strings.Contains(f[1].(string), "gpg --refresh-keys FPR1") {
		t.Errorf("LogFields = %q, want the full #514 hint (#607)", f)
	}
	if got := failureHints(ids, keyAdvice{}, nil); got != nil {
		t.Errorf("no keys: failureHints = %q, want none", got)
	}
}

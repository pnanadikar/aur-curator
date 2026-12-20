package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
)

// #599 — a failed git command is an *Error whose text is exactly the one
// ExecRunner built with fmt.Errorf before (step 1 of the v2 logs changes
// nothing a user sees), and whose chain still says how the run ended.

// oldText is the text ExecRunner gave before #599, written the way it was
// written then: the oracle for Error's text.
func oldText(args []string, err error, stderr string) string {
	if stderr != "" {
		return fmt.Errorf("git %v: %w: %s", args, err, stderr).Error()
	}
	return fmt.Errorf("git %v: %w", args, err).Error()
}

// TestErrorText599: Error's text is the old text, with and without
// stderr, for an exit and for a timeout.
func TestErrorText599(t *testing.T) {
	t.Parallel()
	exit := errors.New("exit status 128")
	timeout := &InterruptedError{Cause: context.DeadlineExceeded, After: time.Minute, Err: errors.New("signal: killed")}
	tests := []struct {
		name   string
		args   []string
		stderr string
		err    error
	}{
		{name: "exit with stderr", args: []string{"rev-parse", "--verify", "x"}, stderr: "fatal: Needed a single revision", err: exit},
		{name: "exit without stderr", args: []string{"diff", "--quiet"}, err: errors.New("exit status 1")},
		{name: "timeout with stderr", args: []string{"fetch", "upstream"}, stderr: "fatal: unable to access", err: timeout},
		{name: "timeout without stderr", args: []string{"fetch", "upstream"}, err: timeout},
		{name: "no args", err: exit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := newError(tt.args, tt.stderr, tt.err).Error()
			if want := oldText(tt.args, tt.err, tt.stderr); got != want {
				t.Errorf("Error() = %q, want %q", got, want)
			}
		})
	}
}

// TestErrorUnwrap599: errors.Is and errors.As reach through Error to how
// the run ended: a timeout's context error, the stopped call's own error.
func TestErrorUnwrap599(t *testing.T) {
	t.Parallel()
	killed := errors.New("signal: killed")
	err := fmt.Errorf("merge check %q: %w", "yay",
		newError([]string{"merge-base"}, "", &InterruptedError{Cause: context.DeadlineExceeded, Err: killed}))

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error("errors.Is(err, context.DeadlineExceeded) = false")
	}
	if !errors.Is(err, killed) {
		t.Error("errors.Is(err, killed) = false")
	}
	var ie *InterruptedError
	if !errors.As(err, &ie) {
		t.Error("errors.As(err, *InterruptedError) = false")
	}
	var ge *Error
	if !errors.As(err, &ge) || !slices.Equal(ge.Args, []string{"merge-base"}) {
		t.Errorf("errors.As(err, *Error) = %v, %+v", ge != nil, ge)
	}
}

// TestExecRunnerError599 runs real git: a failure with stderr and one
// without each come back as *Error with the old text, git's exit code
// still readable, and Args a copy of the caller's slice.
func TestExecRunnerError599(t *testing.T) {
	requireGit(t)
	t.Parallel()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	for name, content := range map[string]string{"a": "a\n", "b": "b\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr bool
	}{
		{name: "stderr", args: []string{"rev-parse", "--verify", "nosuchref"}, wantCode: 128, wantStderr: true},
		{name: "no stderr", args: []string{"diff", "--quiet", "--no-index", "a", "b"}, wantCode: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := slices.Clone(tt.args)
			_, err := ExecRunner{}.Run(context.Background(), dir, args...)
			var ge *Error
			if !errors.As(err, &ge) {
				t.Fatalf("Run err = %v (%T), want *git.Error", err, err)
			}
			if (ge.Stderr != "") != tt.wantStderr {
				t.Errorf("Stderr = %q, want stderr: %v", ge.Stderr, tt.wantStderr)
			}
			if tt.wantStderr && !strings.HasPrefix(ge.Stderr, "fatal:") {
				t.Errorf("Stderr = %q, want git's fatal: line", ge.Stderr)
			}
			if !isExitCode(err, tt.wantCode) {
				t.Errorf("isExitCode(err, %d) = false; err = %v", tt.wantCode, err)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Fatal("errors.As(err, *exec.ExitError) = false")
			}
			if want := oldText(tt.args, exitErr, ge.Stderr); err.Error() != want {
				t.Errorf("Error() = %q, want %q", err.Error(), want)
			}
			args[0] = "changed"
			if !slices.Equal(ge.Args, tt.args) {
				t.Errorf("Args = %q after the caller changed its slice, want %q", ge.Args, tt.args)
			}
		})
	}
}

// TestErrorThroughCaller599: a caller's wrapping keeps the *Error
// reachable: IsMerged on an unknown commit (#462) wraps git's failure.
func TestErrorThroughCaller599(t *testing.T) {
	requireGit(t)
	workspace, pkgName, _ := createGitFixture(t)
	p := &provider{
		runner:  ExecRunner{},
		catalog: &fakeCatalog{repoPath: filepath.Join(workspace, pkgName)},
		client:  http.DefaultClient,
	}

	_, err := p.IsMerged(context.Background(), domain.PackageName(pkgName), "0000000000000000000000000000000000000001")
	var ge *Error
	if !errors.As(err, &ge) {
		t.Fatalf("IsMerged err = %v, want it to wrap *git.Error", err)
	}
	if ge.Args[0] != "merge-base" || ge.Stderr == "" {
		t.Errorf("*git.Error = %+v, want merge-base's with stderr", ge)
	}
	if !strings.HasPrefix(err.Error(), "merge check ") || !strings.HasSuffix(err.Error(), ge.Error()) {
		t.Errorf("IsMerged err = %q, want %q wrapped by the caller", err.Error(), ge.Error())
	}
}

// TestErrorInterrupted599: a git run whose context was cancelled is an
// *Error over an *InterruptedError, as #417 describes.
func TestErrorInterrupted599(t *testing.T) {
	requireGit(t)
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := ExecRunner{}.Run(ctx, t.TempDir(), "status")
	var ge *Error
	if !errors.As(err, &ge) {
		t.Fatalf("Run err = %v (%T), want *git.Error", err, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false; err = %v", err)
	}
	var ie *InterruptedError
	if !errors.As(err, &ie) {
		t.Errorf("errors.As(err, *InterruptedError) = false; err = %v", err)
	}
}

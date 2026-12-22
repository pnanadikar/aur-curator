package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/pramod/aur-curator/internal/procgroup"
	"github.com/pramod/aur-curator/internal/sanitize"
	"github.com/pramod/aur-curator/internal/trace"
)

// ExecRunner executes real git commands using os/exec.
type ExecRunner struct{}

// Run executes git with the supplied arguments inside dir.
// Git spawns child processes (git-remote-https, curl) that exec.CommandContext
// does not kill. procgroup.Run puts the process in its own group and kills the
// entire group when the context is cancelled.
//
// git never prompts (#623): it runs in a background process group, so a
// prompt it wrote on the terminal (over the TUI) could never be answered;
// git stopped on the read until a cancel or the timeout. With
// GIT_TERMINAL_PROMPT=0 it fails at once with "terminal prompts
// disabled". The rest of the environment is the user's, credential
// helpers included; the variable, last, overrides a user's own setting.
func (ExecRunner) Run(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git itself; this package builds the arguments
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	trace.Log(ctx, "handoff", "to", "subprocess", "from", "runner", "cmd", args)

	err := procgroup.Run(ctx, cmd, "to", "subprocess", "from", "runner", "cmd", args)

	if err != nil {
		trace.Log(ctx, "handoff", "to", "caller", "from", "runner", "cmd", args, "status", "failed", "stderr", stderr.String())
		// A process killed because ctx ended says only "signal: killed";
		// Interrupted says it timed out (and after how long) or was
		// cancelled, and keeps ctx.Err() for errors.Is (#417).
		err = Interrupted(ctx, err)
		return "", newError(args, strings.TrimSpace(sanitize.ForMessage(stderr.String())), err)
	}
	race := "cmd"
	if ctx.Err() != nil {
		race = "ctx"
	}
	trace.Log(ctx, "handoff", "to", "caller", "from", "runner", "cmd", args, "status", "ok", "race", race)
	return stdout.String(), nil
}

// Package pager makes the command for the user's pager: the TUI hands it
// the terminal for a review's text, a log or the guide, and `--help=full`
// runs it for the guide (tui-review.md § Your Own Tools, #488, #661). It
// starts nothing itself.
package pager

import (
	"os"
	"os/exec"
	"strings"
)

// Command returns the pager command for the file at path: $PAGER split on
// whitespace, without a shell, or "less -R" when it is unset or blank. With
// path "" the pager gets no file and reads its standard input. The pager
// runs without LESSOPEN and LESSCLOSE: lesspipe would run a program on the
// hostile file, which is plain text and needs no filter (#488).
func Command(path string) *exec.Cmd {
	args := strings.Fields(os.Getenv("PAGER"))
	if len(args) == 0 {
		args = []string{"less", "-R"}
	}
	if path != "" {
		args = append(args, path)
	}
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // $PAGER is the user's own choice
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "LESSOPEN=") || strings.HasPrefix(kv, "LESSCLOSE=") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	return cmd
}

// ForGuide is Command for aur-curator's own guide, which has colours: when
// the user has not set LESS, less gets LESS=R, so that a $PAGER of plain
// "less" shows them instead of warning of a binary file. Only the guide gets
// this: the other texts are plain, and an escape in them must stay visible
// (#491, #661).
func ForGuide(path string) *exec.Cmd {
	cmd := Command(path)
	if os.Getenv("LESS") == "" {
		cmd.Env = append(cmd.Env, "LESS=R")
	}
	return cmd
}

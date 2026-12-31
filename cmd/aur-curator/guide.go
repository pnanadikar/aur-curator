package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/pramod/aur-curator/internal/help"
	"github.com/pramod/aur-curator/internal/pager"
)

// showGuide is `--help=full` (#661): the guide in the user's pager when out
// is a terminal, else as plain text. It returns the exit status.
func showGuide(out *os.File, errOut io.Writer) int {
	if !term.IsTerminal(out.Fd()) {
		return printGuide(out, errOut)
	}
	width, _, err := term.GetSize(out.Fd())
	if err != nil {
		width = 0 // not known: ForPager has a width for that
	}
	return pageGuide(out, errOut, width)
}

// printGuide writes the guide as plain text.
func printGuide(out, errOut io.Writer) int {
	text, err := help.Plain()
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	_, _ = fmt.Fprint(out, text)
	return 0
}

// pageGuide runs the pager on the guide, which it reads from its standard
// input: there is no temp file to leave behind. A pager that cannot be
// started leaves the guide printed as plain text. One that starts and then
// fails has said why itself, on errOut; the status is then 1.
func pageGuide(out, errOut io.Writer, width int) int {
	text, err := help.ForPager(width)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	cmd := pager.ForGuide("")
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout, cmd.Stderr = out, errOut

	// ^C goes to every process on the terminal. less handles it and goes
	// on; without this it would end aur-curator, and less and the shell
	// would then both read the keyboard. Notify, not Ignore: an ignored
	// signal stays ignored in the pager.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)

	err = cmd.Run()
	var exited *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exited):
		return 1
	}
	return printGuide(out, errOut)
}

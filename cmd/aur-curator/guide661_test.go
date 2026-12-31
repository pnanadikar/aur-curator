package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/pramod/aur-curator/internal/help"
)

// #661 — `--help=full` opens the guide in the pager on a terminal, and
// prints it plain otherwise.

// pagerScript makes a pager of body, a shell script, and sets $PAGER to it.
func pagerScript(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pager")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil { //nolint:gosec // it must be executable
		t.Fatal(err)
	}
	t.Setenv("PAGER", path)
}

func plainGuide(t *testing.T) string {
	t.Helper()
	s, err := help.Plain()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// terminal opens a pseudo-terminal of the given width and returns the end a
// program writes to.
func terminal(t *testing.T, width uint16) *os.File {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close() })
	fd := int(ptmx.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	// Read what is written, so that a guide printed here by mistake fails
	// the test and does not block it.
	go func() { _, _ = io.Copy(io.Discard, ptmx) }()
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: width}); err != nil {
		t.Fatal(err)
	}
	return tty
}

// TestShowGuidePlain661: a file, a pipe's file and /dev/null (a character
// device, but no terminal) get the plain guide, and no pager starts.
func TestShowGuidePlain661(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	pagerScript(t, "touch '"+started+"'")
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path) //nolint:gosec // a test's temp file
	if err != nil {
		t.Fatal(err)
	}
	if code := showGuide(f, os.Stderr); code != 0 {
		t.Fatalf("status %d", code)
	}
	_ = f.Close()
	got, err := os.ReadFile(path) //nolint:gosec // a test's temp file
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != plainGuide(t) {
		t.Errorf("not the plain guide:\n%.200s", got)
	}

	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	if code := showGuide(null, os.Stderr); code != 0 {
		t.Fatalf("status %d", code)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("a pager was started without a terminal")
	}
}

// TestShowGuideOnTerminal661: on a terminal the pager gets the guide on its
// standard input, wrapped at the terminal's width.
func TestShowGuideOnTerminal661(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	got := filepath.Join(t.TempDir(), "got")
	pagerScript(t, "cat > '"+got+"'")
	if code := showGuide(terminal(t, 66), os.Stderr); code != 0 {
		t.Fatalf("status %d", code)
	}
	text, err := os.ReadFile(got) //nolint:gosec // a test's temp file
	if err != nil {
		t.Fatalf("no pager ran: %v", err)
	}
	want, err := help.ForPager(66)
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != want {
		t.Errorf("the pager got another text:\n%.200s", text)
	}
}

// TestPageGuideFailures661: a pager that cannot start leaves the plain guide
// and status 0; one that fails, status 1 and nothing more on out; one that
// stops reading early is no failure.
func TestPageGuideFailures661(t *testing.T) {
	var out, errOut bytes.Buffer
	t.Setenv("PAGER", "/nonexistent/pager")
	if code := pageGuide(&out, &errOut, 100); code != 0 || out.String() != plainGuide(t) || errOut.Len() != 0 {
		t.Errorf("no pager: status %d, stderr %q, output\n%.200s", code, errOut.String(), out.String())
	}

	out.Reset()
	pagerScript(t, "cat >/dev/null; echo 'bad option' >&2; exit 2")
	if code := pageGuide(&out, &errOut, 100); code != 1 || out.Len() != 0 || errOut.String() != "bad option\n" {
		t.Errorf("failing pager: status %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}

	out.Reset()
	pagerScript(t, "head -n 1 >/dev/null")
	if code := pageGuide(&out, &errOut, 100); code != 0 || out.Len() != 0 {
		t.Errorf("pager quit early: status %d, stdout %.80q", code, out.String())
	}
}

// TestPageGuideInterrupt661: ^C reaches aur-curator too; it must outlive it,
// or the pager is left alone with the terminal. The pager itself still gets
// ^C in the usual way: it is not started with the signal ignored.
func TestPageGuideInterrupt661(t *testing.T) {
	var out, errOut bytes.Buffer
	pagerScript(t, `kill -INT $PPID
sleep 0.2
sh -c 'kill -INT $$; echo ignored'
echo "still here"
cat >/dev/null`)
	if code := pageGuide(&out, &errOut, 100); code != 0 || strings.TrimSpace(out.String()) != "still here" {
		t.Errorf("status %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}

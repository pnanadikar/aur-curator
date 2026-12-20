package screens

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/logview"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestOpenLogReadsRotatedCopies611: the view holds the current file and
// its rotated copies, newest first; a copy that is missing is skipped
// (#611).
func TestOpenLogReadsRotatedCopies611(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PAGER", "")
	f := useFakeExec(t)

	dir := t.TempDir()
	logPath := filepath.Join(dir, "aur-curator.log")
	rec := func(msg string) string {
		return `{"time":"2026-12-20T10:00:00+05:30","level":"INFO","msg":"` + msg + `","pkg":"yay"}` + "\n"
	}
	if err := os.WriteFile(logPath, []byte(rec("publish")), 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write([]byte(rec("merge")))
	_ = zw.Close()
	if err := os.WriteFile(logPath+".2.gz", b.Bytes(), 0o600); err != nil { // no .1.gz: skipped
		t.Fatal(err)
	}

	OpenLog("activity log", logview.Activity, logPath)()
	if f.cmd == nil {
		t.Fatal("no pager started")
	}
	data, _ := os.ReadFile(f.cmd.Args[len(f.cmd.Args)-1])
	text := string(data)
	pub, merge := strings.Index(text, " publish "), strings.Index(text, " merge ")
	if pub < 0 || merge < 0 || pub > merge || strings.Contains(text, "not read") {
		t.Errorf("view = %q, want publish then merge, nothing unread", text)
	}
	f.fn(nil)
}

// TestOpenLogRotatedOnly611: with no current file, the rotated copies
// are still shown.
func TestOpenLogRotatedOnly611(t *testing.T) {
	f := useFakeExec(t)
	logPath := filepath.Join(t.TempDir(), "aur-curator.log")
	if err := os.WriteFile(logPath+".1.gz", []byte("not gzip at all, really"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := OpenLog("error log", logview.Errors, logPath)()
	if _, ok := msg.(msgs.ToastMsg); ok {
		t.Fatalf("msg = %#v, want the view with its not-read line", msg)
	}
	if f.cmd == nil {
		t.Fatal("no pager started")
	}
	f.fn(nil)
}

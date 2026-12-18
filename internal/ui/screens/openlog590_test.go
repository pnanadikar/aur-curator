package screens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// A log that does not exist yet, or is empty, opens no pager: a toast
// names the log (#590).
func TestOpenLogMissingOrEmpty590(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.log")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, path, want string }{
		{"error log", filepath.Join(dir, "missing.log"), "The error log is empty"},
		{"activity log", empty, "The activity log is empty"},
		{"error log", empty, "The error log is empty"},
	} {
		f := useFakeExec(t)
		msg := OpenLog(tt.name, tt.path)()
		toast, ok := msg.(msgs.ToastMsg)
		if !ok || toast.Text != tt.want {
			t.Errorf("%s at %s: msg = %#v, want toast %q", tt.name, filepath.Base(tt.path), msg, tt.want)
		}
		if f.cmd != nil {
			t.Errorf("%s at %s: the pager started", tt.name, filepath.Base(tt.path))
		}
	}
}

// A log that exists but cannot be read is not silent: a failed
// ToolDoneMsg for no package, which App toasts and logs (#590).
func TestOpenLogReadFails590(t *testing.T) {
	f := useFakeExec(t)
	msg := OpenLog("error log", t.TempDir())() // a directory: the read fails
	done, ok := msg.(msgs.ToolDoneMsg)
	if !ok || done.What != "Opening the error log" || done.Pkg != "" || done.Err == nil {
		t.Fatalf("msg = %#v, want a failed ToolDoneMsg for the error log", msg)
	}
	if f.cmd != nil {
		t.Fatal("the pager started")
	}
}

// The pager gets a private copy named "….log", hidden characters shown
// as escapes, removed when the pager exits. The log is read when the
// command runs, not when OpenLog is called (#590, #577).
func TestOpenLogPagesAnEscapedCopy590(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PAGER", "")
	f := useFakeExec(t)

	logPath := filepath.Join(t.TempDir(), "errors.log")
	cmd := OpenLog("error log", logPath)
	raw := "2026-12-17T10:00:00Z [fetch] git: \x1b[31mred\x1b[0m\r\u202eevil\n2026-12-17T10:01:00Z [build] second\tline\n"
	if err := os.WriteFile(logPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd()

	if f.cmd == nil {
		t.Fatal("no pager started")
	}
	if want := []string{"less", "-R"}; len(f.cmd.Args) != 3 || f.cmd.Args[0] != want[0] || f.cmd.Args[1] != want[1] {
		t.Errorf("Args = %q", f.cmd.Args)
	}
	path := f.cmd.Args[len(f.cmd.Args)-1]
	if path == logPath || !strings.HasPrefix(path, os.Getenv("TMPDIR")) ||
		!strings.HasPrefix(filepath.Base(path), "aur-curator-") || !strings.HasSuffix(path, "-error-log.log") {
		t.Errorf("path = %q", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	want := `2026-12-17T10:00:00Z [fetch] git: \x1b[31mred\x1b[0m\r\u202eevil` + "\n" +
		"2026-12-17T10:01:00Z [build] second\tline\n"
	if string(data) != want {
		t.Errorf("copy = %q, want %q", data, want)
	}

	f.fn(nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("temp file still there after the pager exited: %v", err)
	}
	if got, _ := os.ReadFile(logPath); string(got) != raw {
		t.Error("the log itself was changed")
	}
}

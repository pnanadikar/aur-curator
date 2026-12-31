package screens

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/logview"
	"github.com/pramod/aur-curator/internal/trace"
)

// TestOpenLogThisSession666: OpenLog tells the activity log which records
// are this process's, and when it started.
func TestOpenLogThisSession666(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PAGER", "")
	f := useFakeExec(t)
	id, _ := trace.IDFromContext(trace.Start(context.Background(), "build"))
	_, start := trace.Run()
	rec := func(when time.Time, id, msg string) string {
		return fmt.Sprintf(`{"time":%q,"level":"ERROR","msg":%q,"trace":%q,"pkg":"yay","cause":"boom"}`+"\n", when.Format(time.RFC3339Nano), msg, id)
	}
	path := filepath.Join(t.TempDir(), "aur-curator.log")
	log := rec(start.Add(-time.Hour), "zzzz-1", "merge failed") + rec(time.Now(), id, "build failed")
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	OpenLog("activity log", logview.Activity, path)()
	if f.cmd == nil {
		t.Fatal("no pager started")
	}
	data, err := os.ReadFile(f.cmd.Args[len(f.cmd.Args)-1])
	if err != nil {
		t.Fatal(err)
	}
	f.fn(nil)
	rows := strings.Split(string(data), "\n")
	for i, want := range []string{
		"TIME",
		"── this session, since " + start.Local().Format("2006-01-02 15:04:05") + " ──",
		"build failed",
		"── earlier run, ",
		"merge failed",
	} {
		if !strings.Contains(rows[i], want) {
			t.Errorf("row %d = %q, want it to hold %q", i, rows[i], want)
		}
	}
}

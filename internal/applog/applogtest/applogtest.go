// Package applogtest opens the log writer for a test and reads its
// records back (#601).
//
// The writer is one per process, so a test that opens it must not run in
// parallel: Go starts the parallel tests of a package only after its
// other tests, so such a test is alone with the writer.
package applogtest

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog"
)

// Record is one log record, as JSON gives it back.
type Record map[string]any

// Str is r's field k as a string; "" when it is absent or not a string.
func (r Record) Str(k string) string {
	s, _ := r[k].(string)
	return s
}

// Open opens the writer on the workspace at root for the rest of the
// test, with the debug log at its default path when debug is true, and
// closes it when the test ends.
func Open(t testing.TB, root string, debug bool) {
	t.Helper()
	debugPath := ""
	if debug {
		debugPath = applog.DebugPath(root)
	}
	if err := applog.Open(root, debugPath); err != nil {
		t.Fatalf("applog.Open: %v", err)
	}
	t.Cleanup(applog.Close)
}

// Records is every record in the log at path, in order; none when the
// file does not exist. A line that is not a JSON object fails the test.
func Records(t testing.TB, path string) []Record {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // a test's own log
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer func() { _ = f.Close() }()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("%s: not a JSON record: %v\n%s", path, err, sc.Text())
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read log: %v", err)
	}
	return out
}

// Main is every record in root's aur-curator.log.
func Main(t testing.TB, root string) []Record {
	t.Helper()
	return Records(t, applog.MainPath(root))
}

// Level is the records of recs at level ("ERROR", "INFO", "DEBUG").
func Level(recs []Record, level string) []Record {
	var out []Record
	for _, r := range recs {
		if r.Str("level") == level {
			out = append(out, r)
		}
	}
	return out
}

// Errors is the ERROR records in root's aur-curator.log: the error log.
func Errors(t testing.TB, root string) []Record {
	t.Helper()
	return Level(Main(t, root), "ERROR")
}

// Warnings is the WARN records in root's aur-curator.log: degraded,
// carried on (#607).
func Warnings(t testing.TB, root string) []Record {
	t.Helper()
	return Level(Main(t, root), "WARN")
}

// Activity is the INFO records in root's aur-curator.log: the activity
// record.
func Activity(t testing.TB, root string) []Record {
	t.Helper()
	return Level(Main(t, root), "INFO")
}

// Text is recs' messages, one per line, each prefixed with "WARN " when it
// is a warning (#607) and its source when it has one, then its other
// fields as k=v, sorted, without the context's trace and op (#605): for
// "does the log say X" checks that read like the old text logs did.
func Text(recs []Record) string {
	var b strings.Builder
	for _, r := range recs {
		if r.Str("level") == "WARN" {
			b.WriteString("WARN ")
		}
		if s := r.Str(applog.KeySource); s != "" {
			b.WriteString("[" + s + "] ")
		}
		b.WriteString(r.Str("msg"))
		keys := make([]string, 0, len(r))
		for k := range r {
			switch k {
			case "time", "level", "msg", applog.KeySource, applog.KeyTrace, applog.KeyOp:
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s, ok := r[k].(string); ok {
				b.WriteString(" " + k + "=" + s)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

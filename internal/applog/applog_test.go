package applog

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The writer is global: no test here runs in parallel.

// open opens the writer on a fresh root, debug log at its default path
// when debug, and closes it when the test ends.
func open(t *testing.T, debug bool) string {
	t.Helper()
	root := t.TempDir()
	d := ""
	if debug {
		d = DebugPath(root)
	}
	if err := Open(root, d); err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(Close)
	return root
}

func records(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a test's own log
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		var r map[string]any
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, sc.Text())
		}
		out = append(out, r)
	}
	return out
}

// TestLevels601: INFO and ERROR go to aur-curator.log, every level to the
// debug log; DEBUG never to aur-curator.log.
func TestLevels601(t *testing.T) {
	root := open(t, true)
	Error(Fields{Trace: "a3f9-1"}, "boom", KeySource, "build")
	Info(Fields{Pkg: "yay"}, "approve")
	Debug(Fields{Trace: "a3f9-1"}, "handoff", "to", "caller")

	main := records(t, MainPath(root))
	if len(main) != 2 || main[0]["level"] != "ERROR" || main[1]["level"] != "INFO" {
		t.Fatalf("aur-curator.log = %v, want the ERROR and the INFO record", main)
	}
	dbg := records(t, DebugPath(root))
	if len(dbg) != 3 || dbg[2]["level"] != "DEBUG" {
		t.Fatalf("debug.log = %v, want all three records", dbg)
	}
}

// TestNoDebugLog601: without a debug log, DEBUG records go nowhere and
// DebugEnabled says so.
func TestNoDebugLog601(t *testing.T) {
	root := open(t, false)
	if DebugEnabled() {
		t.Error("DebugEnabled = true without a debug log")
	}
	Debug(Fields{Trace: "a3f9-1"}, "handoff")
	if got := records(t, MainPath(root)); len(got) != 0 {
		t.Errorf("aur-curator.log = %v, want nothing", got)
	}
	if _, err := os.Stat(DebugPath(root)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("debug.log exists without a debug log: %v", err)
	}
}

// TestRecordShape601: the record's fields, in order: time (local, with
// offset), level, msg, trace, op and pkg when given (#605), then the
// caller's in call order. An empty field is left out, not written empty.
func TestRecordShape601(t *testing.T) {
	root := open(t, false)
	Error(Fields{Trace: "a3f9-2", Op: "load", Pkg: "rua"}, "state not read", KeySource, "state", "z", "1", "a", "2")
	Info(Fields{Pkg: "yay"}, "merge")

	b, err := os.ReadFile(MainPath(root))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var keys []string
	dec := json.NewDecoder(strings.NewReader(lines[0]))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	for dec.More() {
		k, _ := dec.Token()
		keys = append(keys, k.(string))
		var v any
		_ = dec.Decode(&v)
	}
	if got, want := strings.Join(keys, ","), "time,level,msg,trace,op,pkg,source,z,a"; got != want {
		t.Errorf("keys = %s, want %s", got, want)
	}
	for _, k := range []string{`"trace"`, `"op"`} {
		if strings.Contains(lines[1], k) {
			t.Errorf("record without a %s has the field: %s", k, lines[1])
		}
	}
	if !strings.Contains(lines[1], `"pkg":"yay"`) {
		t.Errorf("record with a package has no pkg: %s", lines[1])
	}
	r := records(t, MainPath(root))[0]
	ts, err := time.Parse(time.RFC3339Nano, r["time"].(string))
	if err != nil {
		t.Fatalf("time %q: %v", r["time"], err)
	}
	if _, off := ts.Zone(); off != func() int { _, o := time.Now().Zone(); return o }() {
		t.Errorf("time %q is not in local time", r["time"])
	}
}

type kind int

func (kind) String() string { return "merge" }

type unexported struct{ a int }

func (u unexported) String() string { return "u" }

// TestPercentV601: values say what %v said (#601): durations and
// Stringers as String(), errors as Error(), the rest as JSON.
func TestPercentV601(t *testing.T) {
	root := open(t, true)
	Debug(Fields{Trace: "a3f9-3"}, "v",
		"dur", 1500*time.Millisecond,
		"kind", kind(2),
		"struct", unexported{1},
		"err", errors.New("boom"),
		"list", []string{"rev-parse", "x"},
		"n", 3,
		"ok", true,
		"nl", "a\nb",
	)
	r := records(t, DebugPath(root))[0]
	want := map[string]any{"dur": "1.5s", "kind": "merge", "struct": "u", "err": "boom",
		"list": []any{"rev-parse", "x"}, "n": float64(3), "ok": true, "nl": "a\nb"}
	for k, w := range want {
		if got, _ := json.Marshal(r[k]); string(got) != func() string { b, _ := json.Marshal(w); return string(b) }() {
			t.Errorf("%s = %s, want %v", k, got, w)
		}
	}
	for _, k := range []string{"time", "level", "msg"} {
		if _, ok := r[k].(string); !ok {
			t.Errorf("%s = %v, want the record's own string", k, r[k])
		}
	}
}

// TestStderrUntilOpen601: before Open and after Close, INFO and ERROR go
// to stderr, never nowhere.
func TestStderrUntilOpen601(t *testing.T) {
	Close()
	orig := os.Stderr
	r, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = wr
	w = newStderr() // picks up the pipe
	Error(Fields{}, "before open", KeySource, "x")
	Debug(Fields{}, "not shown")
	_ = wr.Close()
	os.Stderr = orig
	w = newStderr()
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), `"msg":"before open"`) {
		t.Errorf("stderr = %q, want the ERROR record", out)
	}
	if strings.Contains(string(out), "not shown") {
		t.Errorf("stderr = %q, has a DEBUG record", out)
	}
}

// TestFileModes601: the files 0600, .aur-curator/ 0750 (domain.md § File Modes).
func TestFileModes601(t *testing.T) {
	root := open(t, true)
	Info(Fields{Pkg: "y"}, "x")
	for path, want := range map[string]os.FileMode{
		filepath.Join(root, Dir): 0o750, MainPath(root): 0o600, DebugPath(root): 0o600,
	} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", path, got, want)
		}
	}
}

// TestRotate601: Open rotates aur-curator.log above the limit, gzip'd,
// keeping rotateKeep copies, and leaves a small one alone.
func TestRotate601(t *testing.T) {
	root := t.TempDir()
	path := MainPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(s string, size int) {
		if err := os.WriteFile(path, []byte(strings.Repeat(s, size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Small: untouched.
	write("s", 10)
	if err := rotate(path, 100, 3); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != strings.Repeat("s", 10) {
		t.Fatal("a small log was rotated")
	}
	// Four rotations: the oldest falls off, the newest is .1.gz.
	for _, s := range []string{"a", "b", "c", "d"} {
		write(s, 200)
		if err := rotate(path, 100, 3); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("after rotating %s the log is still there", s)
		}
	}
	for n, s := range map[int]string{1: "d", 2: "c", 3: "b"} {
		f, err := os.Open(filepath.Clean(path + "." + string(rune('0'+n)) + ".gz"))
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(zr)
		_ = f.Close()
		if string(b) != strings.Repeat(s, 200) {
			t.Errorf(".%d.gz holds %q…, want %s", n, b[:1], s)
		}
	}
	if _, err := os.Stat(path + ".4.gz"); !errors.Is(err, os.ErrNotExist) {
		t.Error(".4.gz kept")
	}
}

// TestOpenRotates601: Open itself rotates a log over rotateSize.
func TestOpenRotates601(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, Dir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(MainPath(root), make([]byte, rotateSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Open(root, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Close)
	if _, err := os.Stat(MainPath(root) + ".1.gz"); err != nil {
		t.Errorf("no .1.gz after Open: %v", err)
	}
}

// TestDebugAppends601: each run appends to the debug log: a session is
// several processes, and its debug log reads as one (D11).
func TestDebugAppends601(t *testing.T) {
	root := t.TempDir()
	run := func(msg string) {
		if err := Open(root, DebugPath(root)); err != nil {
			t.Fatal(err)
		}
		Debug(Fields{}, msg)
		Close()
	}
	run("first")
	run("second")
	got := records(t, DebugPath(root))
	if len(got) != 2 || got[0]["msg"] != "first" || got[1]["msg"] != "second" {
		t.Errorf("debug.log = %v, want both runs, in order", got)
	}
}

// TestOpenRotatesDebug601: Open rotates a debug log over rotateSize,
// like aur-curator.log.
func TestOpenRotatesDebug601(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, Dir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DebugPath(root), make([]byte, rotateSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Open(root, DebugPath(root)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Close)
	if _, err := os.Stat(DebugPath(root) + ".1.gz"); err != nil {
		t.Errorf("no debug.log.1.gz after Open: %v", err)
	}
	if st, err := os.Stat(DebugPath(root)); err != nil || st.Size() != 0 {
		t.Errorf("debug.log after rotation: %v, %v; want a new empty file", st, err)
	}
}

// TestOpenFailsLeavesStderr601: a debug log that cannot be opened is an
// error (#518: said, not skipped), and records still go somewhere.
func TestOpenFailsLeavesStderr601(t *testing.T) {
	root := t.TempDir()
	err := Open(root, filepath.Join(root, "missing", "debug.log"))
	if err == nil {
		Close()
		t.Fatal("Open with an unopenable debug log returned nil")
	}
	if !strings.Contains(err.Error(), filepath.Join(root, "missing")) {
		t.Errorf("error %q does not name the path", err)
	}
	if DebugEnabled() {
		t.Error("debug enabled after a failed Open")
	}
}

// TestConcurrent601: records written at once are whole lines (run with
// -race too).
func TestConcurrent601(t *testing.T) {
	root := open(t, true)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Info(Fields{Pkg: "p"}, "e", "i", string(rune('a'+i%26)))
			Debug(Fields{}, "d")
		}()
	}
	wg.Wait()
	if got := len(records(t, MainPath(root))); got != 50 {
		t.Errorf("aur-curator.log has %d records, want 50", got)
	}
	if got := len(records(t, DebugPath(root))); got != 100 {
		t.Errorf("debug.log has %d records, want 100", got)
	}
}

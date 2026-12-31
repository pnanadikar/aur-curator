package trace

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/applog/applogtest"
)

// The log writer is global: tests that open it do not run in parallel.

// debugRecords opens the writer with a debug log on a fresh root and
// returns a function reading the debug log's records.
func debugRecords(t *testing.T) func() []applogtest.Record {
	t.Helper()
	return debugLog(t).records
}

type debugFile struct {
	t    *testing.T
	path string
}

func (d debugFile) records() []applogtest.Record { return applogtest.Records(d.t, d.path) }

// raw is the debug log as written.
func (d debugFile) raw() string {
	b, err := os.ReadFile(d.path)
	if err != nil {
		d.t.Fatal(err)
	}
	return string(b)
}

func debugLog(t *testing.T) debugFile {
	t.Helper()
	root := t.TempDir()
	applogtest.Open(t, root, true)
	return debugFile{t: t, path: applog.DebugPath(root)}
}

func TestLogIsNoOpWithUntaggedContext(t *testing.T) {
	recs := debugRecords(t)
	Log(context.Background(), "test", "key", "val")
	if got := recs(); len(got) != 0 {
		t.Errorf("untagged context wrote %v", got)
	}
}

// TestNothingWithoutDebugLog601: with no debug log, Start and Log write
// nothing, to either file.
func TestNothingWithoutDebugLog601(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	ctx := Start(context.Background(), "fetch")
	Log(ctx, "event", "k", "v")
	if got := applogtest.Main(t, root); len(got) != 0 {
		t.Errorf("aur-curator.log = %v, want nothing", got)
	}
	if _, ok := IDFromContext(ctx); !ok {
		t.Error("Start minted no ID with the debug log off")
	}
}

// TestStartAndLog601: a start record with the action, then the event,
// both with the trace ID and the action as op (#605), at DEBUG; the start
// record has no field of its own.
func TestStartAndLog601(t *testing.T) {
	recs := debugRecords(t)
	ctx := Start(context.Background(), "test-action")
	Log(ctx, "event-one", "foo", "bar")
	id, _ := IDFromContext(ctx)

	got := recs()
	if len(got) != 2 {
		t.Fatalf("records = %v, want start and event-one", got)
	}
	if got[0].Str("msg") != "start" || len(got[0]) != 5 {
		t.Errorf("start record = %v, want time, level, msg, trace, op", got[0])
	}
	if got[1].Str("msg") != "event-one" || got[1].Str("foo") != "bar" {
		t.Errorf("event record = %v", got[1])
	}
	for _, r := range got {
		if r.Str("trace") != id || r.Str("op") != "test-action" || r.Str("level") != "DEBUG" {
			t.Errorf("record %v: want trace %q, op test-action, at DEBUG", r, id)
		}
		if _, ok := r["pkg"]; ok {
			t.Errorf("record %v has a pkg; the context has none", r)
		}
	}
}

// TestKeyValues601: the caller's keys in the caller's order, values as
// JSON; a non-string key is skipped.
func TestKeyValues601(t *testing.T) {
	d := debugLog(t)
	ctx := Start(context.Background(), "a")
	Log(ctx, "ev", "zebra", "z", "apple", "a", 42, "dropped", "count", 42, "ratio", 3.14)

	r := d.records()[1]
	if r.Str("zebra") != "z" || r.Str("apple") != "a" || r["count"] != float64(42) || r["ratio"] != 3.14 {
		t.Errorf("record = %v", r)
	}
	if _, ok := r["dropped"]; ok {
		t.Errorf("a non-string key's value was kept: %v", r)
	}
	b := d.raw()
	if i, j := strings.Index(b, `"zebra"`), strings.Index(b, `"apple"`); i < 0 || j < 0 || i > j {
		t.Errorf("keys not in call order: %s", b)
	}
}

// TestIDs601: IDs are distinct, "<prefix>-<n>", with one prefix per
// process (D14).
func TestIDs601(t *testing.T) {
	re := regexp.MustCompile(`^([0-9a-f]{4})-(\d+)$`)
	id1, _ := IDFromContext(Start(context.Background(), "a"))
	id2, _ := IDFromContext(Start(context.Background(), "b"))
	m1, m2 := re.FindStringSubmatch(id1), re.FindStringSubmatch(id2)
	if m1 == nil || m2 == nil {
		t.Fatalf("IDs %q, %q are not <prefix>-<n>", id1, id2)
	}
	if id1 == id2 {
		t.Errorf("two Starts gave one ID %q", id1)
	}
	if m1[1] != m2[1] || m1[1] != processPrefix {
		t.Errorf("prefixes %q, %q, want the process's %q", m1[1], m2[1], processPrefix)
	}
}

func TestIDFromContextReturnsIDForStartedContext(t *testing.T) {
	d := debugLog(t)
	ctx := Start(context.Background(), "a")
	id, ok := IDFromContext(ctx)
	if !ok || id == "" {
		t.Fatalf("IDFromContext = %q, %v", id, ok)
	}
	if got := d.records()[0].Str("trace"); got != id {
		t.Errorf("IDFromContext %q, start record's trace %q", id, got)
	}
}

func TestIDFromContextReturnsFalseForUntaggedContext(t *testing.T) {
	if id, ok := IDFromContext(context.Background()); ok || id != "" {
		t.Errorf("IDFromContext(Background) = %q, %v", id, ok)
	}
}

func TestIDFromContextPreservedThroughWithCancel(t *testing.T) {
	parent := Start(context.Background(), "a")
	child, cancel := context.WithCancel(parent)
	defer cancel()
	pid, _ := IDFromContext(parent)
	cid, ok := IDFromContext(child)
	if !ok || cid != pid {
		t.Errorf("child ID %q, %v; parent %q", cid, ok, pid)
	}
}

func TestIDFromContextReturnsFalseForNilContext(t *testing.T) {
	if _, ok := IDFromContext(nil); ok { //nolint:staticcheck // intentionally testing nil handling
		t.Error("IDFromContext(nil) = true")
	}
}

// TestFields605: Start stores the action as op and keeps a package the
// context has; WithPackage stores the package and keeps the trace; a nil
// context has no fields and WithPackage takes it as Background.
func TestFields605(t *testing.T) {
	if f := Fields(nil); f != (applog.Fields{}) { //nolint:staticcheck // a nil context is what is tested
		t.Errorf("Fields(nil) = %+v, want none", f)
	}
	ctx := WithPackage(Start(context.Background(), "fetch"), "yay")
	id, _ := IDFromContext(ctx)
	if f := Fields(ctx); f.Trace != id || f.Op != "fetch" || f.Pkg != "yay" {
		t.Errorf("Fields = %+v, want trace %q, op fetch, pkg yay", f, id)
	}
	if f := Fields(Start(WithPackage(context.Background(), "yay"), "check1")); f.Op != "check1" || f.Pkg != "yay" {
		t.Errorf("Start over a package: %+v, want op check1, pkg yay", f)
	}
	if f := Fields(WithPackage(nil, "yay")); f.Pkg != "yay" || f.Trace != "" { //nolint:staticcheck // a nil context is what is tested
		t.Errorf("WithPackage(nil) = %+v, want pkg yay and no trace", f)
	}
}

// TestRun666: Run names this process as its trace IDs do, with a start that
// is not after now.
func TestRun666(t *testing.T) {
	prefix, start := Run()
	id, _ := IDFromContext(Start(context.Background(), "x"))
	if prefix == "" || !strings.HasPrefix(id, prefix+"-") {
		t.Errorf("prefix %q, trace ID %q", prefix, id)
	}
	if start.IsZero() || start.After(time.Now()) || time.Since(start) > time.Hour {
		t.Errorf("start %v", start)
	}
}

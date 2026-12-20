package errorlog

import (
	"context"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/trace"
)

// The log writer is global: no test here runs in parallel. Files, modes
// and appending are internal/applog's (its tests).

// TestLog601: one ERROR record: the message as msg, the subsystem as
// source, the trace ID when the context has one, none when it has not.
func TestLog601(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	ctx := trace.Start(context.Background(), "build")
	id, _ := trace.IDFromContext(ctx)

	Log(ctx, "build", "makepkg failed")
	Log(context.Background(), "catalog", "no trace here")
	Logf(context.Background(), "fetch", "%s: %d", "yay", 3)

	got := applogtest.Errors(t, root)
	if len(got) != 3 {
		t.Fatalf("records = %v, want 3", got)
	}
	want := []struct{ source, msg, trace string }{
		{"build", "makepkg failed", id},
		{"catalog", "no trace here", ""},
		{"fetch", "yay: 3", ""},
	}
	for i, w := range want {
		r := got[i]
		if r.Str("source") != w.source || r.Str("msg") != w.msg || r.Str("trace") != w.trace {
			t.Errorf("record %d = %v, want source %q msg %q trace %q", i, r, w.source, w.msg, w.trace)
		}
		if _, has := r["trace"]; has != (w.trace != "") {
			t.Errorf("record %d: trace field present = %v", i, has)
		}
	}
}

// TestContextFields605: an error record carries the context's op and
// package, and neither when the context has none.
func TestContextFields605(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	Log(trace.WithPackage(trace.Start(context.Background(), "load"), "yay"), "state", "not read")
	Log(trace.WithPackage(context.Background(), "yay"), "state", "package only")
	Log(context.Background(), "catalog", "nothing")

	got := applogtest.Errors(t, root)
	if len(got) != 3 {
		t.Fatalf("records = %v, want 3", got)
	}
	if r := got[0]; r.Str("trace") == "" || r.Str("op") != "load" || r.Str("pkg") != "yay" {
		t.Errorf("record = %v, want a trace, op load, pkg yay", r)
	}
	if r := got[1]; r.Str("pkg") != "yay" {
		t.Errorf("record = %v, want pkg yay", r)
	}
	for _, k := range []string{"trace", "op"} {
		if _, has := got[1][k]; has {
			t.Errorf("record has %s without a trace: %v", k, got[1])
		}
	}
	for _, k := range []string{"trace", "op", "pkg"} {
		if _, has := got[2][k]; has {
			t.Errorf("record without context fields has %s: %v", k, got[2])
		}
	}
}

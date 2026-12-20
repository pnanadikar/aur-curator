package activitylog

import (
	"context"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/trace"
)

// The log writer is global: no test here runs in parallel. Files, modes,
// appending and concurrent writes are internal/applog's (its tests).

// TestLog601: one INFO record: the event as msg, the package as pkg, the
// trace ID when the context has one, then the key/values in call order.
func TestLog601(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	ctx := trace.Start(context.Background(), "merge")
	id, _ := trace.IDFromContext(ctx)

	Log(ctx, "merge", "yay", "status", "failed", "error", "boom")
	Log(context.Background(), "approve", "pacman")

	got := applogtest.Activity(t, root)
	if len(got) != 2 {
		t.Fatalf("records = %v, want 2", got)
	}
	m := got[0]
	if m.Str("msg") != "merge" || m.Str("pkg") != "yay" || m.Str("status") != "failed" || m.Str("error") != "boom" || m.Str("trace") != id {
		t.Errorf("merge record = %v", m)
	}
	if _, has := got[1]["trace"]; has {
		t.Errorf("record without a trace context has a trace: %v", got[1])
	}
	raw, err := os.ReadFile(applog.MainPath(root))
	if err != nil {
		t.Fatal(err)
	}
	line := strings.SplitN(string(raw), "\n", 2)[0]
	if i, j := strings.Index(line, `"status"`), strings.Index(line, `"error"`); i < 0 || i > j {
		t.Errorf("key/values not in call order: %s", line)
	}
}

// TestCommentTruncated: a comment over 200 runes keeps 200 runes, on a
// rune boundary, and "..."; other values are not cut.
func TestCommentTruncated(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	long := strings.Repeat("a", 199) + "€€€" + strings.Repeat("b", 50)

	Log(context.Background(), "approve", "pacman", "comment", long, "other", long)

	r := applogtest.Activity(t, root)[0]
	c := r.Str("comment")
	if want := strings.Repeat("a", 199) + "€..."; c != want {
		t.Errorf("comment = %q (%d runes), want 199 a's, one €, ...", c, utf8.RuneCountInString(c))
	}
	if r.Str("other") != long {
		t.Error("a value other than comment was cut")
	}
}

// TestContextFields605: an activity record carries the context's op; its
// pkg is the package it is given, over the context's.
func TestContextFields605(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	ctx := trace.WithPackage(trace.Start(context.Background(), "approve"), "other")
	Log(ctx, "approve", "yay")

	r := applogtest.Activity(t, root)[0]
	if r.Str("op") != "approve" || r.Str("pkg") != "yay" || r.Str("trace") == "" {
		t.Errorf("record = %v, want op approve, pkg yay (given, not the context's), a trace", r)
	}
}

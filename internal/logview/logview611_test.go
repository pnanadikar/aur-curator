package logview

import (
	"bytes"
	"compress/gzip"
	"errors"
	"strings"
	"testing"
	"time"
)

// localTime is ts as the view shows it.
func localTime(t *testing.T, ts string) string {
	t.Helper()
	tm, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		t.Fatal(err)
	}
	return tm.Local().Format(timeLayout)
}

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// lines is the view's text as fields per line: the columns' padding is
// tabwriter's, so the tests compare what is in each line, not its spaces.
func lines(text string) [][]string {
	var out [][]string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		out = append(out, strings.Fields(l))
	}
	return out
}

const (
	t1 = "2026-12-20T10:00:01+05:30"
	t2 = "2026-12-20T10:00:02+05:30"
	t3 = "2026-12-20T10:00:03+05:30"
)

var log611 = strings.Join([]string{
	`{"time":"` + t1 + `","level":"INFO","msg":"merge","trace":"a3f9-1","op":"merge","pkg":"yay","from":"aaa","to":"bbb","local_commits":"0"}`,
	`{"time":"` + t2 + `","level":"ERROR","msg":"build failed","trace":"a3f9-2","op":"build","pkg":"yay","source":"build","kept":"/w","cause":"boom","hint":"no network","err":"makepkg failed: boom"}`,
	`not a record`,
	`{"time":"` + t3 + `","level":"WARN","msg":"AUR update check failed","source":"aur","cause":"timeout","err":"aur: timeout"}`,
	`{"time":"` + t3 + `","level":"DEBUG","msg":"handoff","trace":"a3f9-3"}`,
	``,
}, "\n")

// TestErrorsView611: menu 5 holds the WARN and ERROR records and the
// lines that are not records, newest first; cause and err come first
// among the k=v wherever the record has them, the rest in record order,
// op and trace last, every value quoted.
func TestErrorsView611(t *testing.T) {
	text, n := Render(Errors, []Source{{Name: "aur-curator.log", Data: []byte(log611)}})
	if n != 3 {
		t.Fatalf("lines = %d, want 3:\n%s", n, text)
	}
	want := [][]string{
		{"TIME", "LEVEL", "SOURCE", "PKG", "MSG"},
		append(strings.Fields(localTime(t, t3)), "WARN", "aur", "-", "AUR", "update", "check", "failed", `cause="timeout"`, `err="aur:`, `timeout"`),
		{"-", "?", "-", "-", `"not`, `a`, `record"`},
		append(strings.Fields(localTime(t, t2)), "ERROR", "build", "yay", "build", "failed", `cause="boom"`, `err="makepkg`, `failed:`, `boom"`,
			`kept="/w"`, `hint="no`, `network"`, `op="build"`, `trace="a3f9-2"`),
	}
	got := lines(text)
	if strings.Join(flatten(got), "|") != strings.Join(flatten(want), "|") {
		t.Errorf("view =\n%s\nwant fields\n%q", text, want)
	}
	// The columns line up: every row's MSG starts where the header's does.
	rows := strings.Split(strings.TrimRight(text, "\n"), "\n")
	col := strings.Index(rows[0], "MSG")
	if !strings.HasPrefix(rows[1][col:], "AUR update") || !strings.HasPrefix(rows[3][col:], "build failed") {
		t.Errorf("columns not aligned:\n%s", text)
	}
}

// TestActivityView611: menu 6 holds the INFO records only, its fields
// in record order, op and trace last.
func TestActivityView611(t *testing.T) {
	text, n := Render(Activity, []Source{{Name: "aur-curator.log", Data: []byte(log611)}})
	if n != 1 {
		t.Fatalf("lines = %d, want 1:\n%s", n, text)
	}
	want := [][]string{
		{"TIME", "EVENT", "PKG"},
		append(strings.Fields(localTime(t, t1)), "merge", "yay", `from="aaa"`, `to="bbb"`, `local_commits="0"`, `op="merge"`, `trace="a3f9-1"`),
	}
	if got := lines(text); strings.Join(flatten(got), "|") != strings.Join(flatten(want), "|") {
		t.Errorf("view =\n%s\nwant fields\n%q", text, want)
	}
}

// TestValuesCannotForgeLines611: a value's newline, tab, escape and bidi
// control show as escapes; a record is one line however its text reads.
func TestValuesCannotForgeLines611(t *testing.T) {
	rec := `{"time":"` + t1 + `","level":"ERROR","msg":"two\nlines","source":"git","err":"a\tb\u001b[31m\r\u202e\n2026-12-20 10:00:00  ERROR  forged"}` + "\n"
	text, n := Render(Errors, []Source{{Name: "aur-curator.log", Data: []byte(rec)}})
	if n != 1 || strings.Count(text, "\n") != 2 {
		t.Fatalf("view has %d records, %d lines; want 1 and 2:\n%s", n, strings.Count(text, "\n"), text)
	}
	for _, want := range []string{`"two\nlines"`, `err="a\tb\x1b[31m\r\u202e\n2026-12-20 10:00:00  ERROR  forged"`} {
		if !strings.Contains(text, want) {
			t.Errorf("view lacks %s:\n%s", want, text)
		}
	}
	if strings.ContainsAny(text, "\x1b\r\u202e\t") {
		t.Errorf("view holds a raw hidden character or tab: %q", text)
	}
}

// TestRotatedCopies611: the rotated copies are read after the current
// file, newest first across all; one that cannot be read is a line at
// its place, and the rest is shown.
func TestRotatedCopies611(t *testing.T) {
	rec := func(ts, msg string) string {
		return `{"time":"` + ts + `","level":"INFO","msg":"` + msg + `","pkg":"p"}` + "\n"
	}
	sources := []Source{
		{Name: "aur-curator.log", Data: []byte(rec(t3, "publish"))},
		{Name: "aur-curator.log.1.gz", Data: gz(t, rec(t1, "merge")+rec(t2, "build")), Gzip: true},
		{Name: "aur-curator.log.2.gz", Data: []byte("this is not gzip data"), Gzip: true},
		{Name: "aur-curator.log.3.gz", Err: errors.New("permission denied"), Gzip: true},
	}
	text, n := Render(Activity, sources)
	if n != 5 {
		t.Fatalf("lines = %d, want 5:\n%s", n, text)
	}
	rows := strings.Split(strings.TrimRight(text, "\n"), "\n")[1:]
	for i, want := range []string{" publish ", " build ", " merge ", "--- aur-curator.log.2.gz not read: gzip: invalid header ---", "--- aur-curator.log.3.gz not read: permission denied ---"} {
		if !strings.Contains(rows[i], want) {
			t.Errorf("row %d = %q, want it to hold %q", i, rows[i], want)
		}
	}
}

// TestRotatedCopyTooLarge611: a copy that decompresses past the cap is
// not read.
func TestRotatedCopyTooLarge611(t *testing.T) {
	big := gz(t, strings.Repeat("x", MaxUncompressed+1))
	text, n := Render(Errors, []Source{{Name: "aur-curator.log.1.gz", Data: big, Gzip: true}})
	if n != 1 || !strings.Contains(text, "--- aur-curator.log.1.gz not read: larger than 64 MiB ---") {
		t.Fatalf("view = %q (%d lines), want the not-read line", text, n)
	}
}

// TestEmptyView611: no record of the view's levels is nothing to show.
func TestEmptyView611(t *testing.T) {
	for _, src := range [][]Source{nil, {{Name: "a", Data: nil}}, {{Name: "a", Data: []byte(`{"level":"DEBUG","msg":"x"}` + "\n")}}} {
		if text, n := Render(Activity, src); n != 0 || text != "" {
			t.Errorf("Render(%v) = %q, %d; want nothing", src, text, n)
		}
	}
	// A line that is not a record is the error log's only.
	if _, n := Render(Activity, []Source{{Name: "a", Data: []byte("garbage\n")}}); n != 0 {
		t.Errorf("activity view shows a line that is not a record")
	}
}

func flatten(rows [][]string) []string {
	var out []string
	for _, r := range rows {
		out = append(out, strings.Join(r, " "))
	}
	return out
}

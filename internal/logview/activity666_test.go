package logview

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// #666 — the activity log shows everything that happened, grouped by run.

// at is a time on 31 Dec, as a record has it: local, so that the view shows
// the same digits wherever the test runs.
func at(clock string) string {
	tm, err := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-31 "+clock, time.Local)
	if err != nil {
		panic(err)
	}
	return tm.Format(time.RFC3339Nano)
}

func run666(prefix, clock string) Run {
	tm, err := time.Parse(time.RFC3339Nano, at(clock))
	if err != nil {
		panic(err)
	}
	return Run{Prefix: prefix, Start: tm}
}

// rec is a record: its time, trace ID ("" for none), level, message,
// package, and further fields as JSON text.
func rec(clock, trace, level, msg, pkg, more string) string {
	s := fmt.Sprintf(`{"time":%q,"level":%q,"msg":%q`, at(clock), level, msg)
	if trace != "" {
		s += fmt.Sprintf(`,"trace":%q,"op":"x"`, trace)
	}
	if pkg != "" {
		s += fmt.Sprintf(`,"pkg":%q`, pkg)
	}
	if more != "" {
		s += "," + more
	}
	return s + "}\n"
}

func view666(t *testing.T, this Run, files ...string) string {
	t.Helper()
	var sources []Source
	for i, f := range files {
		if i == 0 {
			sources = append(sources, Source{Name: "aur-curator.log", Data: []byte(f)})
			continue
		}
		sources = append(sources, Source{Name: fmt.Sprintf("aur-curator.log.%d.gz", i), Data: gz(t, f), Gzip: true})
	}
	text, _ := Render(Activity, sources, this)
	return text
}

func same666(t *testing.T, got string, want ...string) {
	t.Helper()
	if w := strings.Join(want, "\n") + "\n"; got != w {
		t.Errorf("view:\n%s\nwant:\n%s", got, w)
	}
}

// The whole picture: three levels in one list, newest first; a success has
// an empty LEVEL and its fields, a problem its cause alone; one set of
// column widths over all runs; a run that goes on into a rotated copy has
// one heading, with the time of its first record.
func TestActivityView666(t *testing.T) {
	rotated := rec("08:00:00", "bbbb-1", "INFO", "import", "yay", `"commit":"c0"`)
	current := rec("08:05:00", "bbbb-2", "INFO", "publish", "a-much-longer-name", `"version":"1-1","files":["a","b"]`) +
		rec("10:09:15", "aaaa-1", "INFO", "merge", "sysz", `"from":"m1","to":"m2"`) +
		rec("10:10:00", "aaaa-2", "WARN", "AUR update check failed", "", `"source":"aur","cause":"timeout","err":"aur: timeout"`) +
		rec("10:14:02", "aaaa-3", "ERROR", "build failed", "unison", `"source":"build","cause":"Could not resolve all dependencies.","err":"makepkg failed: exit 8","kept":"/w"`) +
		rec("10:15:00", "aaaa-4", "DEBUG", "handoff", "unison", "") + "not a record\n"
	same666(t, view666(t, run666("aaaa", "10:02:11"), current, rotated),
		`TIME                 LEVEL  EVENT                    PKG`,
		`── this session, since 2026-12-31 10:02:11 ──`,
		`2026-12-31 10:14:02  ERROR  build failed             unison              cause="Could not resolve all dependencies."`,
		`2026-12-31 10:10:00  WARN   AUR update check failed  -                   cause="timeout"`,
		`2026-12-31 10:09:15         merge                    sysz                from="m1" to="m2"`,
		`── earlier run, 2026-12-31 08:00:00 ──`,
		`2026-12-31 08:05:00         publish                  a-much-longer-name  version="1-1" files="[a b]"`,
		`2026-12-31 08:00:00         import                   yay                 commit="c0"`,
	)
}

// This session has no record yet: its heading says so, and an earlier run's
// records are not taken for its own.
func TestActivityNothingYet666(t *testing.T) {
	same666(t, view666(t, run666("aaaa", "10:02:11"), rec("09:00:00", "bbbb-1", "INFO", "merge", "yay", "")),
		`TIME                 LEVEL  EVENT  PKG`,
		`── this session, since 2026-12-31 10:02:11: nothing yet ──`,
		`── earlier run, 2026-12-31 09:00:00 ──`,
		`2026-12-31 09:00:00         merge  yay`,
	)
}

// A problem without a cause shows its fields: they are all it has to say.
func TestActivityProblemWithoutCause666(t *testing.T) {
	same666(t, view666(t, run666("aaaa", "10:00:00"),
		rec("10:01:00", "aaaa-1", "WARN", "package skipped", "yay", `"source":"catalog","reason":"no remote"`)+
			rec("10:02:00", "aaaa-2", "ERROR", "check failed", "", `"source":"check"`)),
		`TIME                 LEVEL  EVENT            PKG`,
		`── this session, since 2026-12-31 10:00:00 ──`,
		`2026-12-31 10:02:00  ERROR  check failed     -`,
		`2026-12-31 10:01:00  WARN   package skipped  yay  reason="no remote"`,
	)
}

// A record without a trace ID: this session's when it is not older than its
// start, also as its only record; else of the run of the record before it,
// also when that is in a rotated copy.
func TestActivityNoTrace666(t *testing.T) {
	this := run666("aaaa", "10:00:00")
	same666(t, view666(t, this,
		rec("09:01:00", "", "ERROR", "Pager failed", "", `"cause":"old"`)+
			rec("09:02:00", "cccc-1", "INFO", "merge", "p", "")+
			rec("10:00:00", "", "ERROR", "Pager failed", "", `"cause":"new"`),
		rec("09:00:00", "bbbb-1", "INFO", "build", "p", "")),
		`TIME                 LEVEL  EVENT         PKG`,
		`── this session, since 2026-12-31 10:00:00 ──`,
		`2026-12-31 10:00:00  ERROR  Pager failed  -    cause="new"`,
		`── earlier run, 2026-12-31 09:02:00 ──`,
		`2026-12-31 09:02:00         merge         p`,
		`── earlier run, 2026-12-31 09:00:00 ──`,
		`2026-12-31 09:01:00  ERROR  Pager failed  -    cause="old"`,
		`2026-12-31 09:00:00         build         p`,
	)
}

// A copy that cannot be read is a line at its place. It neither starts a run
// nor ends one, and does not disturb the columns.
func TestActivityUnreadCopy666(t *testing.T) {
	text, n := Render(Activity, []Source{
		{Name: "aur-curator.log", Data: []byte(rec("09:02:00", "bbbb-2", "INFO", "merge", "a-long-name", `"from":"x"`))},
		{Name: "aur-curator.log.1.gz", Err: errors.New("permission denied")},
		{Name: "aur-curator.log.2.gz", Data: gz(t, rec("09:00:00", "bbbb-1", "INFO", "build", "p", `"build_id":"1"`)), Gzip: true},
	}, run666("aaaa", "10:00:00"))
	if n != 3 {
		t.Errorf("%d lines, want 3", n)
	}
	same666(t, text,
		`TIME                 LEVEL  EVENT  PKG`,
		`── this session, since 2026-12-31 10:00:00: nothing yet ──`,
		`── earlier run, 2026-12-31 09:00:00 ──`,
		`2026-12-31 09:02:00         merge  a-long-name  from="x"`,
		`--- aur-curator.log.1.gz not read: permission denied ---`,
		`2026-12-31 09:00:00         build  p            build_id="1"`,
	)
}

// A value's text can neither forge a heading or a line, nor hide what it
// says (#491).
func TestActivityCannotForge666(t *testing.T) {
	text := view666(t, run666("aaaa", "10:00:00"),
		rec("10:01:00", "aaaa-1", "ERROR", "build failed", "p", `"cause":"x\n── this session, since 1999 ──\n\u001b[2J\u202e"`)+
			rec("10:02:00", "aaaa-2", "ERROR", "p\n── earlier run ──", "", ""))
	if n := strings.Count(text, "\n"); n != 4 {
		t.Errorf("%d lines, want 4:\n%s", n, text)
	}
	if strings.ContainsAny(text, "\x1b\u202e") {
		t.Errorf("a raw hidden character: %q", text)
	}
	headings := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "──") {
			headings++
		}
	}
	if headings != 1 {
		t.Errorf("%d headings, want 1:\n%s", headings, text)
	}
}

// The error log is what it was before #666, byte for byte.
func TestErrorsViewUnchanged666(t *testing.T) {
	text, n := Render(Errors, []Source{
		{Name: "aur-curator.log", Data: []byte(errorsLog666())},
		{Name: "aur-curator.log.1.gz", Err: errors.New("permission denied")},
	}, run666("aaaa", "10:00:00"))
	if n != 4 || text != errorsView666 {
		t.Errorf("%d lines:\n%s\nwant 4:\n%s", n, text, errorsView666)
	}
}

func errorsLog666() string {
	return rec("10:01:00", "aaaa-1", "INFO", "merge", "yay", `"from":"m1"`) +
		rec("10:02:00", "aaaa-2", "ERROR", "build failed", "unison", `"source":"build","kept":"/w","cause":"boom","err":"makepkg failed: boom"`) +
		"\r\nnot a record\n" +
		rec("10:03:00", "", "WARN", "AUR update check failed", "", `"source":"aur","cause":"timeout","err":"aur: timeout"`)
}

// errorsView666 is what the code before #666 made of errorsLog666.
const errorsView666 = `TIME                 LEVEL  SOURCE  PKG     MSG                      
2026-12-31 10:03:00  WARN   aur     -       AUR update check failed  cause="timeout" err="aur: timeout"
-                    ?      -       -       "not a record"           
2026-12-31 10:02:00  ERROR  build   unison  build failed             cause="boom" err="makepkg failed: boom" kept="/w" op="x" trace="aaaa-2"
--- aur-curator.log.1.gz not read: permission denied ---
`

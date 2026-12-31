package logview

import (
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// Run is the running aur-curator, for the activity log's first heading:
// the prefix of its trace IDs, and when it started (#666).
type Run struct {
	Prefix string
	Start  time.Time
}

// entry is one line of the activity log before the headings are set: a
// record, or a note on a file that could not be read.
type entry struct {
	columns string // tab-separated; "" for a note
	note    string
	time    string // the record's time, as the record has it
	run     string // the prefix of its trace ID; "" when it has none
}

// renderActivity is the activity log: the INFO, WARN and ERROR records of
// sources, newest first, under a heading for each run of aur-curator, this
// one first (tui-dashboard-wireframe.md § 1, #666). It returns the text and
// how many lines it holds besides the header and the headings.
func renderActivity(sources []Source, this Run) (string, int) {
	var entries []entry
	for _, src := range sources {
		data, note := src.read()
		if note != "" {
			entries = append(entries, entry{note: note})
			continue
		}
		file := activityEntries(data)
		slices.Reverse(file)
		entries = append(entries, file...)
	}
	if len(entries) == 0 {
		return "", 0
	}
	assignRuns(entries, this)

	rows := alignActivity(entries)
	var b strings.Builder
	b.WriteString(rows[0] + "\n")
	if this.Prefix != "" {
		b.WriteString(sessionHeading(entries, this) + "\n")
	}
	shown := this.Prefix // the run whose heading was written last
	for i, e := range entries {
		if e.note == "" && e.run != shown {
			b.WriteString("── earlier run, " + showTime(firstOf(entries[i:])) + " ──\n")
			shown = e.run
		}
		b.WriteString(rows[i+1] + "\n")
	}
	return sanitize.Escape(b.String()), len(entries)
}

// activityEntries is one file's records for the activity log, in file order
// (oldest first). A line that is not a record is left out: the error log
// shows it.
func activityEntries(data []byte) []entry {
	var out []entry
	for _, line := range recordLines(data) {
		rec, err := parse(line)
		if err != nil {
			continue
		}
		level, details := rec.get(keyLevel), ""
		switch level {
		case "INFO":
			level, details = "", rec.fields()
		case "WARN", "ERROR":
			// The cause is what the user needs here; the error log has
			// the whole error and its fields.
			if cause := rec.get(keyCause); cause != "" {
				details = keyCause + "=" + quote(cause)
			} else {
				details = rec.fields()
			}
		default:
			continue
		}
		run, _, _ := strings.Cut(rec.get(keyTrace), "-")
		out = append(out, entry{
			columns: strings.Join([]string{showTime(rec.get(keyTime)), level, column(rec.get(keyMsg)), column(rec.get(keyPkg)), details}, "\t"),
			time:    rec.get(keyTime),
			run:     run,
		})
	}
	return out
}

// assignRuns gives every record without a trace ID its run: this one when
// the record is not older than its start, else the run of the record before
// it. entries are newest first.
func assignRuns(entries []entry, this Run) {
	before := ""
	for i := len(entries) - 1; i >= 0; i-- {
		e := &entries[i]
		if e.note != "" {
			continue
		}
		if e.run == "" {
			e.run = before
			if t, err := time.Parse(time.RFC3339Nano, e.time); err == nil && this.Prefix != "" && !t.Before(this.Start) {
				e.run = this.Prefix
			}
		}
		before = e.run
	}
}

// alignActivity is the header and one line for each entry, the columns
// aligned across all of them. The headings are not written through the
// tabwriter: a line without columns would start a new alignment.
func alignActivity(entries []entry) []string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	// Writes to a strings.Builder do not fail.
	_, _ = fmt.Fprintln(tw, "TIME\tLEVEL\tEVENT\tPKG\t")
	for _, e := range entries {
		if e.note == "" {
			_, _ = fmt.Fprintln(tw, e.columns)
		}
	}
	_ = tw.Flush()
	aligned := strings.Split(b.String(), "\n")

	rows := []string{strings.TrimRight(aligned[0], " ")}
	next := 1
	for _, e := range entries {
		if e.note != "" {
			rows = append(rows, e.note)
			continue
		}
		rows = append(rows, strings.TrimRight(aligned[next], " "))
		next++
	}
	return rows
}

// sessionHeading is this run's heading. It says so when the run has no
// record yet, so that an earlier run's are not taken for its own.
func sessionHeading(entries []entry, this Run) string {
	nothing := ": nothing yet"
	if slices.ContainsFunc(entries, func(e entry) bool { return e.note == "" && e.run == this.Prefix }) {
		nothing = ""
	}
	return "── this session, since " + this.Start.Local().Format(timeLayout) + nothing + " ──"
}

// firstOf is the time of the first, so oldest, record of the run that
// entries begin with. entries are newest first.
func firstOf(entries []entry) string {
	first := entries[0].time
	for _, e := range entries {
		if e.note != "" {
			continue
		}
		if e.run != entries[0].run {
			break
		}
		first = e.time
	}
	return first
}

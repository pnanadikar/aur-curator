// Package logview turns aur-curator.log and its rotated copies into the
// Nav Menu's two views: the error log (WARN and ERROR records) and the
// activity log (INFO records), newest first, one line per record in
// aligned columns (tui-dashboard-wireframe.md § 1, #611).
//
// It is pure: bytes in, text out. Reading the files is the caller's
// (screens.OpenLog). A decoded record's values hold the raw text of git,
// makepkg and the AUR, newlines and hidden characters included, so every
// value is Go-quoted and the whole view goes through sanitize.Escape: a
// value can neither forge a line of the view nor hide what it says.
package logview

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pramod/aur-curator/internal/sanitize"
)

// View is one of the Nav Menu's two views of aur-curator.log.
type View int

const (
	// Errors is the error log, menu 5: WARN and ERROR records, and any
	// line that is not a record.
	Errors View = iota
	// Activity is the activity log, menu 6: INFO records.
	Activity
)

// MaxUncompressed is the most a rotated copy is decompressed to; a copy
// that holds more is not read (a damaged or swapped file must not make
// the TUI read without limit).
const MaxUncompressed = 64 << 20

// Source is one file of the log: its name (as the view names it), its
// bytes as read, and whether they are gzip'd (a rotated copy). Err is a
// read that failed: the view says so at the file's place.
type Source struct {
	Name string
	Data []byte
	Gzip bool
	Err  error
}

// timeLayout is how the view shows a record's time: local, to the second.
const timeLayout = "2006-01-02 15:04:05"

// Render returns v's text from sources, which come newest first (the
// current file, then .1.gz, .2.gz, .3.gz), and how many lines it holds
// besides the header: records, lines that are not records (Errors only),
// and notes for files that could not be read. With none, the view is
// empty, and the caller says so instead of paging it.
func Render(v View, sources []Source) (string, int) {
	var rows []string
	for _, src := range sources {
		data, err := src.Data, src.Err
		if err == nil && src.Gzip {
			data, err = gunzip(data)
		}
		if err != nil {
			rows = append(rows, fmt.Sprintf("--- %s not read: %s ---", src.Name, err))
			continue
		}
		rows = append(rows, reversed(fileRows(v, data))...)
	}
	if len(rows) == 0 {
		return "", 0
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	// Writes to a strings.Builder do not fail.
	_, _ = fmt.Fprintln(tw, header(v))
	for _, r := range rows {
		_, _ = fmt.Fprintln(tw, r)
	}
	_ = tw.Flush()
	return sanitize.Escape(b.String()), len(rows)
}

func header(v View) string {
	if v == Activity {
		return "TIME\tEVENT\tPKG\t"
	}
	return "TIME\tLEVEL\tSOURCE\tPKG\tMSG\t"
}

// gunzip decompresses a rotated copy, up to MaxUncompressed.
func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(zr, MaxUncompressed+1))
	if err != nil {
		return nil, err
	}
	if len(out) > MaxUncompressed {
		return nil, fmt.Errorf("larger than %d MiB", MaxUncompressed>>20)
	}
	return out, nil
}

// fileRows is one file's rows for v, in file order (oldest first).
func fileRows(v View, data []byte) []string {
	var rows []string
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimRight(line, "\r")
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		rec, err := parse(line)
		if err != nil {
			// Not a record: a crash in the middle of a write. The error
			// log shows it; the activity log has nothing to say about it.
			if v == Errors {
				rows = append(rows, "-\t?\t-\t-\t"+quote(string(line))+"\t")
			}
			continue
		}
		if row, ok := rec.row(v); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func reversed(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[len(rows)-1-i] = r
	}
	return out
}

// field is one key and its value as the view shows it, unquoted.
type field struct{ key, value string }

// record is a decoded record's fields, in the order it holds them.
type record []field

func (r record) get(key string) string {
	for _, f := range r {
		if f.key == key {
			return f.value
		}
	}
	return ""
}

// errNotObject is a line that is JSON but not an object.
var errNotObject = errors.New("not a JSON object")

// parse decodes one line into its fields, keeping their order: the
// view's k=v follow the record's (domain.md § Workspace → Logs).
func parse(line []byte) (record, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errNotObject
	}
	var rec record
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errNotObject
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		rec = append(rec, field{key, valueText(raw)})
	}
	if _, err := dec.Token(); err != nil { // the closing '}'
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("text after the record")
	}
	return rec, nil
}

// valueText is a value as %v would say it, as the writer wrote it
// (domain.md § Workspace → Logs): a string as itself, a list of strings
// as [a b], anything else as its JSON.
func valueText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return "[" + strings.Join(list, " ") + "]"
	}
	return string(raw)
}

// The record's own fields: not shown as k=v, or shown in their column.
const (
	keyTime   = "time"
	keyLevel  = "level"
	keyMsg    = "msg"
	keySource = "source"
	keyPkg    = "pkg"
	keyOp     = "op"
	keyTrace  = "trace"
	keyCause  = "cause"
	keyErr    = "err"
)

// row is the record's line in v, and whether v shows it.
func (r record) row(v View) (string, bool) {
	level := r.get(keyLevel)
	switch v {
	case Errors:
		if level != "ERROR" && level != "WARN" {
			return "", false
		}
		cols := []string{showTime(r.get(keyTime)), level, column(r.get(keySource)), column(r.get(keyPkg)), column(r.get(keyMsg))}
		kv := r.pairs(keyCause, keyErr)
		return strings.Join(cols, "\t") + "\t" + kv, true
	case Activity:
		if level != "INFO" {
			return "", false
		}
		cols := []string{showTime(r.get(keyTime)), column(r.get(keyMsg)), column(r.get(keyPkg))}
		return strings.Join(cols, "\t") + "\t" + r.pairs(), true
	}
	return "", false
}

// pairs is the record's other fields as k="v": first the keys in first
// (when present), then the rest in record order, then op and trace.
func (r record) pairs(first ...string) string {
	shown := map[string]bool{keyTime: true, keyLevel: true, keyMsg: true, keySource: true, keyPkg: true, keyOp: true, keyTrace: true}
	var parts []string
	add := func(f field) {
		parts = append(parts, column(f.key)+"="+quote(f.value))
		shown[f.key] = true
	}
	for _, k := range first {
		for _, f := range r {
			if f.key == k && !shown[k] {
				add(f)
			}
		}
	}
	for _, f := range r {
		if !shown[f.key] {
			add(f)
		}
	}
	for _, k := range []string{keyOp, keyTrace} {
		for _, f := range r {
			if f.key == k {
				parts = append(parts, k+"="+quote(f.value))
			}
		}
	}
	return strings.Join(parts, " ")
}

// showTime is a record's time in local time, or the text as it is when it
// is not RFC 3339.
func showTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return column(s)
	}
	return t.Local().Format(timeLayout)
}

// column is a column's text: itself, unless it holds a character that
// would break the line or the columns, or hide itself (then Go-quoted);
// "-" when empty.
func column(s string) string {
	if s == "" {
		return "-"
	}
	if q := strconv.Quote(s); q[1:len(q)-1] != s {
		return q
	}
	return s
}

// quote is a value Go-quoted: one line, its newlines, tabs and hidden
// characters as escapes.
func quote(s string) string { return strconv.Quote(s) }

package errorlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/applog/applogtest"
)

// causeErr is an error with a Cause, like git's or makepkg's.
type causeErr struct{ text, cause string }

func (e causeErr) Error() string { return e.text }
func (e causeErr) Cause() string { return e.cause }

// fieldErr wraps an error and adds a record field, like a kept workspace.
type fieldErr struct{ err error }

func (e fieldErr) Error() string    { return e.err.Error() }
func (e fieldErr) Unwrap() error    { return e.err }
func (e fieldErr) LogFields() []any { return []any{"kept", "/ws"} }

// TestCause607: the first Cause in the chain, joins walked in order; with
// none, the innermost errors, each said once.
func TestCause607(t *testing.T) {
	git := causeErr{"git [x]: exit status 128: fatal: no", "fatal: no"}
	silent := causeErr{"git [y]: exit status 1", ""}
	leaf := errors.New("permission denied")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"plain", leaf, "permission denied"},
		{"wrapped leaf", fmt.Errorf("read review: %w", leaf), "permission denied"},
		{"wrapped cause", fmt.Errorf("merge check: %w", git), "fatal: no"},
		{"empty cause falls through", fmt.Errorf("a: %w", silent), "git [y]: exit status 1"},
		{"join: first cause", errors.Join(fmt.Errorf("head: %w", leaf), fmt.Errorf("merge: %w", git)), "fatal: no"},
		{"join: leaves once", errors.Join(fmt.Errorf("a: %w", leaf), fmt.Errorf("b: %w", leaf), errors.New("killed")), "permission denied; killed"},
	} {
		if got := Cause(tc.err); got != tc.want {
			t.Errorf("%s: Cause = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestErrorRecord607: msg, then source, cause, err, the caller's fields
// and the chain's, in that order; Warn the same at WARN, err optional.
func TestErrorRecord607(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	err := fieldErr{fmt.Errorf("build: %w", causeErr{"makepkg failed: x", "A failure occurred"})}
	Error(context.Background(), "build", "build failed", err, "file", "a.pkg")
	Warn(context.Background(), "aur", "AUR check failed", errors.New("timeout"))
	Warn(context.Background(), "catalog", "package skipped", nil, "reason", "no remotes")

	main := applogtest.Main(t, root)
	if len(main) != 3 {
		t.Fatalf("records = %v, want 3", main)
	}
	e := main[0]
	if e.Str("level") != "ERROR" || e.Str("msg") != "build failed" || e.Str("cause") != "A failure occurred" ||
		e.Str("err") != "build: makepkg failed: x" || e.Str("file") != "a.pkg" || e.Str("kept") != "/ws" {
		t.Errorf("error record = %v", e)
	}
	if got, want := strings.Join(keys(t, root, 0), ","), "time,level,msg,source,cause,err,file,kept"; got != want {
		t.Errorf("keys = %s, want %s", got, want)
	}
	if w := main[1]; w.Str("level") != "WARN" || w.Str("cause") != "timeout" || w.Str("err") != "timeout" {
		t.Errorf("warning = %v", w)
	}
	if w := main[2]; w.Str("level") != "WARN" || w.Str("reason") != "no remotes" || w["cause"] != nil || w["err"] != nil {
		t.Errorf("warning without an error = %v", w)
	}
}

// keys is the field names of root's i-th record, in written order.
func keys(t *testing.T, root string, i int) []string {
	t.Helper()
	data, err := os.ReadFile(applog.MainPath(root))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(strings.Split(string(data), "\n")[i]))
	var out []string
	if _, err := dec.Token(); err != nil { // {
		t.Fatal(err)
	}
	for dec.More() {
		k, _ := dec.Token()
		out = append(out, k.(string))
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

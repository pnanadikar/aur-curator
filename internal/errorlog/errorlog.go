// Package errorlog records failures and warnings the user should be able
// to read later: one ERROR or WARN record each, in the always-on log,
// <RootPath>/.aur-curator/aur-curator.log (internal/applog, #601).
//
// Each record carries the subsystem as "source", the message as "msg",
// and what the context carries: "trace", "op", "pkg" (#605). An error
// record also keeps the error apart from the message (#607): "cause",
// the reason in its chain, and "err", the whole chain. Before #601 the
// error log was its own file, errors.log, one text line per entry.
package errorlog

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/trace"
)

// Log writes one ERROR record: message, with source (a short label for
// the subsystem, e.g. "catalog", "fetch", "build") and ctx's trace, op
// and pkg, those it carries (internal/trace). For a failure with no error
// value; one with an error goes through Error (#607). It never fails: a
// record that cannot be written to the log goes to stderr
// (internal/applog).
func Log(ctx context.Context, source, message string) {
	applog.Error(trace.Fields(ctx), message, applog.KeySource, source)
}

// Error writes one ERROR record for err (#607): msg says what failed,
// then "cause" (Cause), "err" (err's whole text), kv (alternating key,
// value) and the fields err's chain carries (LogFields). Callers pass the
// error, not its text: a string cannot be unwrapped. A nil err writes
// msg alone.
func Error(ctx context.Context, source, msg string, err error, kv ...any) {
	applog.Error(trace.Fields(ctx), msg, attrs(source, err, kv)...)
}

// Warn writes one WARN record: something was degraded and the program
// carried on (the AUR unreachable, a package skipped), #607. err, when
// not nil, gives "cause" and "err" as in Error.
func Warn(ctx context.Context, source, msg string, err error, kv ...any) {
	applog.Warn(trace.Fields(ctx), msg, attrs(source, err, kv)...)
}

// attrs is a record's fields after msg: source, then err's cause and
// text when err is not nil, kv, and the fields err's chain carries.
func attrs(source string, err error, kv []any) []any {
	out := []any{applog.KeySource, source}
	if err != nil {
		out = append(out, KeyCause, Cause(err), KeyErr, err.Error())
	}
	out = append(out, kv...)
	return append(out, chainFields(err)...)
}

// KeyCause and KeyErr are an error record's own fields (#607).
const (
	KeyCause = "cause"
	KeyErr   = "err"
)

// Causer is an error that knows the reason worth reading on its own: git's
// stderr, makepkg's "==> ERROR:" line. Empty means it has none.
type Causer interface{ Cause() string }

// Fielder is an error that adds fields to the record that logs it: a
// failed build's hints and kept workspace (#607). Alternating key, value.
type Fielder interface{ LogFields() []any }

// Cause is the first non-empty Cause() in err's chain (joins walked in
// order); with none, the chain's innermost errors, each said once and
// joined with "; ". Empty for a nil err.
func Cause(err error) string {
	if err == nil {
		return ""
	}
	if c := firstCause(err); c != "" {
		return c
	}
	var leaves []string
	for _, l := range leafTexts(err) {
		if !slices.Contains(leaves, l) {
			leaves = append(leaves, l)
		}
	}
	if len(leaves) == 0 {
		return err.Error()
	}
	out := leaves[0]
	for _, l := range leaves[1:] {
		out += "; " + l
	}
	return out
}

// firstCause walks err's chain depth first for a Causer with something
// to say.
func firstCause(err error) string {
	if c, ok := err.(Causer); ok {
		if s := c.Cause(); s != "" {
			return s
		}
	}
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			if s := firstCause(e); s != "" {
				return s
			}
		}
	case interface{ Unwrap() error }:
		if e := u.Unwrap(); e != nil {
			return firstCause(e)
		}
	}
	return ""
}

// leafTexts is the text of each error in err's chain that wraps none.
func leafTexts(err error) []string {
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		var out []string
		for _, e := range u.Unwrap() {
			out = append(out, leafTexts(e)...)
		}
		return out
	case interface{ Unwrap() error }:
		if e := u.Unwrap(); e != nil {
			return leafTexts(e)
		}
	}
	return []string{err.Error()}
}

// chainFields gathers LogFields from every Fielder in err's chain.
func chainFields(err error) []any {
	var out []any
	for e := err; e != nil; {
		if f, ok := e.(Fielder); ok {
			out = append(out, f.LogFields()...)
		}
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, x := range j.Unwrap() {
				out = append(out, chainFields(x)...)
			}
			break
		}
		e = errors.Unwrap(e)
	}
	return out
}

// Logf is like Log but accepts a format specifier.
func Logf(ctx context.Context, source, format string, args ...any) {
	Log(ctx, source, fmt.Sprintf(format, args...))
}

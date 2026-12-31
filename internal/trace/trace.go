// Package trace mints trace IDs, carries them in contexts, and writes
// trace records: DEBUG records in the debug log (internal/applog, #601),
// only when it is open.
//
// Start mints an ID, stores the action as the context's op and writes a
// "start" record; WithPackage stores the package. Every record (here, and
// in internal/errorlog and internal/activitylog) carries the context's
// trace, op and pkg: Fields (#605). Log writes one record per event, with
// its key/values. A context with no
// trace ID writes nothing, as before #601; so does any call when the
// debug log is not open, with no formatting done.
//
// IDs are "<prefix>-<n>": a random prefix per process and a counter
// (D14), so an ID is unique across the processes that append to one
// log. Before #601 they were t0, t1, … in every process.
package trace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/domain"
)

// ctxKey is an unexported type used as the key for trace IDs in context values.
type ctxKey struct{}

// opKey and pkgKey key a context's op (the action its trace started
// with) and its package (#605).
type (
	opKey  struct{}
	pkgKey struct{}
)

// processPrefix names this process in its trace IDs (D14).
var processPrefix = newPrefix()

// processStart is when this process started, near enough: package
// initialisation.
var processStart = time.Now()

// Run is this process in the log: the prefix of its trace IDs, and when it
// started. The log has no record of a start (domain.md § Workspace → Logs,
// #666).
func Run() (prefix string, start time.Time) { return processPrefix, processStart }

// newPrefix is four random hex digits.
func newPrefix() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on Linux; a fixed prefix still
		// leaves the counter.
		return "0000"
	}
	return hex.EncodeToString(b)
}

// globalCounter is the shared atomic counter for trace IDs.
var globalCounter uint64

// newTraceID generates the next trace ID: the process's prefix and the
// counter, e.g. "a3f9-0", "a3f9-1".
func newTraceID() string {
	n := atomic.AddUint64(&globalCounter, 1) - 1
	return fmt.Sprintf("%s-%d", processPrefix, n)
}

// Start mints a new trace ID and stores it, with action as the op, in a
// context derived from ctx; a package ctx carries stays. It writes a
// "start" record when the debug log is open; its time is when the trace
// started, its op the action.
func Start(ctx context.Context, action string) context.Context {
	tid := newTraceID()
	ctx = context.WithValue(ctx, ctxKey{}, tid)
	ctx = context.WithValue(ctx, opKey{}, action)
	if applog.DebugEnabled() {
		applog.Debug(Fields(ctx), "start")
	}
	return ctx
}

// WithPackage returns a context derived from ctx that carries pkg: every
// record written with it has "pkg" (#605). Set where an operation, load
// or check for pkg starts, and for each package a command goes through.
// A nil ctx is taken as context.Background().
func WithPackage(ctx context.Context, pkg domain.PackageName) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, pkgKey{}, string(pkg))
}

// Fields returns what ctx carries for a record: its trace ID, op and
// package, each empty when ctx has none (a nil ctx has none).
func Fields(ctx context.Context) applog.Fields {
	if ctx == nil {
		return applog.Fields{}
	}
	tid, _ := IDFromContext(ctx)
	op, _ := ctx.Value(opKey{}).(string)
	pkg, _ := ctx.Value(pkgKey{}).(string)
	return applog.Fields{Trace: tid, Op: op, Pkg: pkg}
}

// Log writes one record for event with the trace ID on ctx, then kv
// (alternating key, value; a key must be a string) in the order given.
// Values are written as JSON, a duration or a fmt.Stringer as its
// String() (internal/applog). Nothing is written when ctx carries no
// trace ID or the debug log is not open.
func Log(ctx context.Context, event string, kv ...any) {
	if !applog.DebugEnabled() || ctx == nil {
		return
	}
	f := Fields(ctx)
	if f.Trace == "" {
		return
	}
	attrs := make([]any, 0, len(kv))
	for i := 0; i+1 < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			continue
		}
		attrs = append(attrs, k, kv[i+1])
	}
	applog.Debug(f, event, attrs...)
}

// IDFromContext returns the trace ID (e.g. "a3f9-3") stored in ctx by Start().
// It returns ("", false) if the context carries no trace session.
func IDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	id, ok := ctx.Value(ctxKey{}).(string)
	if !ok || id == "" {
		return "", false
	}
	return id, true
}

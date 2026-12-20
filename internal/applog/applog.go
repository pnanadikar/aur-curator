// Package applog is aur-curator's one log writer (#601): every record of
// every log, as one JSON object per line, written with log/slog.
//
// Two files, in the workspace's .aur-curator/ directory:
//
//   - aur-curator.log, always: INFO (the activity record) and ERROR.
//   - the debug file, only when asked for: every record of every level,
//     DEBUG included, so it reads alone.
//
// main opens the writer once, after the workspace lock (Open). Until then,
// and after Close, records go to stderr: a record is never dropped
// silently.
//
// This package is the only importer of log/slog (tools/tracecheck). The
// four log functions (errorlog, activitylog, trace, debug) write through
// it; nothing else does. docs/plans/599-logging.md has the design.
package applog

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Dir is the workspace directory that holds the logs.
const Dir = ".aur-curator"

// MainFile is the always-on log's name in Dir.
const MainFile = "aur-curator.log"

// DebugFile is the debug log's name in Dir.
const DebugFile = "debug.log"

const (
	// rotateSize is the size above which Open rotates aur-curator.log (D11).
	rotateSize = 5 << 20
	// rotateKeep is how many rotated, gzip'd copies Open keeps (D11).
	rotateKeep = 3
)

// Record fields the writer sets itself. A caller's key may not be one of
// these (tools/tracecheck): the record would hold the key twice.
const (
	// KeyTrace is the trace ID of the record's context (internal/trace).
	KeyTrace = "trace"
	// KeyOp is the action the record's trace started with (#605).
	KeyOp = "op"
	// KeyPkg is the package of the record's context (#605).
	KeyPkg = "pkg"
	// KeySource is the error log's subsystem label (internal/errorlog).
	KeySource = "source"
)

// ReservedKeys are the record's own fields; tools/tracecheck refuses a
// caller's literal key that is one of them.
var ReservedKeys = []string{slog.TimeKey, slog.LevelKey, slog.MessageKey, KeyTrace, KeyOp, KeyPkg, KeySource}

// Fields are what a record's context carries (internal/trace builds them
// from a context, #605): the trace ID, the action the trace started with,
// the package. An empty field is left out of the record.
type Fields struct {
	Trace string
	Op    string
	Pkg   string
}

// MainPath is aur-curator.log's path in the workspace at root.
func MainPath(root string) string { return filepath.Join(root, Dir, MainFile) }

// DebugPath is the debug log's default path in the workspace at root.
func DebugPath(root string) string { return filepath.Join(root, Dir, DebugFile) }

// writer is the process's log writer.
type writer struct {
	mu     sync.Mutex
	main   *slog.Logger // aur-curator.log, or stderr when not open
	debug  *slog.Logger // the debug file; nil when debug is off
	closer []io.Closer
}

var w = newStderr()

// newStderr is the writer before Open and after Close: INFO and ERROR to
// stderr, no debug.
func newStderr() *writer {
	return &writer{main: slog.New(newHandler(os.Stderr, slog.LevelInfo))}
}

// newHandler writes JSON lines to out, records at level and above.
func newHandler(out io.Writer, level slog.Level) slog.Handler {
	return slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level, ReplaceAttr: asPercentV})
}

// asPercentV writes a value the way %v said it, where slog's JSON would
// not (#601): a time.Duration as its String() ("1.5s", not nanoseconds),
// and a fmt.Stringer that is not an error as its String() (not its
// number, nor {} for a struct). Errors are already written as Error().
// The record's own time, level and message are left alone.
func asPercentV(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey) {
		return a
	}
	switch a.Value.Kind() {
	case slog.KindDuration:
		return slog.String(a.Key, a.Value.Duration().String())
	case slog.KindAny:
		v := a.Value.Any()
		if _, isErr := v.(error); isErr {
			return a
		}
		if s, ok := v.(fmt.Stringer); ok {
			return slog.String(a.Key, s.String())
		}
	}
	return a
}

// Open makes root's .aur-curator/aur-curator.log the always-on log, and,
// when debugPath is not empty, debugPath the debug log. Call it once,
// after the workspace lock is held (D12): it rotates each file above
// 5 MiB (keeping three gzip'd copies), then opens both to append. A
// session is several processes (an import, TUI sessions, CLI commands),
// so neither log starts afresh per run (D11).
//
// Files are created 0600 and .aur-curator/ 0750. On error nothing is
// opened and records still go to stderr.
func Open(root, debugPath string) error {
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("log: %w", err)
	}
	mainPath := MainPath(root)
	if err := rotate(mainPath, rotateSize, rotateKeep); err != nil {
		return fmt.Errorf("log: rotate %s: %w", mainPath, err)
	}
	mf, err := os.OpenFile(mainPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	nw := &writer{main: slog.New(newHandler(mf, slog.LevelInfo)), closer: []io.Closer{mf}}
	if debugPath != "" {
		if err := rotate(debugPath, rotateSize, rotateKeep); err != nil {
			_ = mf.Close()
			return fmt.Errorf("log: rotate %s: %w", debugPath, err)
		}
		df, err := os.OpenFile(debugPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			_ = mf.Close()
			return fmt.Errorf("log: %w", err)
		}
		nw.debug = slog.New(newHandler(df, slog.LevelDebug))
		nw.closer = append(nw.closer, df)
	}
	w.mu.Lock()
	old := w.closer
	w.main, w.debug, w.closer = nw.main, nw.debug, nw.closer
	w.mu.Unlock()
	for _, c := range old {
		_ = c.Close()
	}
	return nil
}

// Close closes the files Open opened; records go to stderr again.
func Close() {
	s := newStderr()
	w.mu.Lock()
	old := w.closer
	w.main, w.debug, w.closer = s.main, nil, nil
	w.mu.Unlock()
	for _, c := range old {
		_ = c.Close()
	}
}

// DebugEnabled reports whether DEBUG records are written: false unless
// Open was given a debug file. Callers check it before building a
// record that is DEBUG only.
func DebugEnabled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.debug != nil
}

// Error writes an ERROR record: to aur-curator.log, and to the debug log
// when it is open. See write for the record's shape.
func Error(f Fields, msg string, attrs ...any) { write(slog.LevelError, f, msg, attrs) }

// Info writes an INFO record (the activity record): to aur-curator.log,
// and to the debug log when it is open.
func Info(f Fields, msg string, attrs ...any) { write(slog.LevelInfo, f, msg, attrs) }

// Warn writes a WARN record (degraded, carried on, #607): to
// aur-curator.log, and to the debug log when it is open.
func Warn(f Fields, msg string, attrs ...any) { write(slog.LevelWarn, f, msg, attrs) }

// Debug writes a DEBUG record, to the debug log only; nothing when it is
// not open.
func Debug(f Fields, msg string, attrs ...any) { write(slog.LevelDebug, f, msg, attrs) }

// write writes one record: msg at level, then f's trace, op and pkg,
// each only when not empty, then attrs (alternating key, value) in the
// caller's order. INFO and above go to aur-curator.log, and every level
// to the debug log when it is open.
func write(level slog.Level, f Fields, msg string, attrs []any) {
	head := make([]any, 0, 6+len(attrs))
	for _, kv := range [...][2]string{{KeyTrace, f.Trace}, {KeyOp, f.Op}, {KeyPkg, f.Pkg}} {
		if kv[1] != "" {
			head = append(head, kv[0], kv[1])
		}
	}
	attrs = append(head, attrs...)
	w.mu.Lock()
	main, debug := w.main, w.debug
	w.mu.Unlock()
	ctx := context.Background()
	if level >= slog.LevelInfo {
		main.Log(ctx, level, msg, attrs...)
	}
	if debug != nil {
		debug.Log(ctx, level, msg, attrs...)
	}
}

// rotate moves path to path.1.gz when it is larger than size, shifting
// the older copies up and keeping keep of them.
func rotate(path string, size int64, keep int) error {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Size() <= size {
		return nil
	}
	name := func(n int) string { return fmt.Sprintf("%s.%d.gz", path, n) }
	if err := os.Remove(name(keep)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for n := keep - 1; n >= 1; n-- {
		if err := os.Rename(name(n), name(n+1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := gzipTo(path, name(1)); err != nil {
		return err
	}
	return os.Remove(path)
}

// gzipTo writes src gzip'd to dst (0600).
func gzipTo(src, dst string) (err error) {
	in, err := os.Open(src) //nolint:gosec // src is the workspace's own log, from MainPath
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	zw := gzip.NewWriter(out)
	zw.ModTime = time.Now()
	if _, err := io.Copy(zw, in); err != nil {
		return err
	}
	return zw.Close()
}

// Package activitylog records lifecycle events (a review decision, a
// merge, a build, a publish): the audit trail of what was done to which
// package and when. Each event is one INFO record in the always-on log,
// <RootPath>/.aur-curator/aur-curator.log (internal/applog, #601). It is
// best-effort: a failed write never stops the action it records.
package activitylog

import (
	"context"
	"unicode/utf8"

	"github.com/pramod/aur-curator/internal/applog"
	"github.com/pramod/aur-curator/internal/trace"
)

// maxCommentLen is the maximum length, in runes, of a "comment" value
// before truncation.
const maxCommentLen = 200

// Log writes one INFO record: event as "msg", ctx's trace and op when it
// carries them, pkgName as "pkg" (over ctx's package, #605), then kv
// (alternating key, value) in the order given. A "comment" value longer than 200 runes is truncated on a
// rune boundary with a trailing "...".
//
// event is the lifecycle event name (e.g. "import", "approve", "reject",
// "merge", "build", "confirm", "publish"). It never fails: a record that
// cannot be written to the log goes to stderr (internal/applog).
func Log(ctx context.Context, event, pkgName string, kv ...string) {
	attrs := make([]any, 0, len(kv))
	for i := 0; i+1 < len(kv); i += 2 {
		k, v := kv[i], kv[i+1]
		if k == "comment" {
			v = truncateRunes(v, maxCommentLen)
		}
		attrs = append(attrs, k, v)
	}
	f := trace.Fields(ctx)
	f.Pkg = pkgName
	applog.Info(f, event, attrs...)
}

// truncateRunes truncates s to at most n runes, appending "..." if
// truncated. Truncation happens on a rune boundary so multibyte UTF-8
// characters are never split.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "..."
}

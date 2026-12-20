// Package debug writes developers' namespaced notes: DEBUG records in the
// debug log, only when it is open (internal/applog, #601); a no-op
// otherwise. User-facing failures go to internal/errorlog instead.
package debug

import (
	"fmt"

	"github.com/pramod/aur-curator/internal/applog"
)

// Logf writes one DEBUG record: the formatted message as "msg", with tag
// as "tag". No-op when the debug log is not open.
func Logf(tag, format string, args ...any) {
	if !applog.DebugEnabled() {
		return
	}
	applog.Debug(applog.Fields{}, fmt.Sprintf(format, args...), "tag", tag)
}

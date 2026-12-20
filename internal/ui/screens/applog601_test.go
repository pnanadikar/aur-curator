package screens

import (
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
)

// openLog601 is a fresh workspace root with the log writer open on it
// (#601). The writer is global: a test that calls it, directly or through
// a helper, does not run in parallel.
func openLog601(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	applogtest.Open(t, root, false)
	return root
}

// errorLog601 is root's error log: one "[source] msg" line per ERROR
// record.
func errorLog601(t *testing.T, root string) string {
	t.Helper()
	return applogtest.Text(applogtest.Errors(t, root))
}

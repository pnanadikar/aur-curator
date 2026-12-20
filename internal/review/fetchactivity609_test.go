package review

import (
	"strings"
	"testing"
)

// TestFetchActivityFields609: a fetch is activity only when something
// changed: upstream moved, or a review started (#609).
func TestFetchActivityFields609(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		res  FetchResult
		want string // "" = not activity
	}{
		{"up to date", FetchResult{Before: "a", After: "a"}, ""},
		{"empty result", FetchResult{EmptyResult: true}, ""},
		{"moved, no review step", FetchResult{Changed: true, Before: "a", After: "b"}, "from a to b"},
		{"moved, review started", FetchResult{Changed: true, Before: "a", After: "b", ReviewStarted: true, ReviewID: "p@b"}, "from a to b review p@b"},
		{"fetched earlier, review started now", FetchResult{Before: "b", After: "b", ReviewStarted: true, ReviewID: "p@b"}, "from b to b review p@b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := strings.Join(tc.res.ActivityFields(), " "); got != tc.want {
				t.Errorf("ActivityFields = %q, want %q", got, tc.want)
			}
		})
	}
}

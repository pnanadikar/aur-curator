package widgets

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/pramod/aur-curator/internal/git"
)

// TestFailureReasonGitError599: a git failure shows git's stderr in lanes
// and banners, wrapped or not; with no stderr, the command and how it
// ended (#607; git.Error had no Reason until step 4 of the v2 logs, #599).
// The error log keeps the whole text.
func TestFailureReasonGitError599(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		stderr string
		want   string
	}{
		{"stderr", "fatal: Not a valid commit name", "fatal: Not a valid commit name"},
		{"no stderr", "", "git merge-base: exit status 128"},
	} {
		err := fmt.Errorf("merge check %q: %w", "yay", &git.Error{
			Args:   []string{"merge-base", "--is-ancestor"},
			Stderr: tc.stderr,
			Err:    errors.New("exit status 128"),
		})
		if got := FailureReason(err); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: FailureReason = %q, want %q", tc.name, got, tc.want)
		}
	}
}

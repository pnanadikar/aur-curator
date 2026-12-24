package ui

import (
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pgpkeys"
	"github.com/pramod/aur-curator/internal/pkgstate"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The App gives Review the keyring.
func TestReviewGetsKeyring650(t *testing.T) {
	a := newApp532(t)
	a.deps.Git, a.deps.Keyring = &gitKeys650{}, &keyring650{state: pgpkeys.Missing}
	a.deps.Reviews = review.NewEngine(a.deps.Git, nil, nil, policy.NewEngine(domain.PolicyConfig{}))
	next, _ := a.Update(msgs.NavigateMsg{To: msgs.ScreenReview, Package: "foo"})
	a = next.(App)
	r, cmd := a.review.Update(msgs.SnapshotLoadedMsg{Pkg: "foo", Snapshot: pkgstate.Snapshot{
		Pkg: "foo", Review: &domain.Review{Status: domain.ReviewPending, UpstreamCommit: "c1"},
	}})
	if _, cmd = r.Update(cmd()); cmd == nil {
		t.Fatal("Review asked for no keys")
	}
}

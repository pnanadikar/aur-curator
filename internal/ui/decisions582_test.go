package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #582 — every decision that fails to save is logged, as a refused one
// is (#399); the busy refusal (#554) names its decision and is not
// logged.

// unwritableReviews582 is a review store whose writes fail.
type unwritableReviews582 struct {
	*fakeReviewStoreOps
}

func (unwritableReviews582) Save(domain.PackageName, *domain.Review) error {
	return errors.New("write review for yay: permission denied")
}

// errorsLog582 returns root's error log, "" when it does not exist.
func errorsLog582(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".aur-curator", "errors.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestFailedSaveIsLogged582(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(a App, store *fakeReviewStoreOps) App
		text  string
	}{
		{"store write fails", func(a App, store *fakeReviewStoreOps) App {
			a.deps.Reviews = reviewEngine582(unwritableReviews582{store})
			return a
		}, "permission denied"},
		{"no review engine", func(a App, _ *fakeReviewStoreOps) App {
			a.deps.Reviews = nil
			return a
		}, "review engine unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, store := app545(t)
			a = tc.setup(a, store)

			msg := a.recordDecisionCmd(decide545("yay", domain.ReviewApproved))()

			saved, ok := msg.(msgs.DecisionSavedMsg)
			if !ok || saved.Event != "approve" || saved.Err == nil || !strings.Contains(saved.Err.Error(), tc.text) {
				t.Fatalf("got %#v, want an approve DecisionSavedMsg failing with %q", msg, tc.text)
			}
			act := activityLog(t, a.deps.Config.ActivityLogPath)
			if !strings.Contains(act, "approve") || !strings.Contains(act, "failed") || !strings.Contains(act, tc.text) {
				t.Errorf("activity log = %q, want a failed approve with %q", act, tc.text)
			}
			if el := errorsLog582(t, a.deps.Config.RootPath); !strings.Contains(el, `[approve] "yay": `) || !strings.Contains(el, tc.text) {
				t.Errorf("error log = %q, want an approve line for yay with %q", el, tc.text)
			}
		})
	}
}

// TestBusyRefusalNamedNotLogged582: a decision refused because another is
// being saved carries its event for the banner and is logged nowhere:
// nothing failed.
func TestBusyRefusalNamedNotLogged582(t *testing.T) {
	a, _ := app545(t)
	a = updateApp(t, a, decide545("yay", domain.ReviewApproved))
	if !a.decision.saving {
		t.Fatal("setup: decision not saving")
	}

	_, cmd := updateCmd545(t, a, decide545("paru", domain.ReviewRejected))
	refused := refusedOf(t, cmd)

	if refused.Pkg != "paru" || refused.Event != "reject" || refused.Err == nil {
		t.Fatalf("refusal = %#v, want paru, reject, an error", refused)
	}
	if act := activityLog(t, a.deps.Config.ActivityLogPath); act != "" {
		t.Errorf("activity log = %q, want nothing", act)
	}
	if el := errorsLog582(t, a.deps.Config.RootPath); el != "" {
		t.Errorf("error log = %q, want nothing", el)
	}
}

// reviewEngine582 is app545's review engine over store.
func reviewEngine582(store domain.ReviewStore) *review.Engine {
	return review.NewEngine(nil, store, nil, policy.NewEngine(domain.PolicyConfig{}))
}

package screens

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// TestDashboardLoadCreatesNoReview547: loading the package list only
// reads. A package without a review stays without one; startup or Fetch
// creates it (#547).
func TestDashboardLoadCreatesNoReview547(t *testing.T) {
	store := &fakeReviewStore{}
	g := fakeGitProvider{}
	m := NewDashboardModel(deps.Dependencies{
		Git:     metadataGit513{fakeGitProvider: g},
		Catalog: &mockCatalog{pkgs: []domain.PackageName{"yay"}},
		Reviews: review.NewEngine(g, store, fakeAnalyzerManager{}, policy.NewEngine(domain.PolicyConfig{})),
		Config:  domain.WorkspaceConfig{RootPath: t.TempDir()},
	})
	msg, ok := m.loadPackagesCmd(context.Background())().(PackagesLoadedMsg)
	if !ok {
		t.Fatal("loadPackagesCmd did not return a PackagesLoadedMsg")
	}
	if len(msg.Packages) != 1 || msg.Packages[0] != "yay" {
		t.Errorf("packages %v, want [yay]", msg.Packages)
	}
	if store.review != nil {
		t.Errorf("the load created a review: %+v", store.review)
	}
}

// TestReviewScreenLoadCreatesNoReview547: the Review screen's load only
// reads. With no review it reports that Fetch starts one, and creates
// nothing (#547).
func TestReviewScreenLoadCreatesNoReview547(t *testing.T) {
	m, store := newTestReviewScreen(t)
	store.review = nil
	_, raw := loadFromStore(m)
	msg, ok := raw.(reviewLoadedMsg)
	if !ok {
		t.Fatal("loadReviewCmd did not return a reviewLoadedMsg")
	}
	if msg.err == nil || !strings.Contains(msg.err.Error(), "has no review: Fetch starts one") {
		t.Errorf("err = %v, want the no-review message", msg.err)
	}
	if store.review != nil {
		t.Errorf("the load created a review: %+v", store.review)
	}
}

// TestDetailOpenReviewNeedsReview547: Enter opens the Review screen only
// when the package has a review (workflow.md § Dashboard / Package
// Details, #547).
func TestDetailOpenReviewNeedsReview547(t *testing.T) {
	m := newTestDetailModel()
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Errorf("Enter without a review returned a command (%T)", cmd())
	}

	m.snap.Review = &domain.Review{ID: "test-pkg@abc", PackageName: "test-pkg", Status: domain.ReviewPending}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter with a review returned no command")
	}
	nav, ok := cmd().(msgs.NavigateMsg)
	if !ok || nav.To != msgs.ScreenReview || nav.Package != "test-pkg" {
		t.Errorf("Enter with a review: %#v, want a NavigateMsg to the Review screen for test-pkg", cmd())
	}
}

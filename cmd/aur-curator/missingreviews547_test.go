package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
)

// fakeReviews547 answers GetReview from have and unreadable, fails
// EnsureReview for the packages in fail, and records EnsureReview calls.
type fakeReviews547 struct {
	have       map[domain.PackageName]bool
	unreadable map[domain.PackageName]bool
	fail       map[domain.PackageName]bool
	ensured    []domain.PackageName
}

func (f *fakeReviews547) GetReview(_ context.Context, pkg domain.PackageName) (*domain.Review, error) {
	switch {
	case f.unreadable[pkg]:
		return nil, errors.New("unmarshal review: unexpected end of JSON input")
	case f.have[pkg]:
		return &domain.Review{PackageName: pkg}, nil
	}
	return nil, domain.ErrNotFound
}

func (f *fakeReviews547) EnsureReview(_ context.Context, pkg domain.PackageName) (*domain.Review, error) {
	f.ensured = append(f.ensured, pkg)
	if f.fail[pkg] {
		return nil, errors.New("git diff failed")
	}
	return &domain.Review{PackageName: pkg}, nil
}

// errCatalog547 fails every listing.
type errCatalog547 struct{ catalog.PackageCatalog }

func (errCatalog547) Packages(context.Context) ([]domain.PackageName, []catalog.Rejected, error) {
	return nil, nil, errors.New("read workspace: permission denied")
}

// workspace547 makes a workspace whose catalog lists dirs, and returns its
// config.
func workspace547(t *testing.T, dirs ...string) domain.WorkspaceConfig {
	t.Helper()
	root := t.TempDir()
	for _, d := range dirs {
		if err := os.Mkdir(filepath.Join(root, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return domain.WorkspaceConfig{RootPath: root, ActivityLogPath: filepath.Join(root, "activity.log")}
}

// readLog547 returns the file's content, or "" if it does not exist.
func readLog547(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// TestCreateMissingReviews547: only packages with no review get one; an
// unreadable review and a rejected name are left alone; each creation is
// in the activity log, each failure in the error log, and both in the
// notice (#547).
func TestCreateMissingReviews547(t *testing.T) {
	cfg := workspace547(t, "has", "missing", "failing", "unreadable", "Bad")
	reviews := &fakeReviews547{
		have:       map[domain.PackageName]bool{"has": true},
		unreadable: map[domain.PackageName]bool{"unreadable": true},
		fail:       map[domain.PackageName]bool{"failing": true},
	}
	notice := createMissingReviews(cfg, catalog.NewFilesystemCatalog(cfg.RootPath), reviews)

	got := map[domain.PackageName]bool{}
	for _, p := range reviews.ensured {
		got[p] = true
	}
	if len(reviews.ensured) != 2 || !got["missing"] || !got["failing"] {
		t.Errorf("EnsureReview called for %v, want missing and failing only", reviews.ensured)
	}
	for _, want := range []string{"Created the missing review of 1 package(s): missing", "could not create the missing review of failing (see the error log, menu 5; Fetch creates it)"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice %q lacks %q", notice, want)
		}
	}
	if activity := readLog547(t, cfg.ActivityLogPath); !strings.Contains(activity, "missing") || strings.Contains(activity, "failing") {
		t.Errorf("activity log %q: want an entry for missing only", activity)
	}
	if errs := readLog547(t, filepath.Join(cfg.RootPath, ".aur-curator", "errors.log")); !strings.Contains(errs, `"failing"`) {
		t.Errorf("error log %q lacks the failure for failing", errs)
	}
}

// TestCreateMissingReviewsNothingMissing547: with every review present
// there is nothing to do and nothing to say.
func TestCreateMissingReviewsNothingMissing547(t *testing.T) {
	cfg := workspace547(t, "yay", "paru")
	reviews := &fakeReviews547{have: map[domain.PackageName]bool{"yay": true, "paru": true}}
	if notice := createMissingReviews(cfg, catalog.NewFilesystemCatalog(cfg.RootPath), reviews); notice != "" {
		t.Errorf("notice %q, want none", notice)
	}
	if len(reviews.ensured) != 0 {
		t.Errorf("EnsureReview called for %v, want none", reviews.ensured)
	}
}

// TestCreateMissingReviewsCatalogFails547: a catalog that cannot be read
// is reported in the notice and the error log, and nothing is created.
func TestCreateMissingReviewsCatalogFails547(t *testing.T) {
	cfg := workspace547(t)
	reviews := &fakeReviews547{}
	notice := createMissingReviews(cfg, errCatalog547{}, reviews)
	if !strings.Contains(notice, "Could not check for missing reviews") {
		t.Errorf("notice %q, want the catalog failure", notice)
	}
	if errs := readLog547(t, filepath.Join(cfg.RootPath, ".aur-curator", "errors.log")); !strings.Contains(errs, "list packages") {
		t.Errorf("error log %q lacks the catalog failure", errs)
	}
	if len(reviews.ensured) != 0 {
		t.Errorf("EnsureReview called for %v, want none", reviews.ensured)
	}
}

// TestJoinNotices547: empty notices are dropped; the rest are joined.
func TestJoinNotices547(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"", ""}, ""},
		{[]string{"a", ""}, "a"},
		{[]string{"", "b"}, "b"},
		{[]string{"a", "b"}, "a; b"},
	} {
		if got := joinNotices(c.in...); got != c.want {
			t.Errorf("joinNotices(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

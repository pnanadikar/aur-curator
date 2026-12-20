package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/trace"
)

// missingReviewCreator is the part of review.Engine that startup review
// creation uses.
type missingReviewCreator interface {
	GetReview(ctx context.Context, name domain.PackageName) (*domain.Review, error)
	EnsureReview(ctx context.Context, pkgName domain.PackageName) (*domain.Review, error)
}

// createMissingReviews creates the review of every catalog package that
// has none (#547), as import would have (#401): import's own review step
// failed, or the record was deleted. It logs each one to the activity log
// and each failure to the error log, and returns a one-line notice for the
// UI ("" if there was nothing to report).
//
// It must be called with the TUI instance lock held, before the program
// starts: nothing else is writing then, so it cannot overwrite a review a
// Fetch is saving. During a session, only Fetch creates a missing review
// (workflow.md T2). A review that exists but cannot be read is left alone;
// the Dashboard reports it when it loads the package.
func createMissingReviews(pkgCatalog catalog.PackageCatalog, reviews missingReviewCreator) string {
	ctx := trace.Start(context.Background(), "create-missing-reviews")
	// Rejected names are not packages; the Dashboard reports them (#504).
	pkgs, _, err := pkgCatalog.Packages(ctx)
	if err != nil {
		errorlog.Error(ctx, "review", "packages not listed", err)
		return fmt.Sprintf("Could not check for missing reviews: %v", err)
	}

	var created, failed []string
	for _, pkg := range pkgs {
		ctx := trace.WithPackage(ctx, pkg) // #605
		_, err := reviews.GetReview(ctx, pkg)
		if !errors.Is(err, domain.ErrNotFound) {
			continue
		}
		r, err := createReview(ctx, reviews, pkg)
		if err != nil {
			failed = append(failed, string(pkg))
			errorlog.Error(ctx, "review", "missing review not created", err)
			continue
		}
		created = append(created, string(pkg))
		aurlog.Log(ctx, "review", string(pkg), "review", string(r.ID), "commit", r.UpstreamCommit)
	}

	notice := missingReviewsNotice(created, failed)
	trace.Log(ctx, "create-missing-reviews", "packages", len(pkgs), "created", len(created), "failed", len(failed))
	return notice
}

// createReview creates pkg's review under its own git timeout, as import
// does.
func createReview(ctx context.Context, reviews missingReviewCreator, pkg domain.PackageName) (*domain.Review, error) {
	gitCtx, cancel := git.GitTimeoutCtx(ctx)
	defer cancel()
	return reviews.EnsureReview(gitCtx, pkg)
}

// missingReviewsNotice is the startup notice for createMissingReviews:
// what was created, and what could not be. Only the TUI shows it (a
// toast), so its pointer names the Nav Menu entry (#590).
func missingReviewsNotice(created, failed []string) string {
	var parts []string
	if len(created) > 0 {
		parts = append(parts, fmt.Sprintf("Created the missing review of %d package(s): %s", len(created), strings.Join(created, ", ")))
	}
	if len(failed) > 0 {
		parts = append(parts, fmt.Sprintf("could not create the missing review of %s (see the error log, menu 5; Fetch creates it)", strings.Join(failed, ", ")))
	}
	return strings.Join(parts, "; ")
}

// joinNotices joins the non-empty startup notices into one line.
func joinNotices(notices ...string) string {
	var parts []string
	for _, n := range notices {
		if n != "" {
			parts = append(parts, n)
		}
	}
	return strings.Join(parts, "; ")
}

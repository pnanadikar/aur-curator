package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/domain"
)

// The activity record is a material change, with what changed (#609;
// domain.md § Workspace → Logs). These tests read the log, so none runs
// in parallel.

type head609 struct {
	head string
	err  error
}

func (h head609) LocalHeadCommit(context.Context, domain.PackageName) (string, error) {
	return h.head, h.err
}

type lastSuccess609 struct {
	b   *domain.Build
	err error
}

func (l lastSuccess609) GetLastSuccess(domain.PackageName) (*domain.Build, error) { return l.b, l.err }

// TestRemovalRecord609: remove writes one record, with what the package
// was and what was deleted, whenever anything was; a removal that deleted
// nothing writes none.
func TestRemovalRecord609(t *testing.T) {
	published := lastSuccess609{b: &domain.Build{ID: "b1", Published: true}}
	for _, tc := range []struct {
		name string
		head head609
		ls   lastSuccess609
		run  func(r *removal)
		want string // the record's fields as k=v; "" = no record
	}{
		{"everything deleted", head609{head: "c0ffee"}, published, func(r *removal) {
			r.installed = "1.0-1"
			r.step(context.Background(), "remote", true)
			r.builds = 2
			r.step(context.Background(), "review", true)
			r.step(context.Background(), "build", true)
			r.artifacts = 3
			r.step(context.Background(), "store", true)
			r.step(context.Background(), "clone", true)
		}, "last_commit=c0ffee published=true installed=1.0-1 remote=deleted builds=2 review=deleted build=deleted artifacts=3 store=deleted clone=deleted"},
		{"partial: the remote failed", head609{head: "c0ffee"}, lastSuccess609{err: domain.ErrNotFound}, func(r *removal) {
			r.installed = "no"
			r.step(context.Background(), "remote", false)
			r.step(context.Background(), "clone", true)
		}, "last_commit=c0ffee published=false installed=no remote=failed builds=0 artifacts=0 clone=deleted"},
		{"only builds deleted", head609{head: "c0ffee"}, published, func(r *removal) {
			r.step(context.Background(), "remote", false)
			r.builds = 1
		}, "last_commit=c0ffee published=true installed=unknown remote=failed builds=1 artifacts=0"},
		{"unreadable reads", head609{err: errors.New("git broke")}, lastSuccess609{err: errors.New("bad json")}, func(r *removal) {
			r.step(context.Background(), "clone", true)
		}, "last_commit=unknown published=unknown installed=unknown builds=0 artifacts=0 clone=deleted"},
		{"nothing deleted", head609{head: "c0ffee"}, published, func(r *removal) {
			r.step(context.Background(), "remote", false)
			r.step(context.Background(), "clone", false)
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			applogtest.Open(t, root, false)
			r := newRemoval(context.Background(), tc.head, tc.ls, "yay")
			tc.run(r)
			r.log(context.Background(), "yay")

			act := applogtest.Activity(t, root)
			if tc.want == "" {
				if len(act) != 0 {
					t.Fatalf("activity = %v, want none", act)
				}
				return
			}
			if len(act) != 1 || act[0].Str("msg") != "remove" || act[0].Str("pkg") != "yay" {
				t.Fatalf("activity = %v, want one remove record for yay", act)
			}
			var got []string
			kv := r.fields()
			for i := 0; i+1 < len(kv); i += 2 {
				if act[0].Str(kv[i]) != kv[i+1] {
					t.Errorf("record %s = %q, fields() says %q", kv[i], act[0].Str(kv[i]), kv[i+1])
				}
				got = append(got, kv[i]+"="+kv[i+1])
			}
			if g := strings.Join(got, " "); g != tc.want {
				t.Errorf("fields =\n%s\nwant\n%s", g, tc.want)
			}
		})
	}
}

// TestCheckDeletionIsActivity609: a deleted orphaned build directory is
// an activity record naming what was deleted; it has no package.
func TestCheckDeletionIsActivity609(t *testing.T) {
	root := t.TempDir()
	applogtest.Open(t, root, false)
	paths, bs, as := sweepStores(t)
	mustWrite(t, filepath.Join(paths.BuildArtifactsDir("orphan"), "build.log"), "log")

	if removed, _ := sweepOrphanBuildDirs(context.Background(), paths, bs, as, nil); removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	act := applogtest.Activity(t, root)
	if len(act) != 1 {
		t.Fatalf("activity = %v, want one record", act)
	}
	r := act[0]
	if r.Str("msg") != "check" || r.Str("deleted") != "orphan_build_dir" || r.Str("build_id") != "orphan" ||
		r.Str("path") != paths.BuildArtifactsDir("orphan") || r.Str("pkg") != "" {
		t.Errorf("record = %v, want check deleted=orphan_build_dir build_id=orphan with its path and no pkg", r)
	}
	if _, err := os.Stat(paths.BuildArtifactsDir("orphan")); !os.IsNotExist(err) {
		t.Fatalf("orphan dir still exists (err=%v)", err)
	}
}

// TestMissingReviewActivity609: a created missing review's record names
// the review and its commit.
func TestMissingReviewActivity609(t *testing.T) {
	cfg := workspace547(t, "missing")
	createMissingReviews(catalog.NewFilesystemCatalog(cfg.RootPath), &fakeReviews547{})
	act := applogtest.Activity(t, cfg.RootPath)
	if len(act) != 1 || act[0].Str("msg") != "review" || act[0].Str("pkg") != "missing" ||
		act[0].Str("review") != "missing@c1" || act[0].Str("commit") != "c1" || act[0].Str("status") != "" {
		t.Fatalf("activity = %v, want one review record for missing with review and commit", act)
	}
}

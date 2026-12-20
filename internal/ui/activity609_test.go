package ui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The activity record is a material change, with what changed (#609;
// domain.md § Workspace → Logs). These tests read the log, so none runs
// in parallel.

// artifacts609 is an artifact store holding the given records.
type artifacts609 struct {
	fakeArtifactStore
	arts map[domain.ArtifactID]*domain.Artifact
}

func (s *artifacts609) Get(id domain.ArtifactID) (*domain.Artifact, error) {
	if a, ok := s.arts[id]; ok {
		return a, nil
	}
	return nil, errors.New("no such artifact")
}

func arts609() *artifacts609 {
	return &artifacts609{arts: map[domain.ArtifactID]*domain.Artifact{
		"a1": {ID: "a1", Filename: "yay-12.0-1-x86_64.pkg.tar.zst", Version: "12.0-1"},
		"a2": {ID: "a2", Filename: "yay-debug-12.0-1-x86_64.pkg.tar.zst", Version: "12.0-1"},
	}}
}

// oneActivity returns root's only activity record, failing unless there is
// exactly one.
func oneActivity(t *testing.T, root string) applogtest.Record {
	t.Helper()
	act := applogtest.Activity(t, root)
	if len(act) != 1 {
		t.Fatalf("activity records = %v, want exactly one", act)
	}
	return act[0]
}

// checkFields fails for each field of r that is not want's value.
func checkFields(t *testing.T, r applogtest.Record, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got := r.Str(k); got != v {
			t.Errorf("%s = %q, want %q (record %v)", k, got, v, r)
		}
	}
}

func TestBuildActivityFields609(t *testing.T) {
	engine := build.NewEngine(&fakeBuilder{}, &fakeBuildStore{}, &fakeArtifactStore{}, &fakeGitProviderOps{},
		store.NewStorePaths(t.TempDir()), build.WithBuildNetwork([]domain.PackageName{"yay"}))
	a := App{deps: Dependencies{ArtifactDB: arts609(), BuildEngine: engine}}
	b := &domain.Build{ID: "b1", PackageName: "yay", Status: domain.BuildSuccess, ReviewedCommit: "c0ffee", ArtifactIDs: []domain.ArtifactID{"a1", "a2"}}

	ctx := context.Background()
	got := a.buildActivity(ctx, b, "2")
	want := []string{"build_id", "b1", "status", "success", "version", "12.0-1", "commit", "c0ffee",
		"local_commits", "2", "network", "true",
		"files", "yay-12.0-1-x86_64.pkg.tar.zst, yay-debug-12.0-1-x86_64.pkg.tar.zst"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("fields =\n%q\nwant\n%q", got, want)
	}

	// An unreadable artifact leaves version and files unknown; the build
	// is still recorded.
	b.ArtifactIDs = []domain.ArtifactID{"a1", "gone"}
	if v, f := a.buildFiles(ctx, b); v != unknown || f != unknown {
		t.Errorf("buildFiles with an unreadable artifact = %q, %q; want unknown, unknown", v, f)
	}
	// No engine: the network is unknown, not false.
	a.deps.BuildEngine = nil
	if got := a.buildActivity(ctx, b, "0"); got[11] != unknown {
		t.Errorf("network without an engine = %q, want unknown", got[11])
	}
}

func TestConfirmPublishActivity609(t *testing.T) {
	for _, kind := range []OperationKind{OpConfirm, OpPublish} {
		t.Run(kind.String(), func(t *testing.T) {
			root := openLog601(t)
			bs := &mirrorTrackingBuildStore{lastSuccess: &domain.Build{ID: "b1", Status: domain.BuildSuccess,
				Confirmed: kind == OpPublish, ReviewedCommit: "abc123", ArtifactIDs: []domain.ArtifactID{"a1"}}}
			a := App{deps: Dependencies{BuildDB: bs, ArtifactDB: arts609(), Git: &fakeGitProviderOps{},
				Publisher: &fakePublisher{}, Repo: domain.PackageRepository{Location: "/srv/repo"}}}

			if msg := a.executeOperation(Operation{Kind: kind, Pkg: "yay"})(); !isCompleted(msg) {
				t.Fatalf("got %#v, want OperationCompletedMsg", msg)
			}
			r := oneActivity(t, root)
			if kind == OpConfirm {
				checkFields(t, r, map[string]string{"msg": "confirm", "pkg": "yay", "build_id": "b1", "commit": "abc123"})
				return
			}
			checkFields(t, r, map[string]string{"msg": "publish", "pkg": "yay", "build_id": "b1",
				"version": "12.0-1", "files": "yay-12.0-1-x86_64.pkg.tar.zst", "repo": "/srv/repo"})
		})
	}
}

func isCompleted(msg any) bool {
	_, ok := msg.(msgs.OperationCompletedMsg)
	return ok
}

// heads609 is a git fake whose master HEAD moves with the merge.
type heads609 struct {
	*fakeGitProviderOps
	before, after string
	merged        atomic.Bool
}

func (g *heads609) Merge(ctx context.Context, pkg domain.PackageName, commit string) error {
	if err := g.fakeGitProviderOps.Merge(ctx, pkg, commit); err != nil {
		return err
	}
	g.merged.Store(true)
	return nil
}

func (g *heads609) LocalHeadCommit(context.Context, domain.PackageName) (string, error) {
	if g.merged.Load() {
		return g.after, nil
	}
	return g.before, nil
}

func TestMergeActivity609(t *testing.T) {
	root := openLog601(t)
	seeded := &domain.Review{PackageName: "yay", UpstreamCommit: "new222", Status: domain.ReviewApproved}
	engine, gp, _ := newTestReviewEngine(seeded)
	g := &heads609{fakeGitProviderOps: gp, before: "old111", after: "new222"}
	a := App{deps: Dependencies{Git: g, Reviews: engine}}

	if msg := a.executeOperation(Operation{Kind: OpMerge, Pkg: "yay"})(); !isCompleted(msg) {
		t.Fatalf("got %#v, want OperationCompletedMsg", msg)
	}
	checkFields(t, oneActivity(t, root), map[string]string{"msg": "merge", "pkg": "yay",
		"from": "old111", "to": "new222", "local_commits": "0"})
}

// TestFailuresAreNotActivity609: a failed merge, a failed build and a
// refused Confirm write no activity record; their error records are
// onOperationFailed's.
func TestFailuresAreNotActivity609(t *testing.T) {
	t.Run("merge", func(t *testing.T) {
		root := openLog601(t)
		seeded := &domain.Review{PackageName: "yay", UpstreamCommit: "abc123", Status: domain.ReviewApproved}
		engine, gp, _ := newTestReviewEngine(seeded)
		gp.mergeErr = errors.New("not fast-forward")
		a := App{deps: Dependencies{Git: gp, Reviews: engine}}
		if _, ok := a.executeOperation(Operation{Kind: OpMerge, Pkg: "yay"})().(msgs.OperationFailedMsg); !ok {
			t.Fatal("want OperationFailedMsg")
		}
		if act := applogtest.Activity(t, root); len(act) != 0 {
			t.Errorf("activity = %v, want none", act)
		}
	})
	t.Run("confirm", func(t *testing.T) {
		root := openLog601(t)
		a := App{deps: Dependencies{BuildDB: &mirrorTrackingBuildStore{}, Git: &fakeGitProviderOps{}}}
		if _, ok := a.executeOperation(Operation{Kind: OpConfirm, Pkg: "yay"})().(msgs.OperationFailedMsg); !ok {
			t.Fatal("want OperationFailedMsg")
		}
		if act := applogtest.Activity(t, root); len(act) != 0 {
			t.Errorf("activity = %v, want none", act)
		}
	})
}

func TestFetchActivity609(t *testing.T) {
	t.Run("upstream moved", func(t *testing.T) {
		root := openLog601(t)
		g := &fakeGitProviderOpsDynamic{fakeGitProviderOps: &fakeGitProviderOps{}, beforeHash: "aaa", afterHash: "bbb"}
		a := App{deps: Dependencies{Git: g}}
		if msg := a.executeOperation(Operation{Kind: OpFetch, Pkg: "yay"})(); !isCompleted(msg) {
			t.Fatalf("got %#v", msg)
		}
		checkFields(t, oneActivity(t, root), map[string]string{"msg": "fetch", "pkg": "yay", "from": "aaa", "to": "bbb", "review": ""})
	})
	t.Run("up to date", func(t *testing.T) {
		root := openLog601(t)
		a := App{deps: Dependencies{Git: &fakeGitProviderOps{upstreamCommit: "aaa"}}}
		if msg := a.executeOperation(Operation{Kind: OpFetch, Pkg: "yay"})(); !isCompleted(msg) {
			t.Fatalf("got %#v", msg)
		}
		if act := applogtest.Activity(t, root); len(act) != 0 {
			t.Errorf("activity = %v, want none for a fetch that found nothing new", act)
		}
	})
}

func TestDecisionActivity609(t *testing.T) {
	a, store := app545(t)
	if msg := a.recordDecisionCmd(decide545("yay", domain.ReviewApproved))(); msg.(msgs.DecisionSavedMsg).Err != nil {
		t.Fatalf("got %#v, want a saved decision", msg)
	}
	checkFields(t, oneActivity(t, a.deps.Config.RootPath), map[string]string{"msg": "approve", "pkg": "yay",
		"commit": store.review.UpstreamCommit, "base": store.review.BaseCommit, "review": string(store.review.ID)})
}

// TestBuildRecordedAsActivity609: a successful build writes its activity
// record, with what it was built from.
func TestBuildRecordedAsActivity609(t *testing.T) {
	root := openLog601(t)
	a := App{}
	a.deps.Git = &fakeGitProviderOps{merged: true}
	a.deps.Reviews = review.NewEngine(nil, &fakeReviewStore{
		review: &domain.Review{Status: domain.ReviewApproved, UpstreamCommit: "up111"},
	}, nil, nil)
	a.deps.BuildEngine = build.NewEngine(&fakeBuilder{}, &fakeBuildStore{}, &fakeArtifactStore{}, &fakeGitProviderOps{},
		store.NewStorePaths(t.TempDir()))

	if msg := a.executeOperation(Operation{ID: "pkg", Kind: OpBuild, Pkg: "pkg"})(); !isCompleted(msg) {
		t.Fatalf("got %#v, want OperationCompletedMsg", msg)
	}
	r := oneActivity(t, root)
	checkFields(t, r, map[string]string{"msg": "build", "pkg": "pkg", "status": "success",
		"local_commits": "0", "network": "false"})
	if r.Str("build_id") == "" {
		t.Errorf("record %v has no build_id", r)
	}
}

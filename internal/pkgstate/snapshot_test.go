package pkgstate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/domain"
)

const (
	commitBase     = "1111111111111111111111111111111111111111"
	commitReviewed = "2222222222222222222222222222222222222222"
	commitHead     = "3333333333333333333333333333333333333333"
)

// fixture is a package whose every read succeeds: an Approved, merged
// review, built and confirmed at HEAD, with a newer failed attempt.
type fixture struct {
	reviews *fakeReviews
	builds  *fakeBuilds
	git     *fakeGit
	root    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return &fixture{
		reviews: &fakeReviews{review: &domain.Review{
			UpstreamCommit: commitReviewed,
			BaseCommit:     commitBase,
			Status:         domain.ReviewApproved,
		}},
		builds: &fakeBuilds{
			lastSuccess: &domain.Build{ID: "b1", Status: domain.BuildSuccess, ReviewedCommit: commitHead, Confirmed: true},
			latest:      &domain.Build{ID: "b2", Status: domain.BuildFailed, ReviewedCommit: commitHead},
		},
		git: &fakeGit{
			merged: true,
			head:   commitHead,
			behind: 2,
			local:  1,
			files: map[string]string{
				commitBase:     pkgbuild("1.0", "1"),
				commitReviewed: pkgbuild("1.1", "1"),
				commitHead:     pkgbuild("1.1", "2"),
			},
		},
		root: openLog(t),
	}
}

// openLog is a fresh workspace root with the log writer open on it. The
// writer is global: these tests do not run in parallel.
func openLog(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	applogtest.Open(t, root, false)
	return root
}

func (f *fixture) sources() Sources {
	return Sources{Reviews: f.reviews, Builds: f.builds, Git: f.git}
}

func (f *fixture) load() Snapshot {
	return Load(context.Background(), f.sources(), "yay")
}

// errorLogLines returns the workspace's error log, one "[source] msg"
// line per ERROR record (#601). The writer must be open on root
// (newFixture opens it).
func errorLogLines(t *testing.T, root string) []string {
	t.Helper()
	text := applogtest.Text(applogtest.Errors(t, root))
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(text, "\n"), "\n")
}

// values returns s without its errors, and the reads that failed, so two
// snapshots can be compared field by field.
func values(s Snapshot) (Snapshot, []Read) {
	var failed []Read
	for _, f := range s.Failures() {
		failed = append(failed, f.Read)
	}
	s.ReviewErr, s.MergeErr, s.HeadErr = nil, nil, nil
	s.LastSuccessErr, s.LatestErr, s.VersionsErr = nil, nil, nil
	s.CommitsBehindErr, s.LocalCommitsErr = nil, nil
	return s, failed
}

func TestLoadReadsEverything(t *testing.T) {
	f := newFixture(t)
	got := f.load()

	want := Snapshot{
		Pkg:           "yay",
		Review:        f.reviews.review,
		IsMerged:      true,
		Head:          commitHead,
		LastSuccess:   f.builds.lastSuccess,
		Latest:        f.builds.latest,
		Versions:      Versions{Head: "1.1-2"},
		CommitsBehind: 2,
		LocalCommits:  1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load =\n%+v\nwant\n%+v", got, want)
	}
	if f.git.mergedChecked != commitReviewed {
		t.Errorf("IsMerged asked about %q, want the reviewed commit", f.git.mergedChecked)
	}
	wantCalls := []string{"IsMerged", "LocalHeadCommit", "FileAtCommit " + commitHead, "CommitsBehind", "LocalOnlyCommits"}
	if !reflect.DeepEqual(f.git.calls, wantCalls) {
		t.Errorf("git calls = %v, want %v", f.git.calls, wantCalls)
	}
	if len(f.git.noTimeout) > 0 {
		t.Errorf("git reads without their own timeout: %v", f.git.noTimeout)
	}
	if lines := errorLogLines(t, f.root); lines != nil {
		t.Errorf("error log written with no failed read: %q", lines)
	}
}

// TestLoadOneFailingRead fails one read at a time: only that read's error
// is set, every other read still has its value (except what depends on the
// failed one), and the error log gets one line naming it.
func TestLoadOneFailingRead(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name  string
		fail  func(*fixture)
		read  Read
		want  func(*Snapshot) // the baseline's values changed by the failure
		calls []string        // git calls, when they differ from the baseline
	}{
		{
			name: "review",
			fail: func(f *fixture) { f.reviews.err = boom },
			read: ReadReview,
			want: func(s *Snapshot) {
				s.Review, s.IsMerged, s.Versions = nil, false, Versions{}
			},
			calls: []string{"LocalHeadCommit", "CommitsBehind", "LocalOnlyCommits"},
		},
		{
			name:  "merge check",
			fail:  func(f *fixture) { f.git.mergedErr = boom },
			read:  ReadMerge,
			want:  func(s *Snapshot) { s.IsMerged, s.Versions = false, Versions{} },
			calls: []string{"IsMerged", "LocalHeadCommit", "CommitsBehind", "LocalOnlyCommits"},
		},
		{
			name:  "master HEAD",
			fail:  func(f *fixture) { f.git.headErr = boom },
			read:  ReadHead,
			want:  func(s *Snapshot) { s.Head, s.Versions = "", Versions{} },
			calls: []string{"IsMerged", "LocalHeadCommit", "CommitsBehind", "LocalOnlyCommits"},
		},
		{
			name: "last success",
			fail: func(f *fixture) { f.builds.lastSuccessErr = boom },
			read: ReadLastSuccess,
			want: func(s *Snapshot) { s.LastSuccess = nil },
		},
		{
			name: "latest attempt",
			fail: func(f *fixture) { f.builds.latestErr = boom },
			read: ReadLatest,
			want: func(s *Snapshot) { s.Latest = nil },
		},
		{
			name: "versions",
			fail: func(f *fixture) { f.git.fileErr = map[string]error{commitHead: boom} },
			read: ReadVersions,
			want: func(s *Snapshot) { s.Versions = Versions{} },
		},
		{
			name: "commits behind",
			fail: func(f *fixture) { f.git.behindErr = boom },
			read: ReadCommitsBehind,
			want: func(s *Snapshot) { s.CommitsBehind = 0 },
		},
		{
			name: "local commits",
			fail: func(f *fixture) { f.git.localErr = boom },
			read: ReadLocalCommits,
			want: func(s *Snapshot) { s.LocalCommits = 0 },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseline, _ := values(newFixture(t).load())

			f := newFixture(t)
			tt.fail(f)
			got := f.load()

			gotValues, failed := values(got)
			want := baseline
			tt.want(&want)
			if !reflect.DeepEqual(gotValues, want) {
				t.Errorf("values =\n%+v\nwant\n%+v", gotValues, want)
			}
			if !reflect.DeepEqual(failed, []Read{tt.read}) {
				t.Fatalf("failed reads = %v, want [%v]", failed, tt.read)
			}
			if err := got.Failures()[0].Err; !errors.Is(err, boom) {
				t.Errorf("%v error = %v, want boom", tt.read, err)
			}
			if tt.calls != nil && !reflect.DeepEqual(f.git.calls, tt.calls) {
				t.Errorf("git calls = %v, want %v", f.git.calls, tt.calls)
			}

			checkFailureRecord(t, f.root, got, []string{tt.read.String()}, "boom")
		})
	}
}

func TestLoadNotFoundIsNotAnError(t *testing.T) {
	f := newFixture(t)
	f.reviews.review, f.reviews.err = nil, domain.ErrNotFound
	f.builds.lastSuccess, f.builds.lastSuccessErr = nil, domain.ErrNotFound
	f.builds.latest, f.builds.latestErr = nil, domain.ErrNotFound

	got := f.load()

	if got.Failures() != nil {
		t.Fatalf("Failures = %v, want none", got.Failures())
	}
	if got.Review != nil || got.LastSuccess != nil || got.Latest != nil {
		t.Errorf("Review, LastSuccess, Latest = %v, %v, %v; want nil", got.Review, got.LastSuccess, got.Latest)
	}
	if got.IsMerged {
		t.Error("IsMerged true with no review")
	}
	for _, c := range f.git.calls {
		if c == "IsMerged" || strings.HasPrefix(c, "FileAtCommit") {
			t.Errorf("%s called with no review", c)
		}
	}
	if lines := errorLogLines(t, f.root); lines != nil {
		t.Errorf("error log written for not found: %q", lines)
	}
}

func TestLoadNoReviewedCommitSkipsMergeCheck(t *testing.T) {
	f := newFixture(t)
	f.reviews.review.UpstreamCommit = ""

	got := f.load()

	if got.IsMerged || got.MergeErr != nil {
		t.Errorf("IsMerged, MergeErr = %v, %v; want false, nil", got.IsMerged, got.MergeErr)
	}
	for _, c := range f.git.calls {
		if c == "IsMerged" {
			t.Error("IsMerged called with no reviewed commit")
		}
	}
}

func TestLoadNilSourcesAreFailedReads(t *testing.T) {
	root := openLog(t)
	got := Load(context.Background(), Sources{}, "yay")

	_, failed := values(got)
	want := []Read{ReadReview, ReadHead, ReadLastSuccess, ReadLatest, ReadCommitsBehind, ReadLocalCommits}
	if !reflect.DeepEqual(failed, want) {
		t.Errorf("failed reads = %v, want %v", failed, want)
	}
	for _, f := range got.Failures() {
		if !errors.Is(f.Err, ErrNotConfigured) {
			t.Errorf("%v error = %v, want ErrNotConfigured", f.Read, f.Err)
		}
	}
	reads := make([]string, len(want))
	for i, r := range want {
		reads[i] = r.String()
	}
	checkFailureRecord(t, root, got, reads, ErrNotConfigured.Error())
}

// checkFailureRecord: Load wrote no error record; LogFailures writes one,
// naming the package, the failed reads and the cause, with each read's
// error in err (#607).
func checkFailureRecord(t *testing.T, root string, s Snapshot, reads []string, cause string) {
	t.Helper()
	if lines := errorLogLines(t, root); len(lines) != 0 {
		t.Fatalf("Load wrote the error log: %q", lines)
	}
	LogFailures(context.Background(), s)
	recs := applogtest.Errors(t, root)
	if len(recs) != 1 {
		t.Fatalf("records = %v, want one", recs)
	}
	r := recs[0]
	if r.Str("pkg") != "yay" || r.Str("msg") != "state not read" || r.Str("cause") != cause {
		t.Errorf("record = %v, want pkg yay, msg \"state not read\", cause %q", r, cause)
	}
	if got := fmt.Sprint(r["failed"]); got != fmt.Sprint(reads) {
		t.Errorf("failed = %s, want %v", got, reads)
	}
	for _, read := range reads {
		if !strings.Contains(r.Str("err"), read+": ") {
			t.Errorf("err %q lacks %q", r.Str("err"), read+": ")
		}
	}
}

func TestLoadVersions(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name     string
		status   domain.ReviewStatus
		base     string
		merged   bool
		mergeErr error
		headErr  error
		files    map[string]string
		fileErr  map[string]error
		want     Versions
		wantErr  bool
		reads    []string // FileAtCommit commits, in order
	}{
		{
			name:   "pending",
			status: domain.ReviewPending, base: commitBase,
			want:  Versions{Base: "1.0-1", Reviewed: "1.1-1"},
			reads: []string{commitReviewed, commitBase},
		},
		{
			name:   "pending, first review",
			status: domain.ReviewPending,
			want:   Versions{Reviewed: "1.1-1", FirstReview: true},
			reads:  []string{commitReviewed},
		},
		{
			name:   "pending, reviewed version not readable: no base, no error",
			status: domain.ReviewPending, base: commitBase,
			files: map[string]string{commitReviewed: "pkgname=yay\npkgver=$(date)\npkgrel=1\n"},
			want:  Versions{},
			reads: []string{commitReviewed},
		},
		{
			name:   "pending, reviewed version read fails",
			status: domain.ReviewPending, base: commitBase,
			fileErr: map[string]error{commitReviewed: boom},
			want:    Versions{},
			wantErr: true,
			reads:   []string{commitReviewed},
		},
		{
			name:   "pending, base version read fails",
			status: domain.ReviewPending, base: commitBase,
			fileErr: map[string]error{commitBase: boom},
			want:    Versions{Reviewed: "1.1-1"},
			wantErr: true,
			reads:   []string{commitReviewed, commitBase},
		},
		{
			name:   "approved, not merged",
			status: domain.ReviewApproved, base: commitBase,
			want:  Versions{Base: "1.0-1", Reviewed: "1.1-1"},
			reads: []string{commitReviewed, commitBase},
		},
		{
			name:   "approved and merged",
			status: domain.ReviewApproved, base: commitBase, merged: true,
			want:  Versions{Head: "1.1-2"},
			reads: []string{commitHead},
		},
		{
			name:   "approved, merge check failed: nothing read",
			status: domain.ReviewApproved, base: commitBase, mergeErr: boom,
			want: Versions{},
		},
		{
			name:   "approved and merged, HEAD failed: nothing read",
			status: domain.ReviewApproved, base: commitBase, merged: true, headErr: boom,
			want: Versions{},
		},
		{
			name:   "rejected",
			status: domain.ReviewRejected, base: commitBase,
			want:  Versions{Reviewed: "1.1-1"},
			reads: []string{commitReviewed},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.reviews.review.Status = tt.status
			f.reviews.review.BaseCommit = tt.base
			f.git.merged, f.git.mergedErr, f.git.headErr = tt.merged, tt.mergeErr, tt.headErr
			for c, content := range tt.files {
				f.git.files[c] = content
			}
			f.git.fileErr = tt.fileErr

			got := f.load()

			if got.Versions != tt.want {
				t.Errorf("Versions = %+v, want %+v", got.Versions, tt.want)
			}
			if (got.VersionsErr != nil) != tt.wantErr {
				t.Errorf("VersionsErr = %v, want error: %v", got.VersionsErr, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(got.VersionsErr, boom) {
				t.Errorf("VersionsErr = %v, want boom", got.VersionsErr)
			}
			var reads []string
			for _, c := range f.git.calls {
				if commit, ok := strings.CutPrefix(c, "FileAtCommit "); ok {
					reads = append(reads, commit)
				}
			}
			if !reflect.DeepEqual(reads, tt.reads) {
				t.Errorf("versions read at %v, want %v", reads, tt.reads)
			}
		})
	}
}

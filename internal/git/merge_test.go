package git

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// Merge's call sequence (see merge.go):
//
//	0 for-each-ref refs/heads/master    (localMasterStrict)
//	1 rev-parse --verify <commit>^{commit}
//	2 rev-parse <local>^{tree}          (isEmptyMaster; skipped when local == "")
//	first merge: push origin <target>:refs/heads/master, then reset --hard <target>
//	otherwise:   merge-base master <target>, then push and merge --ff-only,
//	             nothing (already contained), or rev-list --count
//	             <target>..master on divergence
//
// The push always comes before master moves (#624).

const (
	testLocal  = "abc123"
	testTarget = "fff999"
	testPush   = testTarget + ":refs/heads/master"
)

func newMergeProvider(r *fakeRunner) *provider {
	return &provider{runner: r, catalog: &fakeCatalog{}, forge: &fakeForge{}, client: http.DefaultClient}
}

func mergeArgsEqual(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// mergeAssertNoCall fails if any recorded call's first argument is cmd.
func mergeAssertNoCall(t *testing.T, calls []runnerCall, cmd string) {
	t.Helper()
	for _, c := range calls {
		if len(c.Args) > 0 && c.Args[0] == cmd {
			t.Fatalf("unexpected %q call: %#v", cmd, c.Args)
		}
	}
}

// mergeAssertNoUpstreamRef enforces workflow.md § Merge: Merge must use
// the reviewed commit, never the moving upstream/master ref.
func mergeAssertNoUpstreamRef(t *testing.T, calls []runnerCall) {
	t.Helper()
	for _, c := range calls {
		for _, a := range c.Args {
			if a == "upstream/master" {
				t.Fatalf("Merge used upstream/master: %#v", c.Args)
			}
		}
	}
}

func TestMergeFirstImport(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{
			testLocal + "\n",     // for-each-ref
			testTarget + "\n",    // rev-parse ^{commit}
			emptyTreeHash + "\n", // rev-parse ^{tree}
			"master\n",           // branch --show-current
		},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 6 {
		t.Fatalf("expected 6 calls, got %d: %#v", len(r.calls), r.calls)
	}
	if !mergeArgsEqual(r.calls[4].Args, "push", "origin", testPush) {
		t.Fatalf("unexpected push call: %#v", r.calls[4].Args)
	}
	if !mergeArgsEqual(r.calls[5].Args, "reset", "--hard", testTarget) {
		t.Fatalf("unexpected reset call: %#v", r.calls[5].Args)
	}
	mergeAssertNoUpstreamRef(t, r.calls)
}

func TestMergeFirstImportNoMasterRef(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{
			"",                // for-each-ref: master absent
			testTarget + "\n", // rev-parse ^{commit}
			"master\n",        // branch --show-current: master, not born yet
		},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 5 {
		t.Fatalf("expected 5 calls, got %d: %#v", len(r.calls), r.calls)
	}
	if !mergeArgsEqual(r.calls[3].Args, "push", "origin", testPush) {
		t.Fatalf("unexpected push call: %#v", r.calls[3].Args)
	}
	if !mergeArgsEqual(r.calls[4].Args, "reset", "--hard", testTarget) {
		t.Fatalf("unexpected reset call: %#v", r.calls[4].Args)
	}
	mergeAssertNoUpstreamRef(t, r.calls)
}

func TestMergeSubsequent(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{
			testLocal + "\n",  // for-each-ref
			testTarget + "\n", // rev-parse ^{commit}
			"deadbeef\n",      // rev-parse ^{tree} — not emptyTreeHash
			testLocal + "\n",  // merge-base == local: fast-forward possible
			"master\n",        // branch --show-current
		},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 7 {
		t.Fatalf("expected 7 calls, got %d: %#v", len(r.calls), r.calls)
	}
	if !mergeArgsEqual(r.calls[3].Args, "merge-base", "master", testTarget) {
		t.Fatalf("unexpected merge-base call: %#v", r.calls[3].Args)
	}
	if !mergeArgsEqual(r.calls[5].Args, "push", "origin", testPush) {
		t.Fatalf("unexpected push call: %#v", r.calls[5].Args)
	}
	if !mergeArgsEqual(r.calls[6].Args, "merge", "--ff-only", testTarget) {
		t.Fatalf("unexpected merge call: %#v", r.calls[6].Args)
	}
	mergeAssertNoUpstreamRef(t, r.calls)
}

func TestMergeUsesResolvedCommit(t *testing.T) {
	// A short reviewed commit is resolved once; every later call uses
	// the full SHA rev-parse returned, never the caller's string.
	r := &fakeRunner{
		outputs: []string{testLocal + "\n", testTarget + "\n", "deadbeef\n", testLocal + "\n", "master\n"},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), "fff"); err != nil {
		t.Fatal(err)
	}
	if !mergeArgsEqual(r.calls[1].Args, "rev-parse", "--verify", "--quiet", "fff^{commit}") {
		t.Fatalf("unexpected rev-parse call: %#v", r.calls[1].Args)
	}
	if !mergeArgsEqual(r.calls[3].Args, "merge-base", "master", testTarget) {
		t.Fatalf("merge-base did not use the resolved SHA: %#v", r.calls[3].Args)
	}
	if !mergeArgsEqual(r.calls[5].Args, "push", "origin", testPush) {
		t.Fatalf("push did not use the resolved SHA: %#v", r.calls[5].Args)
	}
	if !mergeArgsEqual(r.calls[6].Args, "merge", "--ff-only", testTarget) {
		t.Fatalf("merge did not use the resolved SHA: %#v", r.calls[6].Args)
	}
}

// A failed push changes nothing local (#624): no reset or merge runs,
// so master stays where it was and Merge can run again.
func TestMergePushFailureLeavesMaster624(t *testing.T) {
	for name, tc := range map[string]struct {
		outputs []string
		push    int // index of the push call
	}{
		"first merge": {[]string{testLocal + "\n", testTarget + "\n", emptyTreeHash + "\n", "master\n"}, 4},
		"later merge": {[]string{testLocal + "\n", testTarget + "\n", "deadbeef\n", testLocal + "\n", "master\n"}, 5},
	} {
		t.Run(name, func(t *testing.T) {
			errs := make([]error, tc.push+1)
			errs[tc.push] = errors.New("push rejected")
			r := &fakeRunner{outputs: tc.outputs, errs: errs}
			err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget)
			if err == nil {
				t.Fatal("expected error")
			}
			var lu *LocalUpdateError
			if errors.As(err, &lu) {
				t.Fatalf("a failed push is not a failed local step: %v", err)
			}
			if len(r.calls) != tc.push+1 || !mergeArgsEqual(r.calls[tc.push].Args, "push", "origin", testPush) {
				t.Fatalf("expected the push to be the last call, got %#v", r.calls)
			}
			mergeAssertNoCall(t, r.calls, "reset")
			mergeAssertNoCall(t, r.calls, "merge")
		})
	}
}

// A failed local step after the push is a *LocalUpdateError (#624): the
// commit is on origin, master did not move, and the row says so.
func TestMergeLocalStepFailure624(t *testing.T) {
	for name, tc := range map[string]struct {
		outputs []string
		step    int // index of the local step
		cmd     string
	}{
		"first merge": {[]string{testLocal + "\n", testTarget + "\n", emptyTreeHash + "\n", "master\n"}, 5, "reset"},
		"later merge": {[]string{testLocal + "\n", testTarget + "\n", "deadbeef\n", testLocal + "\n", "master\n"}, 6, "merge"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := make([]error, tc.step+1)
			errs[tc.step] = &Error{Args: []string{tc.cmd}, Err: errors.New("exit status 128"), Stderr: "fatal: unable to write index"}
			r := &fakeRunner{outputs: tc.outputs, errs: errs}
			err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget)
			var lu *LocalUpdateError
			if !errors.As(err, &lu) {
				t.Fatalf("expected *LocalUpdateError, got %v", err)
			}
			if lu.Commit != testTarget {
				t.Fatalf("Commit %q, want %q", lu.Commit, testTarget)
			}
			if len(r.calls) != tc.step+1 || r.calls[tc.step].Args[0] != tc.cmd {
				t.Fatalf("expected %s to be the last call, got %#v", tc.cmd, r.calls)
			}
			if !mergeArgsEqual(r.calls[tc.step-1].Args, "push", "origin", testPush) {
				t.Fatalf("expected the push just before %s, got %#v", tc.cmd, r.calls)
			}
		})
	}
}

func TestLocalUpdateErrorReason624(t *testing.T) {
	gitErr := &Error{Args: []string{"merge"}, Err: errors.New("exit status 128"), Stderr: "fatal: unable to write index"}
	e := &LocalUpdateError{Commit: "0123456789abcdef", Err: gitErr}
	const row = "reviewed commit 0123456 is on origin, but local master was not updated: run Merge again: "
	// One part, so that a long line of git's is cut, not the row (#645).
	want := []string{row + "fatal: unable to write index"}
	got := e.Reason()
	if !slices.Equal(got, want) {
		t.Fatalf("Reason() = %q\nwant %q", got, want)
	}
	if !errors.Is(e, gitErr) {
		t.Fatal("LocalUpdateError does not unwrap to the local step's error")
	}
	plain := &LocalUpdateError{Commit: "0123456789abcdef", Err: errors.New("boom")}
	if got := plain.Reason(); !slices.Equal(got, []string{row + "boom"}) {
		t.Fatalf("Reason() without a git error = %q", got)
	}
}

func TestMergeRepoPathFailure(t *testing.T) {
	r := &fakeRunner{}
	p := &provider{runner: r, catalog: &fakeCatalog{err: errors.New("boom")}, forge: &fakeForge{}, client: http.DefaultClient}
	if err := p.Merge(context.Background(), domain.PackageName("yay"), testTarget); err == nil {
		t.Fatal("expected error")
	}
	if len(r.calls) != 0 {
		t.Fatalf("expected no git calls, got %#v", r.calls)
	}
}

func TestMergeEmptyCommit(t *testing.T) {
	r := &fakeRunner{}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), ""); err == nil {
		t.Fatal("expected error")
	}
	if len(r.calls) != 0 {
		t.Fatalf("expected no git calls, got %#v", r.calls)
	}
}

func TestMergeStrictLookupFailureNeverResets(t *testing.T) {
	// A git failure while reading master must not be mistaken for
	// "no master" — that would take the reset --hard path.
	r := &fakeRunner{errs: []error{errors.New("git broke")}}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err == nil {
		t.Fatal("expected error")
	}
	if len(r.calls) != 1 {
		t.Fatalf("expected only the master lookup, got %#v", r.calls)
	}
	mergeAssertNoCall(t, r.calls, "reset")
}

func TestMergeReviewedCommitNotFound(t *testing.T) {
	for name, r := range map[string]*fakeRunner{
		"rev-parse error": {
			outputs: []string{testLocal + "\n"},
			errs:    []error{nil, errors.New("unknown revision")},
		},
		"empty output": {
			outputs: []string{testLocal + "\n", ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err == nil {
				t.Fatal("expected error")
			}
			if len(r.calls) != 2 {
				t.Fatalf("expected 2 calls, got %#v", r.calls)
			}
			mergeAssertNoCall(t, r.calls, "reset")
			mergeAssertNoCall(t, r.calls, "merge")
			mergeAssertNoCall(t, r.calls, "push")
		})
	}
}

func TestMergeLocalCommitsBlockFastForward(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{
			testLocal + "\n",  // for-each-ref
			testTarget + "\n", // rev-parse ^{commit}
			"deadbeef\n",      // rev-parse ^{tree}
			"0ld000\n",        // merge-base: neither local nor target
			"2\n",             // rev-list --count target..master
		},
	}
	err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget)
	var nff *NotFastForwardError
	if !errors.As(err, &nff) {
		t.Fatalf("expected *NotFastForwardError, got %v", err)
	}
	if nff.LocalCommits != 2 || nff.Commit != testTarget || nff.Package != "yay" {
		t.Fatalf("unexpected error fields: %+v", nff)
	}
	if !mergeArgsEqual(r.calls[4].Args, "rev-list", "--count", testTarget+"..master") {
		t.Fatalf("unexpected count call: %#v", r.calls[4].Args)
	}
	if len(r.calls) != 5 {
		t.Fatalf("expected 5 calls, got %#v", r.calls)
	}
	mergeAssertNoCall(t, r.calls, "merge")
	mergeAssertNoCall(t, r.calls, "push")
	mergeAssertNoCall(t, r.calls, "reset")
}

func TestMergeLocalCommitCountFailure(t *testing.T) {
	for name, r := range map[string]*fakeRunner{
		"rev-list error": {
			outputs: []string{testLocal + "\n", testTarget + "\n", "deadbeef\n", "0ld000\n"},
			errs:    []error{nil, nil, nil, nil, errors.New("boom")},
		},
		"non-numeric": {
			outputs: []string{testLocal + "\n", testTarget + "\n", "deadbeef\n", "0ld000\n", "lots\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget)
			if err == nil {
				t.Fatal("expected error")
			}
			var nff *NotFastForwardError
			if errors.As(err, &nff) {
				t.Fatalf("a failed count must not produce NotFastForwardError: %v", err)
			}
			mergeAssertNoCall(t, r.calls, "push")
		})
	}
}

// Master exactly at the reviewed commit is already contained: nothing to
// merge or push. The old push retry here could not be reached from the
// TUI (the package is Merged, Merge disabled) and is gone (#624).
func TestMergeAlreadyAtReviewedCommitDoesNothing624(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{
			testTarget + "\n", // for-each-ref: master already at target
			testTarget + "\n", // rev-parse ^{commit}
			"deadbeef\n",      // rev-parse ^{tree}
			testTarget + "\n", // merge-base == target
		},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 4 {
		t.Fatalf("expected 4 calls, got %#v", r.calls)
	}
	mergeAssertNoCall(t, r.calls, "push")
	mergeAssertNoCall(t, r.calls, "merge")
}

func TestMergeAlreadyContainedWithLocalCommitsDoesNotPush(t *testing.T) {
	// Master contains the reviewed commit plus local commits on top.
	// Pushing would publish unreviewed commits as part of this review.
	r := &fakeRunner{
		outputs: []string{
			testLocal + "\n",  // for-each-ref: master ahead of target
			testTarget + "\n", // rev-parse ^{commit}
			"deadbeef\n",      // rev-parse ^{tree}
			testTarget + "\n", // merge-base == target
		},
	}
	if err := newMergeProvider(r).Merge(context.Background(), domain.PackageName("yay"), testTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 4 {
		t.Fatalf("expected 4 calls, got %#v", r.calls)
	}
	mergeAssertNoCall(t, r.calls, "push")
	mergeAssertNoCall(t, r.calls, "merge")
}

func TestNotFastForwardErrorMessage(t *testing.T) {
	e := &NotFastForwardError{Package: "yay", Commit: "0123456789abcdef", LocalCommits: 3}
	want := "master has 3 local commit(s) not in reviewed commit 0123456; fast-forward impossible — resolve in git (rebase or reset) and retry"
	if e.Error() != want {
		t.Fatalf("got %q\nwant %q", e.Error(), want)
	}
}

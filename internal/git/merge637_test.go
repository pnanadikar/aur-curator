package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMerge637_NotOnMaster: on any other branch, or none, Merge pushes
// nothing and changes nothing; after switching back it works.
func TestMerge637_NotOnMaster(t *testing.T) {
	const (
		onMine   = "run git switch master in the clone, then Merge again: it is on branch mine"
		detached = "run git switch master in the clone, then Merge again: it is on a commit, not a branch"
	)
	for _, tt := range []struct {
		name  string
		leave func(t *testing.T, clone string) // moves the clone off master
		row   string
	}{
		{"another branch", func(t *testing.T, clone string) {
			runGit(t, clone, "switch", "-c", "mine")
		}, onMine},
		{"another branch with a commit", func(t *testing.T, clone string) {
			runGit(t, clone, "switch", "-c", "mine")
			writeFile(t, filepath.Join(clone, "notes.txt"), "mine\n")
			runGit(t, clone, "add", "notes.txt")
			runGit(t, clone, "commit", "-m", "my own commit")
		}, onMine},
		{"another branch with an edit", func(t *testing.T, clone string) {
			runGit(t, clone, "switch", "-c", "mine")
			writeFile(t, filepath.Join(clone, "notes.txt"), "mine\n")
			runGit(t, clone, "add", "notes.txt")
		}, onMine},
		{"detached", func(t *testing.T, clone string) {
			runGit(t, clone, "checkout", "--detach")
		}, detached},
	} {
		for _, later := range []bool{false, true} {
			name := tt.name + ", first merge"
			if later {
				name = tt.name + ", later merge"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				w := newWorld629(t)
				if err := w.importPkg(); err != nil {
					t.Fatal(err)
				}
				clone := filepath.Join(w.root, "yay")
				if later {
					if err := w.p.Merge(ctx, "yay", w.tip+"~1"); err != nil {
						t.Fatal(err)
					}
				}
				tt.leave(t, clone)
				state := func() string {
					return runGit(t, clone, "for-each-ref") + runGit(t, clone, "status", "--porcelain", "--branch") +
						runGit(t, clone, "rev-parse", "HEAD") + "origin: " + runGit(t, w.origin, "for-each-ref")
				}
				before := state()

				err := w.p.Merge(ctx, "yay", w.tip)
				var e *NotOnMasterError
				if !errors.As(err, &e) {
					t.Fatalf("err = %v, want a *NotOnMasterError", err)
				}
				if got := e.Reason(); len(got) != 1 || got[0] != tt.row {
					t.Errorf("row = %q, want %q", got, tt.row)
				}
				if !strings.Contains(err.Error(), "git -C "+clone+" switch master") {
					t.Errorf("err = %v, want the whole command", err)
				}
				if after := state(); after != before {
					t.Errorf("something changed:\nbefore:\n%s\nafter:\n%s", before, after)
				}
				_, statErr := os.Stat(filepath.Join(clone, "notes.txt"))
				if strings.Contains(tt.name, "with") && statErr != nil {
					t.Errorf("the user's file: %v", statErr)
				}

				runGit(t, clone, "switch", "master")
				if err := w.p.Merge(ctx, "yay", w.tip); err != nil {
					t.Fatalf("Merge on master: %v", err)
				}
				if merged, err := w.p.IsMerged(ctx, "yay", w.tip); err != nil || !merged {
					t.Errorf("IsMerged = %v, %v; want true", merged, err)
				}
			})
		}
	}
}

// TestMerge637_AlreadyMerged: with nothing to do, the branch is no matter.
func TestMerge637_AlreadyMerged(t *testing.T) {
	w := newWorld629(t)
	if err := w.importPkg(); err != nil {
		t.Fatal(err)
	}
	if err := w.p.Merge(context.Background(), "yay", w.tip); err != nil {
		t.Fatal(err)
	}
	runGit(t, filepath.Join(w.root, "yay"), "switch", "-c", "mine")
	if err := w.p.Merge(context.Background(), "yay", w.tip); err != nil {
		t.Errorf("Merge with nothing to do: %v", err)
	}
}

// TestMerge637_BranchUnreadable: a branch that cannot be read stops Merge.
func TestMerge637_BranchUnreadable(t *testing.T) {
	r := &fakeRunner{
		outputs: []string{testLocal + "\n", testTarget + "\n", emptyTreeHash + "\n"},
		errs:    []error{nil, nil, nil, errors.New("git broke")},
	}
	err := newMergeProvider(r).Merge(context.Background(), "yay", testTarget)
	if err == nil || !strings.Contains(err.Error(), "git broke") {
		t.Errorf("err = %v, want git's failure", err)
	}
	mergeAssertNoCall(t, r.calls, "push")
	mergeAssertNoCall(t, r.calls, "reset")
}

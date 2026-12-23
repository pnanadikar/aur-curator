package publish

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/durable"
)

// Tests for #628: a cancel stops Publish until repo-add starts, repo-add is
// never interrupted, and a locked repository is explained. repo-add is a
// script that says what it saw through files in its own directory, so no
// test depends on timing.

// script628 writes an executable script called name and returns its path and
// directory. In body, $D is that directory and $1 is the database.
func script628(t *testing.T, name, body string) (path, dir string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nD='"+dir+"'\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

// waitFor628 waits until path exists.
func waitFor628(t *testing.T, path string) {
	t.Helper()
	for range 1000 {
		if exists(t, path) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s did not appear", path)
}

// TestPublish628_CancelBeforeRepoAdd: a publish cancelled before repo-add
// starts does not run it, restores the repository and reports a cancel.
func TestPublish628_CancelBeforeRepoAdd(t *testing.T) {
	t.Parallel()
	repoAdd, dir := script628(t, "repo-add", `touch "$D/ran"`)
	p, repo := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("rebuilt")}, artifactFile{pkgB, []byte("new")})
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.syncDir = func(d string) error { cancel(); return durable.SyncDir(d) } // the step before repo-add

	if err := p.Publish(ctx, "mypkg"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want a cancel", err)
	}
	if exists(t, filepath.Join(dir, "ran")) {
		t.Error("repo-add ran after the cancel")
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("published"))
	assertRepoNames(t, repo, pkgA)
}

// TestPublish628_CancelDuringRepoAdd: a cancel while repo-add runs does not
// stop it, and the publish finishes.
func TestPublish628_CancelDuringRepoAdd(t *testing.T) {
	t.Parallel()
	repoAdd, dir := script628(t, "repo-add", `touch "$D/started"
while [ ! -e "$D/go" ]; do sleep 0.01; done
touch "$1"`)
	p, repo := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("rebuilt")})
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- p.Publish(ctx, "mypkg") }()
	waitFor628(t, filepath.Join(dir, "started"))
	cancel()
	select { // repo-add waits for "go": an end now means the cancel stopped it
	case err := <-done:
		t.Fatalf("Publish ended on the cancel: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	writeRepoFile(t, filepath.Join(dir, "go"), nil)

	if err := <-done; err != nil {
		t.Fatalf("Publish: %v", err)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt"))
	assertRepoNames(t, repo, pkgA, db552)
}

// TestPublish628_RepoAddOutlivesTheApp: repo-add writes to files, not to a
// pipe that loses its reader when aur-curator ends, and leads its own
// process group. The output file is removed afterwards.
func TestPublish628_RepoAddOutlivesTheApp(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	repoAdd, dir := script628(t, "repo-add", `[ -f /proc/$$/fd/1 ] && [ -f /proc/$$/fd/2 ] && touch "$D/files"
echo $$ > "$D/pid"
cut -d' ' -f5 /proc/$$/stat > "$D/pgrp"
touch "$1"`)
	p, _ := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("new")})

	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if !exists(t, filepath.Join(dir, "files")) {
		t.Error("repo-add's output is not a regular file")
	}
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, filepath.Join(dir, "pgrp"), pid)
	assertRepoNames(t, os.Getenv("TMPDIR")) // empty
}

// TestPublish628_CancelWithFailedUndo: when the undo fails, a cancelled
// publish is a failure that names the file, not a cancel.
func TestPublish628_CancelWithFailedUndo(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "true", artifactFile{pkgA, []byte("rebuilt")})
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.syncDir = func(string) error {
		cancel()
		return os.Remove(filepath.Join(repo, pkgA+backupSuffix)) // nothing to restore from
	}

	err := p.Publish(ctx, "mypkg")
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want a failure that is not a cancel", err)
	}
	if !strings.Contains(err.Error(), "repository not fully restored") || !strings.Contains(err.Error(), pkgA) {
		t.Errorf("err = %v, want it to name the file not restored", err)
	}
}

// deadPID628 is the number of a process that has ended.
func deadPID628(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// running628 starts a script called name and returns its process number.
func running628(t *testing.T, name string) int {
	t.Helper()
	path, dir := script628(t, name, `touch "$D/started"
while [ ! -e "$D/go" ]; do sleep 0.01; done`)
	cmd := exec.Command(path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		writeRepoFile(t, filepath.Join(dir, "go"), nil)
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	waitFor628(t, filepath.Join(dir, "started"))
	return cmd.Process.Pid
}

// TestPublish628_Locked: a repo-add that fails with its lock file there is
// explained in one row, from the process the lock names. The error keeps
// the lock's path and repo-add's output, and the lock is not deleted.
func TestPublish628_Locked(t *testing.T) {
	const lock = db552 + lockSuffix
	add, remove := running628(t, "repo-add"), running628(t, "repo-remove")
	stale := "delete " + lock + " and publish again: the repository is locked, but no repo-add is running"
	unreadable := "the repository is locked, and its lock " + lock + " cannot be read"
	tests := []struct{ name, content, want string }{
		{"repo-add running", fmt.Sprintf("%d\n", add), fmt.Sprintf("the repository is locked by repo-add (process %d): publish again when it has finished", add)},
		{"repo-remove running", fmt.Sprintf("%d\n", remove), fmt.Sprintf("the repository is locked by repo-remove (process %d): publish again when it has finished", remove)},
		{"no such process", fmt.Sprintf("%d\n", deadPID628(t)), stale},
		{"the number is another program's", strconv.Itoa(os.Getpid()), stale},
		{"empty", "", unreadable},
		{"not a number", "x\n", unreadable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoAdd, _ := script628(t, "repo-add", "echo 'Failed to acquire lockfile'; exit 2")
			p, repo := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("new")})
			writeRepoFile(t, filepath.Join(repo, lock), []byte(tt.content))

			err := p.Publish(context.Background(), "mypkg")
			var locked *LockedError
			if !errors.As(err, &locked) {
				t.Fatalf("err = %v, want a *LockedError", err)
			}
			if got := locked.Reason(); len(got) != 1 || got[0] != tt.want {
				t.Errorf("row = %q, want %q", got, tt.want)
			}
			for _, want := range []string{filepath.Join(repo, lock), "Failed to acquire lockfile"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to contain %q", err, want)
				}
			}
			assertRepoNames(t, repo, lock)
		})
	}
}

// TestPublish628_FailureText: a failure without a lock has repo-add's
// output, or why it could not be run when there is none.
func TestPublish628_FailureText(t *testing.T) {
	t.Parallel()
	failing, _ := script628(t, "repo-add", "echo 'not a package'; exit 1")
	for repoAdd, want := range map[string]string{
		failing:                 "not a package",
		"/nonexistent/repo-add": "no such file or directory",
	} {
		p, repo := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("new")})
		err := p.Publish(context.Background(), "mypkg")
		var locked *LockedError
		if err == nil || errors.As(err, &locked) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want a plain failure with %q", repoAdd, err, want)
		}
		assertRepoNames(t, repo)
	}
}

// killedPublish628 is a repository as a publish leaves it when aur-curator
// ends after repo-add started: the new file in place, the old one still
// beside it as the backup.
func killedPublish628(t *testing.T, repoAdd string) (*impl, string) {
	t.Helper()
	p, repo := newPublisher379(t, repoAdd, artifactFile{pkgA, []byte("rebuilt")})
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("rebuilt"))
	writeRepoFile(t, filepath.Join(repo, pkgA+backupSuffix), []byte("published"))
	return p, repo
}

// TestPublish628_LeftoverBackupRemoved: publishing the same build again
// after aur-curator quit during repo-add removes the backup that publish
// left, although the package file itself does not change.
func TestPublish628_LeftoverBackupRemoved(t *testing.T) {
	t.Parallel()
	p, repo := killedPublish628(t, "touch")
	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt"))
	assertRepoNames(t, repo, pkgA, db552)
}

// TestPublish628_LeftoverBackupKeptOnFailure: until repo-add succeeds the
// database may still name the backed-up file, so a failed publish leaves
// both files as they were.
func TestPublish628_LeftoverBackupKeptOnFailure(t *testing.T) {
	t.Parallel()
	p, repo := killedPublish628(t, "false")
	if err := p.Publish(context.Background(), "mypkg"); err == nil {
		t.Fatal("expected a repo-add failure")
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("rebuilt"))
	assertContent(t, filepath.Join(repo, pkgA+backupSuffix), []byte("published"))
}

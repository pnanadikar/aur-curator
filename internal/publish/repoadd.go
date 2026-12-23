package publish

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pramod/aur-curator/internal/procgroup"
	"github.com/pramod/aur-curator/internal/trace"
)

// lockSuffix is what repo-add and repo-remove append to the database's
// path for their lock file.
const lockSuffix = ".lck"

// runRepoAdd registers pkgs in the database at db. Once started, repo-add
// is never interrupted (#628): stopped part way it can leave its lock, or
// a database naming files that Publish then takes back. So:
//
//   - it runs without ctx's cancel; Publish checks for one just before;
//   - it has its own process group, so a signal to the terminal's group
//     (the terminal closing) does not reach it;
//   - its output goes to a file, not a pipe: if aur-curator ends first, a
//     pipe would have no reader, and repo-add's next message could end it.
//
// On failure the error has repo-add's output; when the repository is
// locked it is a *LockedError.
func (p *impl) runRepoAdd(ctx context.Context, db string, pkgs []string) error {
	out, err := os.CreateTemp("", "aur-curator-repo-add-*.log")
	if err != nil {
		return fmt.Errorf("create a file for repo-add's output: %w", err)
	}
	defer func() {
		if cerr := errors.Join(out.Close(), os.Remove(out.Name())); cerr != nil {
			// A leftover temporary file changes nothing about the publish.
			trace.Log(ctx, "publish", "phase", "cleanup", "status", "failed", "path", out.Name(), "error", cerr.Error())
		}
	}()

	cmd := exec.Command(p.repoAdd, append([]string{db}, pkgs...)...) //nolint:gosec // repo-add itself; the paths are files Publish placed in the repository
	cmd.Stdout, cmd.Stderr = out, out
	runErr := procgroup.Run(context.WithoutCancel(ctx), cmd, "to", "subprocess", "from", "publisher", "cmd", "repo-add")
	if runErr == nil {
		return nil
	}

	output, readErr := os.ReadFile(out.Name())
	detail := string(output)
	switch {
	case readErr != nil:
		detail = fmt.Sprintf("%v; its output could not be read: %v", runErr, readErr)
	case len(bytes.TrimSpace(output)) == 0:
		detail = runErr.Error() // it did not start, or said nothing
	}
	failed := fmt.Errorf("repo-add failed (%s): %s", cmd.String(), detail)
	if locked := lockedBy(db + lockSuffix); locked != nil {
		locked.Err = failed
		return locked
	}
	return failed
}

// LockedError is a repo-add that failed because the repository is locked
// (#628): its lock file, and whether the repo-add or repo-remove that made
// it is still running. Publish reports the lock and never deletes it.
type LockedError struct {
	Path    string // the lock file
	PID     int    // the process number in it; 0 when it could not be read
	Holder  string // "repo-add" or "repo-remove" while PID is one; else ""
	ReadErr error  // why the lock, or its process, could not be read
	Err     error  // repo-add's own failure; nil from CheckLock
}

// row is what the lane shows. A row is cut to one line, so what to do
// comes first and the lock is named by its file name alone.
func (e *LockedError) row() string {
	name := filepath.Base(e.Path)
	switch {
	case e.ReadErr != nil:
		return fmt.Sprintf("the repository is locked, and its lock %s cannot be read", name)
	case e.Holder != "":
		return fmt.Sprintf("the repository is locked by %s (process %d): publish again when it has finished", e.Holder, e.PID)
	default:
		return fmt.Sprintf("delete %s and publish again: the repository is locked, but no repo-add is running", name)
	}
}

// Error is the row, the lock's full path and repo-add's failure, for the
// error log.
func (e *LockedError) Error() string {
	s := fmt.Sprintf("%s (lock file %s)", e.row(), e.Path)
	if e.ReadErr != nil {
		s += fmt.Sprintf(": %v", e.ReadErr)
	}
	if e.Err != nil {
		s += fmt.Sprintf(": %v", e.Err)
	}
	return s
}

// Reason is what the lane shows (widgets.FailureReason, #581).
func (e *LockedError) Reason() []string { return []string{e.row()} }

// Unwrap returns repo-add's own failure.
func (e *LockedError) Unwrap() error { return e.Err }

// CheckLock returns a *LockedError when the repository whose database is at
// db is locked, else nil. For `check` (#631), which runs no repo-add.
func CheckLock(db string) error {
	if locked := lockedBy(db + lockSuffix); locked != nil {
		return locked
	}
	return nil
}

// lockedBy describes the lock file at path, or returns nil when there is
// none. The file holds the process number of the script that made it, and
// that process carries the script's name.
func lockedBy(path string) *LockedError {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	e := &LockedError{Path: path}
	if err != nil {
		e.ReadErr = err
		return e
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		e.ReadErr = fmt.Errorf("no process number in it: %q", data)
		return e
	}
	e.PID = pid
	comm, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
	switch {
	case errors.Is(err, fs.ErrNotExist): // no such process
	case err != nil:
		e.ReadErr = err
	default:
		if name := strings.TrimSpace(string(comm)); name == "repo-add" || name == "repo-remove" {
			e.Holder = name
		}
	}
	return e
}

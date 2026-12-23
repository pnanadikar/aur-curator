package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/trace"
)

// unknownValue is an activity field whose value could not be read: the
// change happened, so its record is written, and says what it could not
// say (#609).
const unknownValue = "unknown"

// headCommitReader is the git read a removal's record needs.
type headCommitReader interface {
	LocalHeadCommit(ctx context.Context, pkg domain.PackageName) (string, error)
}

// removal is remove's one activity record (domain.md § Workspace → Logs,
// workflow.md § Remove Mechanics, #609): what the package was, and what
// was deleted. parts holds each single part's outcome ("deleted" or
// "failed"), in the order the steps ran.
type removal struct {
	lastCommit, published, installed string
	parts                            []string
	builds, artifacts                int
}

// newRemoval reads what the package was, before anything is deleted: its
// master HEAD and whether its last success was published. A read that
// fails leaves that field unknown.
func newRemoval(ctx context.Context, g headCommitReader, bs lastSuccessGetter, pkg domain.PackageName) *removal {
	r := &removal{lastCommit: unknownValue, published: unknownValue, installed: unknownValue}
	if head, err := g.LocalHeadCommit(ctx, pkg); err == nil && head != "" {
		r.lastCommit = head
	} else if err != nil {
		trace.Log(ctx, "remove", "read", "head", "status", "failed", "error", err.Error())
	}
	ls, err := bs.GetLastSuccess(pkg)
	switch {
	case errors.Is(err, domain.ErrNotFound), err == nil && ls == nil:
		r.published = "false"
	case err != nil:
		trace.Log(ctx, "remove", "read", "last-success", "status", "failed", "error", err.Error())
	default:
		r.published = fmt.Sprint(ls.Published)
	}
	return r
}

// step records one part's outcome, as the record's field and as a debug
// record.
func (r *removal) step(ctx context.Context, part string, deleted bool) {
	status := "failed"
	if deleted {
		status = "deleted"
	}
	r.parts = append(r.parts, part, status)
	trace.Log(ctx, "remove", "step", part, "status", status)
}

// deletedAny reports whether anything was deleted: a removal that deleted
// nothing changed nothing, and is not activity.
func (r *removal) deletedAny() bool {
	if r.builds > 0 || r.artifacts > 0 {
		return true
	}
	for i := 1; i < len(r.parts); i += 2 {
		if r.parts[i] == "deleted" {
			return true
		}
	}
	return false
}

// fields is the record's fields, in the order domain.md gives them.
func (r *removal) fields() []string {
	kv := []string{"last_commit", r.lastCommit, "published", r.published, "installed", r.installed}
	part := func(name string) {
		for i := 0; i+1 < len(r.parts); i += 2 {
			if r.parts[i] == name {
				kv = append(kv, name, r.parts[i+1])
			}
		}
	}
	part("remote")
	kv = append(kv, "builds", fmt.Sprint(r.builds))
	part("review")
	part("build")
	kv = append(kv, "artifacts", fmt.Sprint(r.artifacts))
	part("store")
	part("clone")
	return kv
}

// log writes the record when anything was deleted, a partial removal
// too.
func (r *removal) log(ctx context.Context, name string) {
	if !r.deletedAny() {
		trace.Log(ctx, "remove", "status", "nothing-deleted")
		return
	}
	aurlog.Log(ctx, "remove", name, r.fields()...)
}

// repoDeleter is the part of git.Forge a removal uses.
type repoDeleter interface {
	DeleteRepository(ctx context.Context, name string) error
}

// remover removes one package (workflow.md § Remove, #630). Its steps are
// ordered so that a removal that stops anywhere is either undone or
// finished by running it again: the clone leaves the workspace first, to
// removing/<pkg>, and is deleted last, so removing/<pkg> exists for as
// long as anything may be left.
type remover struct {
	paths     *store.StorePaths
	repoPath  string // the clone's place in the workspace
	forge     repoDeleter
	reviews   domain.ReviewStore
	builds    domain.BuildStore
	artifacts domain.ArtifactStore
}

// removeResult is how a removal ended.
type removeResult struct {
	kept        bool     // the package is as it was; err says why
	err         error    // why the removal stopped before the local steps
	interrupted bool     // the request to Gitea was cut off: the repository may be gone
	notOnGitea  bool     // Gitea did not find the repository
	left        []string // what could not be deleted, and why; running it again finishes
	unknown     []string // what could not be looked up; `check` finds it
}

// complete reports whether everything was removed.
func (r removeResult) complete() bool {
	return r.err == nil && len(r.left) == 0 && len(r.unknown) == 0
}

// message is what the user is told.
func (r removeResult) message(name string) string {
	var b strings.Builder
	list := func(items []string) {
		for _, item := range items {
			fmt.Fprintf(&b, "  - %s\n", item)
		}
	}
	switch {
	case r.err != nil:
		what := "not finished"
		switch {
		case r.kept && r.interrupted:
			what = "nothing was removed on this machine"
		case r.kept:
			what = "nothing was removed"
		}
		fmt.Fprintf(&b, "remove %q: %s: %v\n", name, what, r.err)
		if r.interrupted {
			b.WriteString("The request may still have reached Gitea, so its repository may be gone. Run remove again to finish.\n")
			return b.String()
		}
		b.WriteString("Once this is fixed, run remove again.\n")
		return b.String()
	case len(r.left) > 0:
		fmt.Fprintf(&b, "remove %q: partly removed; the package is no longer curated.\nNot deleted:\n", name)
		list(r.left)
		b.WriteString("Once this is fixed, run remove again to finish.\n")
	default:
		fmt.Fprintf(&b, "Removed %q.\n", name)
	}
	if len(r.unknown) > 0 {
		b.WriteString("Something of it may be left, because these could not be read:\n")
		list(r.unknown)
		b.WriteString("Run check: it deletes build directories no record names, and reports records it cannot read.\n")
	}
	if r.notOnGitea {
		b.WriteString("Its Gitea repository was not found: already deleted, or not visible to the token.\n")
	}
	return b.String()
}

// remove runs the steps, recording each one's outcome in rec and each
// failure in the error log.
func (r remover) remove(ctx context.Context, pkg domain.PackageName, rec *removal) removeResult {
	removing, err := r.paths.RemovingDir(pkg)
	if err != nil {
		return removeResult{kept: true, err: err}
	}
	moved, err := r.moveAway(removing)
	if err != nil {
		errorlog.Error(ctx, "remove", "clone not moved", err)
		return removeResult{kept: true, err: err}
	}

	var res removeResult
	err = r.deleteRemote(ctx, pkg)
	switch {
	case errors.Is(err, git.ErrNoSuchRepository):
		res.notOnGitea = true
	case err != nil:
		errorlog.Error(ctx, "remove", "remote delete failed", err)
		rec.step(ctx, "remote", false)
		res.err = err
		res.interrupted = isInterrupted(err)
		if moved {
			if merr := os.Rename(removing, r.repoPath); merr != nil {
				errorlog.Error(ctx, "remove", "clone not moved back", merr)
				res.err = fmt.Errorf("%w; the clone could not be moved back: %w", err, merr)
			} else {
				res.kept = true
			}
		}
		return res
	}
	rec.step(ctx, "remote", true)

	r.deleteLocal(ctx, pkg, rec, &res)
	if len(res.left) > 0 {
		return res // removing/<pkg> stays: the removal has not finished
	}
	if err := os.RemoveAll(removing); err != nil {
		errorlog.Error(ctx, "remove", "clone delete failed", err)
		rec.step(ctx, "clone", false)
		res.left = append(res.left, fmt.Sprintf("the clone: %v", err))
		return res
	}
	rec.step(ctx, "clone", true)
	return res
}

// moveAway moves the clone to removing, and reports whether it did: a
// removal that did not finish has already moved it.
func (r remover) moveAway(removing string) (bool, error) {
	if _, err := os.Lstat(r.repoPath); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(removing), 0o750); err != nil {
		return false, err
	}
	// Both exist only when the directory was put back by hand; the older
	// one has nothing left to say.
	if err := os.RemoveAll(removing); err != nil {
		return false, err
	}
	if err := os.Rename(r.repoPath, removing); err != nil {
		return false, err
	}
	return true, nil
}

// deleteRemote deletes the Gitea repository, within git.GitTimeout.
func (r remover) deleteRemote(ctx context.Context, pkg domain.PackageName) error {
	ctx, cancel := git.GitTimeoutCtx(ctx)
	defer cancel()
	err := r.forge.DeleteRepository(ctx, string(pkg))
	if isInterrupted(err) {
		return fmt.Errorf("delete the Gitea repository: %w", git.Interrupted(ctx, err))
	}
	return err
}

// isInterrupted reports whether err is a request cut off by a timeout or a
// cancel, which may have reached Gitea all the same.
func isInterrupted(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// deleteLocal deletes the package's build directories and records. Each is
// tried whatever happened to the others, but the build records stay while a
// build directory they name does, so that running it again finds it.
func (r remover) deleteLocal(ctx context.Context, pkg domain.PackageName, rec *removal, res *removeResult) {
	failed := func(msg, what string, err error, kv ...any) {
		errorlog.Error(ctx, "remove", msg, err, kv...)
		res.left = append(res.left, fmt.Sprintf("%s: %v", what, err))
	}

	ids, err := packageBuildRefs(r.builds, pkg)
	if err != nil {
		errorlog.Error(ctx, "remove", "build directories not listed", err)
		trace.Log(ctx, "remove", "step", "builds", "status", "failed")
		res.unknown = append(res.unknown, fmt.Sprintf("its build directories: %v", err))
	}
	buildsLeft := false
	for _, id := range ids {
		if err := os.RemoveAll(r.paths.BuildArtifactsDir(id)); err != nil {
			buildsLeft = true
			failed("build directory delete failed", "a build directory", err, "build_id", string(id))
			trace.Log(ctx, "remove", "step", "builds", "build_id", string(id), "status", "failed")
			continue
		}
		rec.builds++
		trace.Log(ctx, "remove", "step", "builds", "build_id", string(id), "status", "deleted")
	}

	step := func(part, msg, what string, err error) {
		if err != nil {
			failed(msg, what, err)
		}
		rec.step(ctx, part, err == nil)
	}
	step("review", "review delete failed", "the review", r.reviews.Delete(pkg))
	if !buildsLeft {
		step("build", "build delete failed", "the build record", r.builds.Delete(pkg))
	}

	artifacts, err := r.artifacts.GetArtifactsByPackage(pkg)
	if err != nil {
		errorlog.Error(ctx, "remove", "artifact list failed", err)
		trace.Log(ctx, "remove", "step", "artifacts", "status", "failed")
		res.unknown = append(res.unknown, fmt.Sprintf("artifact records: %v", err))
	}
	for _, a := range artifacts {
		if err := r.artifacts.Delete(a.ID); err != nil {
			failed("artifact delete failed", "an artifact record", err, "id", string(a.ID))
			trace.Log(ctx, "remove", "step", "artifacts", "artifact_id", string(a.ID), "status", "failed")
			continue
		}
		rec.artifacts++
		trace.Log(ctx, "remove", "step", "artifacts", "artifact_id", string(a.ID), "status", "deleted")
	}

	if !buildsLeft {
		pkgDir, err := r.paths.PackageDir(pkg)
		if err == nil {
			err = os.RemoveAll(pkgDir)
		}
		step("store", "store metadata delete failed", "its records", err)
	}
}

// removalPending reports whether an earlier removal of pkg did not finish.
func removalPending(paths *store.StorePaths, pkg domain.PackageName) (bool, error) {
	dir, err := paths.RemovingDir(pkg)
	if err != nil {
		return false, err
	}
	switch _, err := os.Lstat(dir); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// checkRemovalFinished returns an error when an earlier removal of pkg did
// not finish: Import must not start from what it left.
func checkRemovalFinished(paths *store.StorePaths, pkg domain.PackageName) error {
	pending, err := removalPending(paths, pkg)
	if err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("an earlier remove did not finish. Run remove %s first", pkg)
	}
	return nil
}

// unfinishedRemovals returns the TUI's startup notice naming the packages
// whose removal did not finish, or "" if there are none (#630). Only the
// user finishes one: it deletes from Gitea.
func unfinishedRemovals(paths *store.StorePaths) string {
	ctx := trace.Start(context.Background(), "unfinished-removals")
	entries, err := os.ReadDir(paths.RemovingRoot())
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		errorlog.Error(ctx, "remove", "unfinished removals not listed", err)
		return fmt.Sprintf("Could not check for unfinished removals: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) == 0 {
		return ""
	}
	list := strings.Join(names, ", ")
	errorlog.Warn(ctx, "remove", "an earlier remove did not finish", nil, "packages", list)
	return "An earlier remove did not finish: run remove again for " + list
}

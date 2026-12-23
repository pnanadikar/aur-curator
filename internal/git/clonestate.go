package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// CloneState is what `check` needs to know about a package's clone (#631).
type CloneState struct {
	IsRepository bool
	HasUpstream  bool
	HasOrigin    bool
	HasMaster    bool
	Branch       string // checked out; "" for a detached HEAD

	// About the reviewed commit; both false when none was given.
	Merged bool // local master contains it
	Pushed bool // origin/master, as of the last push, contains it
}

// ReadCloneState reads the state of the clone at dir. reviewed is the
// package's reviewed commit, or "" without a review. It changes nothing
// and uses no network.
func ReadCloneState(ctx context.Context, runner Runner, dir, reviewed string) (CloneState, error) {
	var s CloneState
	// Without this, git would look for a repository in the parents of dir.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return s, err
	}
	s.IsRepository = true

	out, err := runner.Run(ctx, dir, "remote")
	if err != nil {
		return s, err
	}
	remotes := strings.Fields(out)
	s.HasUpstream, s.HasOrigin = slices.Contains(remotes, "upstream"), slices.Contains(remotes, "origin")

	out, err = runner.Run(ctx, dir, "branch", "--show-current")
	if err != nil {
		return s, err
	}
	s.Branch = strings.TrimSpace(out)

	const master, pushed = "refs/heads/master", "refs/remotes/origin/master"
	out, err = runner.Run(ctx, dir, "for-each-ref", "--format=%(refname)", master, pushed)
	if err != nil {
		return s, err
	}
	refs := strings.Fields(out)
	s.HasMaster = slices.Contains(refs, master)
	if reviewed == "" {
		return s, nil
	}
	if err := checkFullHash(reviewed); err != nil {
		return s, fmt.Errorf("reviewed commit: %w", err)
	}
	if s.HasMaster {
		if s.Merged, err = contains(ctx, runner, dir, master, reviewed); err != nil {
			return s, err
		}
	}
	if slices.Contains(refs, pushed) {
		if s.Pushed, err = contains(ctx, runner, dir, pushed, reviewed); err != nil {
			return s, err
		}
	}
	return s, nil
}

// contains reports whether ref contains commit. Only git's own "no" is
// (false, nil), as in IsMerged.
func contains(ctx context.Context, runner Runner, dir, ref, commit string) (bool, error) {
	_, err := runner.Run(ctx, dir, "merge-base", "--is-ancestor", commit, ref)
	switch {
	case err == nil:
		return true, nil
	case isExitCode(err, 1):
		return false, nil
	}
	return false, err
}

package git

import (
	"errors"
	"os/exec"
)

// CannotStart reports whether err says git itself could not be started:
// not found on PATH, or not executable. Unlike git exiting with an error,
// this fails every git call, not one repository's (#513).
func CannotStart(err error) bool {
	var execErr *exec.Error
	return errors.As(err, &execErr)
}

// NoSuchRemote reports whether err says a remote does not exist: `git
// remote get-url` exits 2 for that (git-remote(1)). It is a fact about
// the clone, unlike a clone git cannot read, which exits 128 (#404).
func NoSuchRemote(err error) bool {
	return isExitCode(err, 2)
}

// Sentinel errors returned by Import and Remove.
var (
	ErrCreateRepository  = errors.New("create repository")
	ErrPrepareWorkDir    = errors.New("prepare the working directory")
	ErrInitRepository    = errors.New("create local repository")
	ErrConfigureRemotes  = errors.New("configure remotes")
	ErrFetchUpstream     = errors.New("download AUR repository")
	ErrCreateMaster      = errors.New("create empty master")
	ErrMoveIntoPlace     = errors.New("move into place")
	ErrAlreadyImported   = errors.New("already imported")
	ErrImportCancelled   = errors.New("cancelled")
	ErrResolveRepository = errors.New("resolve repository path")
	ErrPackageNotFound   = errors.New("package not found on AUR")
	ErrDeleteRepository  = errors.New("delete repository")
	ErrListRepositories  = errors.New("list repositories")
	ErrNoSuchRepository  = errors.New("repository not found on Gitea")
)

package build

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pramod/aur-curator/internal/checksum"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/durable"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/trace"
)

// Engine coordinates building a package from a reviewed commit. It
// resolves the commit to build, clones it into a disposable workspace,
// delegates to a Builder, and persists the Build record (including
// artifacts) via a BuildStore.
type Engine struct {
	builder  Builder
	store    domain.BuildStore
	artStore domain.ArtifactStore
	git      git.Provider
	paths    *store.StorePaths
	// network holds the packages whose builds keep the network (#522).
	network map[domain.PackageName]bool

	// syncFile and syncDir make a successful build's package files durable
	// before any record names them (#558). (*os.File).Sync and
	// durable.SyncDir except in tests, which replace them to see the order
	// of the calls and to make one fail.
	syncFile func(*os.File) error
	syncDir  func(dir string) error
}

// EngineOption configures an Engine.
type EngineOption func(*Engine)

// WithBuildNetwork names the packages whose builds have the network in
// every run, not only while their sources are downloaded: the config's
// buildNetwork (#522).
func WithBuildNetwork(names []domain.PackageName) EngineOption {
	return func(e *Engine) {
		for _, n := range names {
			e.network[n] = true
		}
	}
}

// NewEngine constructs a Build Engine.
func NewEngine(
	builder Builder,
	buildStore domain.BuildStore,
	artStore domain.ArtifactStore,
	gitProvider git.Provider,
	paths *store.StorePaths,
	opts ...EngineOption,
) *Engine {
	e := &Engine{
		builder:  builder,
		store:    buildStore,
		artStore: artStore,
		git:      gitProvider,
		paths:    paths,
		network:  map[domain.PackageName]bool{},
		syncFile: (*os.File).Sync,
		syncDir:  durable.SyncDir,
	}
	for _, o := range opts {
		o(e)
	}
	return e
}

// Network reports whether pkg's builds have the network in every run
// (the config's buildNetwork, #522): the build's activity record says so
// (#609).
func (e *Engine) Network(pkg domain.PackageName) bool {
	return e.network[pkg]
}

// BuildStore returns the BuildStore used by this engine.
func (e *Engine) BuildStore() domain.BuildStore {
	return e.store
}

// ArtifactStore returns the ArtifactStore used by this engine.
func (e *Engine) ArtifactStore() domain.ArtifactStore {
	return e.artStore
}

// RunBuild builds the latest merged commit for pkgName.
func (e *Engine) RunBuild(ctx context.Context, pkgName domain.PackageName) (_ *domain.Build, err error) {
	ctx = trace.WithPackage(ctx, pkgName) // every record of the build names it (#605)
	// 1. Resolve the commit via LocalHeadCommit — local master HEAD is the
	// stable source of truth for "what was actually merged."
	// Wrap git-bound operations with a timeout to prevent indefinite
	// hangs on network issues (#215).  The timeout covers only git
	// operations (clone/fetch) — makepkg execution uses the caller's
	// ctx unmodified, per #211's cancel-only-no-timeout decision for
	// builds (legitimate builds can take longer than gitTimeout).
	gitCtx, gitCancel := git.GitTimeoutCtx(ctx)
	defer gitCancel()
	commit, err := e.git.LocalHeadCommit(gitCtx, pkgName)
	if err != nil {
		return nil, fmt.Errorf("localHeadCommit: %w", err)
	}

	// Read current build.json to capture last-success and last-failure
	// pointers before we overwrite it with this build's pending state.
	var oldSuccessID, oldFailureID domain.BuildID
	previous := e.previousRecord(ctx, pkgName)
	if previous != nil {
		oldSuccessID = previous.LastSuccessBuildID
		oldFailureID = previous.LastFailureBuildID
	}

	// The Build ID is assigned first: the workspace lives inside this
	// build's own directory (#307).
	build := &domain.Build{
		ID:                 domain.BuildID(generateUUID()),
		PackageName:        pkgName,
		Backend:            Backend,
		Status:             domain.BuildPending,
		StartTime:          time.Now(),
		ReviewedCommit:     commit,
		LastSuccessBuildID: oldSuccessID,
		LastFailureBuildID: oldFailureID,
	}

	// 2. Create the workspace inside the build's directory,
	// .aur-curator/builds/<id>/work, not in the system temp directory.
	// Whatever removes the build directory (the next failure's purge,
	// remove, check's orphan sweep) removes the workspace with it, so a
	// workspace left by a hard kill is cleaned up like a kept one (#307).
	buildDir := e.paths.BuildArtifactsDir(build.ID)
	workDir := e.paths.BuildWorkDir(build.ID)
	workspaceDir := filepath.Join(workDir, "src")
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		_ = os.RemoveAll(buildDir)
		return nil, fmt.Errorf("create build workspace: %w", err)
	}

	// 3. Clone at the resolved commit. Until the pending record is saved,
	// no record names this build, so a failure removes its whole
	// directory: there is nothing to inspect, and it would be an orphan.
	if err := e.git.CloneAt(gitCtx, pkgName, commit, workspaceDir); err != nil {
		_ = os.RemoveAll(buildDir)
		return nil, fmt.Errorf("cloneAt: %w", err)
	}

	// Create a persistent log path so the log survives workspace
	// cleanup.  The Builder writes directly to this location. It is
	// recorded from the first save so the Build Log tab can show a running
	// (or interrupted) build's output (#343).
	logPath := e.paths.BuildLogPath(build.ID)
	build.LogLocation = logPath

	// 4. Save a pending Build (so a UI reading BuildStore mid-build sees
	// something).
	if err := e.store.Save(pkgName, build); err != nil {
		_ = os.RemoveAll(buildDir)
		return nil, fmt.Errorf("save pending build: %w", err)
	}

	// Cleanup: remove the workspace on success or cancel. On any failure,
	// keep it for inspection and say where it is (#360): in the build log,
	// and on the failure's error record as "kept" (WorkspaceKeptError,
	// #607). It stays until the package's next failure purges this build's
	// directory (#307). success is set only once the build and all its
	// records are saved.
	success := false
	cancelled := false
	defer func() {
		if success || cancelled {
			_ = os.RemoveAll(workDir)
			return
		}
		e.noteKeptWorkspace(ctx, pkgName, workDir, logPath)
		if err != nil {
			err = &WorkspaceKeptError{Dir: workDir, Err: err}
		}
	}()

	// 5. Update to running.
	build.Status = domain.BuildRunning
	if err := e.store.Save(pkgName, build); err != nil {
		return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("save running build: %w", err))
	}
	trace.Log(ctx, "build", "state", "started", "buildID", string(build.ID), "log", logPath)

	// 6. Execute the build.
	result, err := e.builder.Build(ctx, workspaceDir, logPath, BuildOptions{Package: pkgName, Network: e.network[pkgName]})
	if err != nil {
		// 7a. On cancel: restore previous record, clean up, do NOT touch failure state.
		if errors.Is(err, context.Canceled) {
			cancelled = true
			if rerr := e.handleCancelled(ctx, pkgName, build, previous); rerr != nil {
				// The record still says running: a failure, which the lane
				// and the error log show, not a cancel (#632).
				return nil, rerr
			}
			return nil, fmt.Errorf("build cancelled: %w", err)
		}
		// 7b. On failure: mark failed, persist, purge old failure dir.
		return e.recordFailure(ctx, pkgName, build, logPath, result.LogLocation, oldFailureID, err)
	}

	// 7. On success: populate BuildSuccess, artifacts.
	now := time.Now()
	build.Status = domain.BuildSuccess
	build.EndTime = &now
	// Keep the start-time path unless the builder reports a different one.
	if result.LogLocation != "" {
		build.LogLocation = result.LogLocation
	}

	// Persist artifacts from the disposable workspace into the same
	// persistent directory already used for the build log so that the
	// files survive the deferred workspace cleanup.
	artifactPersistDir := e.paths.BuildArtifactsDir(build.ID)
	if err := os.MkdirAll(artifactPersistDir, 0o750); err != nil {
		return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("create artifact persist dir %s: %w", artifactPersistDir, err))
	}

	// Every package file is copied and synced, then its directory and
	// builds/ (whose entry for this build was made when it started), before
	// any record names them: the workspace, with makepkg's own copy, is
	// deleted once the records are saved (#558).
	persistedPaths := make([]string, 0, len(result.ArtifactPaths))
	for _, artifactPath := range result.ArtifactPaths {
		persistedPath, err := copyArtifactTo(artifactPath, artifactPersistDir, e.syncFile)
		if err != nil {
			return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("copy artifact %s: %w", artifactPath, err))
		}
		persistedPaths = append(persistedPaths, persistedPath)
	}
	for _, dir := range []string{artifactPersistDir, e.paths.BuildsDir()} {
		if err := e.syncDir(dir); err != nil {
			return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("sync %s: %w", dir, err))
		}
	}
	trace.Log(ctx, "build", "artifacts", "synced", "buildID", string(build.ID), "count", len(persistedPaths))

	var artifactIDs []domain.ArtifactID
	for _, persistedPath := range persistedPaths {
		artifact, err := extractArtifact(persistedPath)
		if err != nil {
			e.purgePartialArtifacts(ctx, pkgName, build.ID, artifactIDs)
			return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("extractArtifact(%s): %w", persistedPath, err))
		}
		artifact.BuildID = build.ID
		artifact.PackageName = pkgName
		artID := domain.ArtifactID(generateUUID())
		artifact.ID = artID
		if err := e.artStore.Save(artID, artifact); err != nil {
			e.purgePartialArtifacts(ctx, pkgName, build.ID, artifactIDs)
			return e.recordFailure(ctx, pkgName, build, logPath, "", oldFailureID, fmt.Errorf("save artifact: %w", err))
		}
		artifactIDs = append(artifactIDs, artID)
	}
	build.ArtifactIDs = artifactIDs

	// 9. Save final Build (success).
	build.LastSuccessBuildID = build.ID
	if err := e.store.Save(pkgName, build); err != nil {
		return e.failAfterArtifacts(ctx, pkgName, build, logPath, oldSuccessID, oldFailureID, artifactIDs, fmt.Errorf("save success build: %w", err))
	}

	// Persist the last-success record before purge.
	if err := e.store.SaveLastSuccess(pkgName, build); err != nil {
		return e.failAfterArtifacts(ctx, pkgName, build, logPath, oldSuccessID, oldFailureID, artifactIDs, fmt.Errorf("save last success: %w", err))
	}

	// The build and all its records are saved: from here on the
	// workspace is removed (#360). Purging old builds below is
	// best-effort and does not make this build a failure.
	success = true

	// Purge old artifact records and build directory.
	if err := e.purgeOldArtifacts(ctx, pkgName, build.ID); err != nil {
		errorlog.Error(ctx, "build", "old artifacts not purged", err)
		trace.Log(ctx, "purge", "status", "skipped", "reason", err.Error())
	} else {
		// Purge old success directory (best-effort) only if artifact purge succeeded.
		e.purgeBuildDir(ctx, pkgName, oldSuccessID, "new-success")
	}
	return build, nil
}

// previousRecord is the package's latest-attempt record before a build
// replaces it; nil when there is none. One that cannot be read does not
// stop the build: it is a warning, and the last success stands in for it,
// nil when that cannot be read either (#632).
func (e *Engine) previousRecord(ctx context.Context, pkg domain.PackageName) *domain.Build {
	latest, err := e.store.Get(pkg)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err == nil {
		return latest
	}
	lastSuccess, lsErr := e.store.GetLastSuccess(pkg)
	if lsErr != nil {
		err = errors.Join(err, lsErr)
	}
	errorlog.Warn(ctx, "build", "latest build record not read; building without it", err)
	return lastSuccess
}

// copyArtifactTo copies an artifact file from the disposable workspace
// into the persistent builds directory, syncs it with syncFile (#558) and
// returns the new path. It streams the file rather than holding the
// package in memory. The copy is created 0600 (#493).
func copyArtifactTo(src, dstDir string, syncFile func(*os.File) error) (string, error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("stat source: %w", err)
	}
	if srcInfo.IsDir() {
		return "", fmt.Errorf("source is a directory: %s", src)
	}

	in, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("read source %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()

	dst := filepath.Join(dstDir, srcInfo.Name())
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("write to %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		return "", errors.Join(fmt.Errorf("write to %s: %w", dst, err), out.Close())
	}
	if err := syncFile(out); err != nil {
		return "", errors.Join(fmt.Errorf("sync %s: %w", dst, err), out.Close())
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("close %s: %w", dst, err)
	}
	return dst, nil
}

// artifactExtensions lists the makepkg PKEXT suffixes that produce
// valid .pkg.tar.* packages. Must match the set used by findArtifacts
// in makepkg.go.
var artifactExtensions = []string{
	".pkg.tar.zst",
	".pkg.tar.xz",
	".pkg.tar.lz",
	".pkg.tar.bz2",
	".pkg.tar.gz",
	".pkg.tar.lzo",
}

// parseArtifactFilename extracts Version (pkgver-pkgrel) and Architecture
// from a makepkg artifact filename. The filename follows the pacman convention
// <pkgname>-<pkgver>-<pkgrel>-<arch>.pkg.tar.<ext>. Parsing is done from
// the right to handle hyphenated package names: the last three hyphen-delimited
// segments are arch, pkgrel, pkgver (one segment each), and everything before
// those is pkgname.
func parseArtifactFilename(filename string) (version, arch string, err error) {
	var ext string
	for _, e := range artifactExtensions {
		if strings.HasSuffix(filename, e) {
			ext = e
			break
		}
	}
	if ext == "" {
		return "", "", fmt.Errorf("unrecognized artifact extension in %q", filename)
	}

	name := strings.TrimSuffix(filename, ext)
	parts := strings.Split(name, "-")
	if len(parts) < 4 {
		return "", "", fmt.Errorf("filename %q has fewer than 4 hyphen-separated segments", filename)
	}

	arch = parts[len(parts)-1]
	pkgrel := parts[len(parts)-2]
	pkgver := parts[len(parts)-3]

	return pkgver + "-" + pkgrel, arch, nil
}

// extractArtifact creates a domain.Artifact from a built package file path.
// The path is expected to be in a persistent directory so the file survives
// after the disposable build workspace is cleaned up.
func extractArtifact(path string) (*domain.Artifact, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}

	filename := filepath.Base(path)
	version, arch, err := parseArtifactFilename(filename)
	if err != nil {
		return nil, fmt.Errorf("parse filename %q: %w", filename, err)
	}

	// A read failure fails the build: an artifact is never recorded
	// without a checksum, since check and Publish match files against it
	// (#378, #561).
	sum, err := checksum.File(path)
	if err != nil {
		return nil, fmt.Errorf("checksum: %w", err)
	}

	return &domain.Artifact{
		ID:           "",
		BuildID:      "",
		Filename:     filename,
		Version:      version,
		Architecture: arch,
		Checksum:     sum,
		Size:         info.Size(),
	}, nil
}

// generateUUID returns a v4 UUID string.
func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// purgeOldArtifacts deletes artifact records belonging to old builds,
// then returns nil if all deletes succeeded. It returns an error listing the
// first delete failure; the caller should log it and skip purging the
// corresponding build directory.
//
// The invariant: after a successful build for package P, every ArtifactStore
// record with PackageName == P has BuildID == <new build ID>.
func (e *Engine) purgeOldArtifacts(ctx context.Context, pkgName domain.PackageName, newBuildID domain.BuildID) error {
	arts, err := e.artStore.GetArtifactsByPackage(pkgName)
	if err != nil {
		return fmt.Errorf("list artifacts: %w", err)
	}

	var deleted int
	var firstErr error
	for _, a := range arts {
		if a.BuildID == newBuildID {
			continue
		}
		if err := e.artStore.Delete(a.ID); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("delete artifact %s: %w", a.ID, err)
			}
			errorlog.Error(ctx, "build", "old artifact not purged", err, "id", string(a.ID))
			trace.Log(ctx, "purge-old-artifact", "artifactID", string(a.ID), "oldBuildID", string(a.BuildID), "status", "failed", "error", err.Error())
			continue
		}
		deleted++
		trace.Log(ctx, "purge-old-artifact", "artifactID", string(a.ID), "oldBuildID", string(a.BuildID), "status", "deleted")
	}

	if firstErr != nil {
		return firstErr
	}

	trace.Log(ctx, "purge-old-artifacts", "deleted", deleted, "total", len(arts))
	return nil
}

// purgeBuildDir removes the persistent build directory for oldBuildID if it's
// non-empty. It's best-effort: a failure is a warning in the error log (#644),
// and check deletes the directory, which no record names. The caller must have already saved the new build record so the field pointer
// doesn't dangle if this fails partway.
func (e *Engine) purgeBuildDir(ctx context.Context, pkg domain.PackageName, oldBuildID domain.BuildID, reason string) {
	if oldBuildID == "" {
		return
	}

	dir := e.paths.BuildArtifactsDir(oldBuildID)
	if err := os.RemoveAll(dir); err != nil {
		trace.Log(ctx, "purge", "buildID", string(oldBuildID), "path", dir, "reason", reason, "status", "failed", "error", err.Error())
		errorlog.Warn(ctx, "build", "build directory not deleted", err, "build_id", string(oldBuildID))
		return
	}

	trace.Log(ctx, "purge", "buildID", string(oldBuildID), "path", dir, "reason", reason)
}

// recordFailure marks build failed, persists it with this build as the
// last failure, then purges the previous failure's directory. It returns
// build and cause, whether or not the failure was saved (saveFailure).
func (e *Engine) recordFailure(ctx context.Context, pkgName domain.PackageName,
	build *domain.Build, logPath string, logLocation string,
	oldFailureID domain.BuildID, cause error) (*domain.Build, error) {

	if logLocation == "" {
		logLocation = logPath
	}
	e.saveFailure(ctx, pkgName, build, logLocation, oldFailureID)

	// Not wrapped "build failed": the lane and the banner name the kind
	// (messages.md P4, #581).
	return build, cause
}

// saveFailure is markFailed for a build that ran, and reports whether the
// failure was saved. If not, the record keeps the status saved last, which
// the screens go on showing, so the error log says so; the build's own
// failure is a record of its own (#632).
func (e *Engine) saveFailure(ctx context.Context, pkgName domain.PackageName,
	build *domain.Build, logLocation string, oldFailureID domain.BuildID) bool {

	err := e.markFailed(ctx, pkgName, build, logLocation, oldFailureID)
	if err != nil {
		trace.Log(ctx, "record-failure", "buildID", string(build.ID), "status", "save_failed", "error", err.Error())
		errorlog.Error(ctx, "build", "build failure not recorded; its last saved status is still shown", err, "build_id", string(build.ID))
	}
	return err == nil
}

// failAfterArtifacts records a build as failed when it could not be fully
// saved after its artifacts were recorded (#360). It restores the previous
// last-success pointer (so the record never names this build as the last
// success), records the failure like any other, and then drops the
// artifact records this build saved. They stay when the failure could not
// be saved: the record on disk may say Success and name them, and a
// package's first build then counts as Built (#632). check removes any
// that no record names.
func (e *Engine) failAfterArtifacts(ctx context.Context, pkgName domain.PackageName,
	build *domain.Build, logPath string, oldSuccessID, oldFailureID domain.BuildID,
	artifactIDs []domain.ArtifactID, cause error) (*domain.Build, error) {

	build.ArtifactIDs = nil
	build.LastSuccessBuildID = oldSuccessID
	if e.saveFailure(ctx, pkgName, build, logPath, oldFailureID) {
		e.purgePartialArtifacts(ctx, pkgName, build.ID, artifactIDs)
	}
	return build, cause
}

// noteKeptWorkspace records where a failed build's workspace was kept, so
// it can be inspected (#360): one line appended to the build log, which
// the Build Log tab shows. The failure's error record names it too, as
// "kept" (WorkspaceKeptError, #607). Failing to append to the build log
// is traced. The workspace is inside the build's directory, so it stays
// until the package's next failed build purges that directory (#307).
func (e *Engine) noteKeptWorkspace(ctx context.Context, pkg domain.PackageName, dir, logPath string) {
	msg := "Build workspace kept for inspection: " + dir + " (removed by the next failed build)"
	if logPath != "" {
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, err = fmt.Fprintf(f, "\n==> %s\n", msg)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			trace.Log(ctx, "kept-workspace", "path", dir, "status", "log_append_failed", "error", err.Error())
		}
	}
}

// WorkspaceKeptError is a failed build whose workspace was kept for
// inspection (#360): its text and its chain are Err's, and the record
// that logs it names the workspace as "kept" (errorlog.Fielder, #607).
type WorkspaceKeptError struct {
	Dir string
	Err error
}

// Error is Err's text: the kept workspace is a field, not the failure.
func (e *WorkspaceKeptError) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e *WorkspaceKeptError) Unwrap() error { return e.Err }

// LogFields is the kept workspace, as "kept".
func (e *WorkspaceKeptError) LogFields() []any { return []any{"kept", e.Dir} }

// markFailed marks build failed and persists it as the package's latest
// attempt and last failure, then purges the previous failure's directory.
// Shared by recordFailure and RecoverInterrupted (#311).
//
// The previous failure's directory is purged only after the save
// succeeded: if the save fails, the record on disk still points at it
// (purgeBuildDir's contract), so it must not be deleted.
func (e *Engine) markFailed(ctx context.Context, pkgName domain.PackageName,
	build *domain.Build, logLocation string, oldFailureID domain.BuildID) error {

	now := time.Now()
	build.Status = domain.BuildFailed
	build.EndTime = &now
	build.LogLocation = logLocation
	build.LastFailureBuildID = build.ID

	if err := e.store.Save(pkgName, build); err != nil {
		return err
	}
	if oldFailureID != build.ID {
		e.purgeBuildDir(ctx, pkgName, oldFailureID, "new-failure")
	}
	return nil
}

// purgePartialArtifacts deletes artifact records saved during a build that
// subsequently failed. It is best-effort: a failure is a warning in the error
// log (#644), so it does not mask the real error, and check deletes the
// record.
func (e *Engine) purgePartialArtifacts(ctx context.Context, pkgName domain.PackageName, buildID domain.BuildID, ids []domain.ArtifactID) {
	for _, id := range ids {
		if err := e.artStore.Delete(id); err != nil {
			trace.Log(ctx, "purge-partial-artifact", "buildID", string(buildID), "artifactID", string(id), "status", "failed", "error", err.Error())
			errorlog.Warn(ctx, "build", "failed build's artifact record not deleted", err, "build_id", string(buildID), "id", string(id))
		}
	}
}

// CancelRecordError is a cancelled build whose record could not be put
// back as it was before the build (#632). It does not wrap the cancel, so
// it counts as a failure.
type CancelRecordError struct {
	Failed string // what the record was not: "restored", or "removed" on a first build
	Err    error  // the store's error
}

// row is the failure without its reason.
func (e *CancelRecordError) row() string {
	return "cancelled, but its record was not " + e.Failed + ": "
}

// Error is the row and the store's whole error, for the error log.
func (e *CancelRecordError) Error() string { return e.row() + e.Err.Error() }

// Reason is what the lane and the banner show (widgets.FailureReason):
// the store's error without its long file path, which would push the
// reason off the row.
func (e *CancelRecordError) Reason() []string {
	return []string{e.row() + errorlog.Cause(e.Err)}
}

// Unwrap returns the store's error.
func (e *CancelRecordError) Unwrap() error { return e.Err }

// handleCancelled restores the previous build record (or deletes it if there
// was none), removes the cancelled build's persistent directory, and
// explicitly avoids touching LastFailureBuildID or a previous failure
// directory.
//
// It returns the error when the record could not be restored or deleted
// (#632). The record on disk then still names the cancelled build, so its
// directory is kept (purgeBuildDir's contract); the next TUI start marks
// the build failed (RecoverInterrupted).
func (e *Engine) handleCancelled(ctx context.Context, pkg domain.PackageName, build *domain.Build, previous *domain.Build) error {
	// Use a detached context for cleanup I/O so a cancelled parent context
	// does not abort filesystem operations.
	cleanupCtx := context.Background()
	if ctx != nil {
		cleanupCtx = context.WithoutCancel(ctx)
	}

	// Cancelled builds never overwrite failure pointers or failure dirs.
	// Restore what was there before (or delete the stale build.json entirely
	// if this was the first build attempt).
	if previous != nil {
		if err := e.store.Save(pkg, previous); err != nil {
			trace.Log(cleanupCtx, "cancel-restore", "status", "failed", "error", err.Error())
			return &CancelRecordError{Failed: "restored", Err: err}
		}
		trace.Log(cleanupCtx, "cancel-restore", "status", "restored")
	} else {
		if err := e.store.Delete(pkg); err != nil {
			trace.Log(cleanupCtx, "cancel-delete", "status", "failed", "error", err.Error())
			return &CancelRecordError{Failed: "removed", Err: err}
		}
		trace.Log(cleanupCtx, "cancel-delete", "status", "deleted")
	}

	// Remove this cancelled build's whole directory: log, artifacts and
	// workspace (#307). RunBuild's deferred workspace removal is then a
	// no-op.
	e.purgeBuildDir(cleanupCtx, pkg, build.ID, "cancelled")
	return nil
}

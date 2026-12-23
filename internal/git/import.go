package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/trace"
)

// importStep is one git subcommand run during Import. Grouping name,
// dir, args, and failure sentinel together (rather than parallel slices
// indexed by position) removes the risk of the two drifting out of sync.
type importStep struct {
	name string
	dir  string
	args []string
	err  error
}

// importCleanup records what a failed Import has left behind, so the
// failure message can say what to clean up before retrying (#401,
// workflow.md § Partial Import Failure).
type importCleanup struct {
	giteaRepo  string // clone URL of the Gitea repository created; "" if none
	giteaMaybe string // name of the Gitea repository whose creation was interrupted; "" if none
	workDir    string // working directory that could not be removed; "" if none
}

// guidance returns what to clean up before retrying, or "" if nothing
// was left behind.
func (c importCleanup) guidance() string {
	var parts []string
	switch {
	case c.giteaRepo != "":
		parts = append(parts, "delete the Gitea repository "+c.giteaRepo)
	case c.giteaMaybe != "":
		parts = append(parts, fmt.Sprintf("delete the Gitea repository %q if it was created (the request was interrupted)", c.giteaMaybe))
	}
	if c.workDir != "" {
		parts = append(parts, "remove the directory "+c.workDir)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Before retrying, " + strings.Join(parts, " and ") + "."
}

// Import creates and initializes a managed repository for an AUR package.
//
// Wherever it stops, nothing unreviewed counts as merged and no
// half-imported package is listed (#629): local master never holds
// upstream content, and the repository is built in a directory the catalog
// does not look at, and moved into place last. The Gitea repository, which
// Import does not delete again, is created after the download, the step
// most likely to fail.
func (p *provider) Import(ctx context.Context, packageName domain.PackageName) error {
	// Wrap all operations with a timeout to prevent indefinite hangs
	// on network issues (#215).  Import covers a heavier sequence
	// (full upstream download, HTTP round-trips, sequential git setup),
	// so it uses ImportTimeout (2m) rather than the shared GitTimeout
	// (60s) to avoid false timeouts during normal operation.
	importStart := time.Now()
	ctx, cancel := ImportTimeoutCtx(ctx)
	defer cancel()

	if _, ok := trace.IDFromContext(ctx); !ok {
		ctx = trace.Start(ctx, "import") // the caller's, when it has one (#605)
	}
	ctx = trace.WithPackage(ctx, packageName)

	var completed []string
	var cleanup importCleanup
	workDir := "" // set once Import may have created it

	// fail reports a failed step: the working directory removed, the step
	// line on stdout, an error log entry, and the returned error — a
	// timeout or cancel error if that caused it, otherwise importFailure
	// with sentinel, or err itself when there is none. Every failure path
	// goes through here, so none skips the log (#401). A cancel is the
	// user's own, so it is logged only when something is left behind.
	fail := func(step string, sentinel, err error) error {
		if workDir != "" {
			if rerr := os.RemoveAll(workDir); rerr != nil {
				cleanup.workDir = workDir
				trace.Log(ctx, "import", "phase", "cleanup", "status", "failed", "path", workDir, "error", rerr.Error())
			}
		}
		if isDeadlineExceeded(err) {
			_, _ = fmt.Fprintf(os.Stdout, "%s ... timed out\n", step)
			elapsed := time.Since(importStart)
			p.logFailure(ctx, packageName, completed, cleanup, stepTimedOut(step, elapsed, err))
			return importTimedOut(string(packageName), completed, elapsed, cleanup)
		}
		if errors.Is(err, context.Canceled) {
			_, _ = fmt.Fprintf(os.Stdout, "%s ... cancelled\n", step)
			if cleanup.guidance() != "" {
				p.logFailure(ctx, packageName, completed, cleanup, err)
			}
			return importCancelled(string(packageName), cleanup)
		}
		p.logFailure(ctx, packageName, completed, cleanup, err)
		_, _ = fmt.Fprintf(os.Stdout, "%s ... failed\n", step)
		if sentinel == nil {
			return err
		}
		return importFailure(string(packageName), sentinel, err, completed, cleanup)
	}

	// run performs git steps in order, reporting each.
	run := func(steps ...importStep) error {
		for _, s := range steps {
			trace.Log(ctx, "handoff", "to", s.name, "from", "import", "via", "git")
			if _, err := p.runner.Run(ctx, s.dir, s.args...); err != nil {
				return fail(s.name, s.err, err)
			}
			_, _ = fmt.Fprintf(os.Stdout, "%s ... done\n", s.name)
			completed = append(completed, s.name)
		}
		return nil
	}

	verifyStep := fmt.Sprintf("verify %q exists on AUR", packageName)
	if err := p.checkAURPackageExists(ctx, packageName); err != nil {
		// checkAURPackageExists already names the package and the cause.
		return fail(verifyStep, nil, err)
	}
	_, _ = fmt.Fprintf(os.Stdout, "%s ... done\n", verifyStep)
	trace.Log(ctx, "handoff", "to", "catalog", "from", "aur", "via", "checkAURPackageExists")

	repo, err := p.repoPath(ctx, packageName)
	if err != nil {
		return fail("resolve repository path", ErrResolveRepository, err)
	}
	if err := checkNotImported(packageName, repo); err != nil {
		return fail("check the package is not imported yet", nil, err)
	}

	paths := store.NewStorePaths(filepath.Dir(repo))
	work, err := paths.ImportingDir(packageName)
	if err != nil {
		return fail("prepare the working directory", ErrPrepareWorkDir, err)
	}
	if err := p.prepareWorkDir(ctx, work); err != nil {
		return fail("prepare the working directory", ErrPrepareWorkDir, err)
	}
	workDir = work

	if err := run(
		importStep{
			// The AUR's object format, whatever the user's git defaults to.
			name: "create local repository",
			dir:  filepath.Dir(work),
			args: []string{"init", "--object-format=sha1", "-b", "master", work},
			err:  ErrInitRepository,
		},
		importStep{
			name: "add upstream remote",
			dir:  work,
			args: []string{"remote", "add", "upstream", AURCloneURL(packageName)},
			err:  ErrConfigureRemotes,
		},
		importStep{
			name: "download AUR repository",
			dir:  work,
			args: []string{"fetch", "upstream"},
			err:  ErrFetchUpstream,
		},
		importStep{
			name: "commit empty master",
			dir:  work,
			args: []string{"commit", "--allow-empty", "-m", "Initial managed branch"},
			err:  ErrCreateMaster,
		},
	); err != nil {
		return err
	}

	cloneURL, err := p.forge.CreateRepository(ctx, string(packageName))
	if err != nil {
		if isDeadlineExceeded(err) || errors.Is(err, context.Canceled) {
			cleanup.giteaMaybe = string(packageName)
		}
		return fail("create Gitea repository", ErrCreateRepository, err)
	}
	_, _ = fmt.Fprintf(os.Stdout, "create Gitea repository ... done\n")
	completed = append(completed, "create Gitea repository")
	cleanup.giteaRepo = cloneURL

	if err := run(importStep{
		name: "add origin remote",
		dir:  work,
		args: []string{"remote", "add", "origin", cloneURL},
		err:  ErrConfigureRemotes,
	}); err != nil {
		return err
	}

	// From here on the package is curated.
	if err := os.Rename(work, repo); err != nil {
		return fail("move into place", ErrMoveIntoPlace, err)
	}
	_, _ = fmt.Fprintf(os.Stdout, "move into place ... done\n")

	trace.Log(ctx, "handoff", "to", "complete", "from", "rename", "via", "Import", "path", repo)
	return nil
}

// checkNotImported returns an error when repo, the package's directory,
// already exists.
func checkNotImported(packageName domain.PackageName, repo string) error {
	_, err := os.Lstat(repo)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("import %q: %w", packageName, err)
	default:
		return fmt.Errorf("import %q: %w: %s exists. To import it again, run remove first", packageName, ErrAlreadyImported, repo)
	}
}

// prepareWorkDir makes work's parent directory and removes work itself,
// which only an Import that was killed leaves behind. The caller holds the
// workspace lock, so no other Import is using it.
func (p *provider) prepareWorkDir(ctx context.Context, work string) error {
	if err := os.MkdirAll(filepath.Dir(work), 0o750); err != nil {
		return err
	}
	if _, err := os.Lstat(work); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(os.Stdout, "remove what an unfinished import left ... done\n")
	errorlog.Warn(ctx, "import", "removed a directory left by an earlier import that did not finish", nil, "path", work)
	return nil
}

// stepTimedOut is the error log cause for an Import step that timed
// out. An error the git runner already labelled ("git [clone …]: timed
// out after 2m0s", #417) is kept as it is, so the line says it timed out
// once; any other is labelled with the time Import had been running.
func stepTimedOut(step string, elapsed time.Duration, err error) error {
	var ie *InterruptedError
	if errors.As(err, &ie) {
		return fmt.Errorf("%s: %w", step, err)
	}
	return fmt.Errorf("%s timed out after %v: %w", step, elapsed.Round(time.Millisecond), err)
}

// isDeadlineExceeded reports whether err is a context deadline exceeded error.
func isDeadlineExceeded(err error) bool {
	return err != nil && errors.Is(err, context.DeadlineExceeded)
}

// importTimedOut returns a timeout-distinguishing error that clearly
// identifies the failure as a deadline exceeded rather than a generic
// git error. The completed-steps line is included so the user knows
// which steps ran before the timeout, followed by the same cleanup
// guidance as importFailure (#401).
func importTimedOut(packageName string, completed []string, elapsed time.Duration, cleanup importCleanup) error {
	msg := fmt.Sprintf("import %q: timed out after %v (completed: %s)",
		packageName, elapsed.Round(time.Millisecond), strings.Join(completed, ", "))
	if g := cleanup.guidance(); g != "" {
		msg += "\n\n" + g
	}
	return errors.New(msg)
}

// importCancelled is the error of an Import the user stopped, with what to
// clean up, if anything (#629).
func importCancelled(packageName string, cleanup importCleanup) error {
	g := cleanup.guidance()
	if g == "" {
		g = "Nothing was left behind."
	}
	return fmt.Errorf("import %q: %w\n\n%s", packageName, ErrImportCancelled, g)
}

// importFailure builds a consistent Import failure message: the failing
// package, the sentinel and underlying cause (both wrapped so
// errors.Is still works against either), which steps completed before
// the failure, and what to clean up before retrying (importCleanup).
// When nothing has completed yet,
// neither the completed-steps line nor any guidance is included, since
// there's nothing to clean up.
func importFailure(packageName string, sentinel, cause error, completed []string, cleanup importCleanup) error {
	if len(completed) == 0 {
		return fmt.Errorf("import %q: %w", packageName, cause)
	}
	err := fmt.Errorf("import %q: %w: %w\n\nCompleted steps: %s",
		packageName, sentinel, cause, strings.Join(completed, ", "))
	if g := cleanup.guidance(); g != "" {
		err = fmt.Errorf("%w\n\n%s", err, g)
	}
	return err
}

// logFailure appends a human-readable error entry to the workspace error log
// whenever an Import step fails or times out. It logs the package name,
// the cause, which steps completed before failure, and the cleanup
// guidance — matching the information in the returned error.
func (p *provider) logFailure(ctx context.Context, packageName domain.PackageName, completed []string, cleanup importCleanup, cause error) {
	var kv []any
	if len(completed) > 0 {
		kv = append(kv, "completed", strings.Join(completed, ", "))
	}
	if g := cleanup.guidance(); g != "" {
		kv = append(kv, "cleanup", g)
	}
	errorlog.Error(ctx, "import", "import failed", cause, kv...) // #607
}

// aurPackageResponse is the AUR RPC v5 "info" response shape for a single
// package name lookup (the names query parameter).
type aurPackageResponse struct {
	ResultCount int    `json:"resultcount"`
	Type        string `json:"type"`
}

// checkAURPackageExists queries the AUR RPC API to confirm that the given
// package name corresponds to an actual package on the AUR.  It returns
// ErrPackageNotFound when the package is not present and a distinct wrapped
// error when the RPC call itself fails (network, malformed response, etc.).
func (p *provider) checkAURPackageExists(ctx context.Context, packageName domain.PackageName) error {
	url := fmt.Sprintf("https://aur.archlinux.org/rpc/?v=5&type=info&arg=%s", packageName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("import %q: could not verify package exists on AUR: %w", packageName, err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("import %q: could not verify package exists on AUR: %w", packageName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("import %q: could not verify package exists on AUR: %w", packageName, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("import %q: could not verify package exists on AUR: HTTP %d", packageName, resp.StatusCode)
	}

	var result aurPackageResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("import %q: could not verify package exists on AUR: %w", packageName, err)
	}
	if result.ResultCount == 0 {
		return fmt.Errorf("import %q: package not found on AUR — check the package name and try again: %w", packageName, ErrPackageNotFound)
	}
	return nil
}

// AURCloneURL is the AUR git URL Import downloads pkg from: the import's
// activity record names it as its source (#609).
func AURCloneURL(pkg domain.PackageName) string {
	return fmt.Sprintf("https://aur.archlinux.org/%s.git", pkg)
}

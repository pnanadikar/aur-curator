// Command aur-curator curates AUR packages through a review-gated
// lifecycle: Import or Fetch, Review, Approve or Reject, Merge, Build,
// Confirm, Publish into a local pacman repository. Nothing merges, builds
// or publishes without an explicit action by the user, and it never
// installs anything: pacman does.
//
// With only a config file it starts the TUI (internal/ui); the commands
// import, remove, check, update and outdated run without it (cli.go
// lists them, README § Usage describes them).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/catalog"
	"github.com/pramod/aur-curator/internal/config"
	"github.com/pramod/aur-curator/internal/debug"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/help"
	"github.com/pramod/aur-curator/internal/instancelock"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/sandbox"
	"github.com/pramod/aur-curator/internal/store"
	jsonstore "github.com/pramod/aur-curator/internal/store/json"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui"
	"github.com/pramod/aur-curator/internal/version"
)

const traceLogName = ".aur-curator" + string(filepath.Separator) + "trace.log"

func main() {
	// The sandbox helper (#496): bwrap starts this binary inside the
	// sandbox with a hidden first argument. Dispatched before help,
	// flags and config, none of which exist inside.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case sandbox.ExecArg:
			err := sandbox.Exec(os.Args[2:])
			fmt.Fprintf(os.Stderr, "aur-curator %s: %v\n", sandbox.ExecArg, err)
			os.Exit(127)
		case sandbox.ProbeArg:
			os.Exit(sandbox.Probe(os.Args[2:], os.Stdout))
		}
	}

	inv, err := parseArgs(os.Args[1:])
	switch {
	case inv.help == helpShort:
		fmt.Print(synopsis())
		os.Exit(0)
	case inv.help == helpFull:
		rendered, err := help.Render(80, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Print(rendered)
		os.Exit(0)
	case inv.version:
		fmt.Println(version.Version)
		os.Exit(0)
	case err != nil:
		// Before the config is read, so a bad config cannot hide a
		// mistyped command or flag (#511).
		printUsageError(os.Stderr, err)
		os.Exit(2)
	}

	if inv.debugLog != "" {
		// Like --trace: a log that cannot be written is said, not skipped (#518).
		f, err := os.OpenFile(inv.debugLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintf(os.Stderr, "debug-log: cannot open %s: %v\n", inv.debugLog, err)
			os.Exit(1)
		}
		debug.Set(f)
	} else if os.Getenv("AUR_CURATOR_DEBUG") != "" {
		debug.Set(os.Stderr)
	}

	configPath := inv.configPath
	// Absolute, so the build sandbox can hide it wherever it is (#496).
	if abs, err := filepath.Abs(configPath); err == nil {
		configPath = abs
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	// Wire trace sink after config so we can resolve .aur-curator/
	// inside the workspace directory.
	tracePath := inv.trace
	if tracePath == "" && os.Getenv("AUR_CURATOR_TRACE") != "" {
		tracePath = filepath.Join(cfg.RootPath, traceLogName)
	}
	if tracePath != "" {
		if f, err := os.OpenFile(tracePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			trace.SetSink(f)
		} else {
			fmt.Fprintf(os.Stderr, "trace: cannot open %s: %v\n", tracePath, err)
			os.Exit(1)
		}
	}

	pkgCatalog := catalog.NewFilesystemCatalog(cfg.RootPath)
	forge := git.NewGiteaForge(cfg.GiteaBaseURL, cfg.GiteaOrg, cfg.GiteaToken.Value(), config.GiteaTokenSource(configPath))
	provider := git.New(pkgCatalog, git.ExecRunner{}, forge, cfg.RootPath)

	if inv.cmd == nil {
		runTUI(cfg, configPath, pkgCatalog, provider)
		return
	}
	inv.cmd.run(cliEnv{
		cfg:        cfg,
		configPath: configPath,
		catalog:    pkgCatalog,
		provider:   provider,
		forge:      forge,
		arg:        inv.arg,
	})
}

// runImport performs a one-shot Import and exits — no TUI. After
// the git import succeeds it eagerly creates a Review record via
// EnsureReview so the package lands at Review Pending immediately
// rather than sitting at Not Reviewed until the Review screen is opened.
func runImport(
	cfg domain.WorkspaceConfig,
	configPath string,
	pkgCatalog catalog.PackageCatalog,
	provider git.Provider,
	name string,
) {
	release := acquireWorkspaceLock(cfg, "aur-curator import")
	defer func() { _ = release() }()

	// No deadline on the command as a whole: Import runs under its own
	// git.ImportTimeout, and each later step under git.GitTimeout, so a
	// timeout names the step that hung and its limit (#417).
	ctx := context.Background()

	if err := provider.Import(ctx, domain.PackageName(name)); err != nil {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "import", name, "status", "failed", "error", err.Error())
		// Import's errors already start with `import "<pkg>":` (#401).
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	d := deps.NewDependencies(cfg, configPath, provider, pkgCatalog)

	reviewCtx, cancelReview := git.GitTimeoutCtx(ctx)
	rv, err := d.Reviews.EnsureReview(reviewCtx, domain.PackageName(name))
	cancelReview()
	if err != nil {
		// The package is imported; only its first review is missing, and
		// the TUI creates it the next time it starts (#547); Fetch does
		// too. Nothing needs cleaning up (#401).
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "import", name, "status", "success", "review", "failed", "error", err.Error())
		_ = errorlog.Log(ctx, cfg.RootPath, "import", fmt.Sprintf("import %q succeeded but creating its review failed: %v", name, err))
		fmt.Fprintf(os.Stderr, "Imported %q, but creating its review failed: %v\nThe review is created the next time the aur-curator TUI starts, or by a Fetch; nothing needs cleaning up.\n", name, err)
		os.Exit(1)
	}

	autoAnalyzeMsg := ""
	if cfg.AutoAnalyzeAfterImport {
		analyzeCtx, cancelAnalyze := git.GitTimeoutCtx(ctx)
		defer cancelAnalyze()
		if analysis, err := d.Reviews.RunAnalyzers(analyzeCtx, domain.PackageName(name), rv.ID); err != nil {
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "import", name, "status", "success", "auto_analyze", "failed", "error", err.Error())
			autoAnalyzeMsg = fmt.Sprintf(" Analysis failed: %v.", err)
		} else {
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "import", name, "status", "success", "auto_analyze", "complete", "findings", fmt.Sprintf("%d", len(analysis.Findings)))
			autoAnalyzeMsg = fmt.Sprintf(" Analysis complete (%d findings).", len(analysis.Findings))
		}
	}

	_ = aurlog.Log(ctx, cfg.ActivityLogPath, "import", name, "status", "success")

	fmt.Printf("Imported %q. Review Pending.%s\n", name, autoAnalyzeMsg)
}

// workspaceLockPath is the single-instance lock shared by the TUI and the
// CLI commands that change the workspace (#311, #334).
func workspaceLockPath(cfg domain.WorkspaceConfig) string {
	return filepath.Join(cfg.RootPath, ".aur-curator", "workspace.lock")
}

// acquireWorkspaceLock takes the workspace lock or exits with a message
// naming cmd. The lock is released by the kernel when the process exits,
// including through os.Exit, so callers need not release it on error paths.
func acquireWorkspaceLock(cfg domain.WorkspaceConfig, cmd string) func() error {
	release, err := instancelock.Acquire(workspaceLockPath(cfg))
	if err != nil {
		if errors.Is(err, instancelock.ErrHeld) {
			fmt.Fprintf(os.Stderr, "%s: %v — quit it first\n", cmd, err)
		} else {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		}
		os.Exit(1)
	}
	return release
}

func runTUI(cfg domain.WorkspaceConfig, configPath string, pkgCatalog catalog.PackageCatalog, provider git.Provider) {
	// One TUI per workspace (#311): startup recovery of interrupted builds
	// is only safe when no other instance can be building.
	release := acquireWorkspaceLock(cfg, "aur-curator")
	defer func() { _ = release() }()

	d := deps.NewDependencies(cfg, configPath, provider, pkgCatalog)

	// Lock held, nothing started yet: builds left Pending/Running by an
	// earlier run cannot be live (#311), and no Fetch can be saving a
	// review while missing ones are created (#547).
	recovered := ""
	if d.BuildEngine != nil {
		recovered = recoverInterruptedBuilds(cfg, pkgCatalog, d.BuildEngine)
	}
	created := createMissingReviews(cfg, pkgCatalog, d.Reviews)

	app := ui.NewApp(d).WithStartupNotice(joinNotices(recovered, created))
	if _, err := tea.NewProgram(app, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "run app: %v\n", err)
		os.Exit(1)
	}
}

// interruptedBuildRecoverer is the part of build.Engine startup recovery uses.
type interruptedBuildRecoverer interface {
	RecoverInterrupted(ctx context.Context, pkgs []domain.PackageName) ([]domain.PackageName, error)
}

// recoverInterruptedBuilds marks builds left Pending/Running by an earlier
// run as failed (#311), logs each one to the activity log, and returns a
// one-line notice for the UI ("" if there was nothing to report). Must be
// called with the TUI instance lock held, before the program starts.
func recoverInterruptedBuilds(cfg domain.WorkspaceConfig, pkgCatalog catalog.PackageCatalog, engine interruptedBuildRecoverer) string {
	ctx := trace.Start(context.Background(), "recover-interrupted")
	// Rejected names have no builds to recover; the Dashboard reports them
	// when it loads, in the same start-up (#504).
	pkgs, _, err := pkgCatalog.Packages(ctx)
	if err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "recover", fmt.Sprintf("list packages: %v", err))
		return fmt.Sprintf("Could not check for interrupted builds: %v", err)
	}

	recovered, err := engine.RecoverInterrupted(ctx, pkgs)
	names := make([]string, len(recovered))
	for i, pkg := range recovered {
		names[i] = string(pkg)
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "build", string(pkg), "status", "interrupted")
	}

	var parts []string
	if len(recovered) > 0 {
		parts = append(parts, fmt.Sprintf("Recovered %d interrupted build(s), marked failed: %s", len(recovered), strings.Join(names, ", ")))
	}
	if err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "recover", err.Error())
		parts = append(parts, fmt.Sprintf("could not recover some interrupted builds: %v", err))
	}
	notice := strings.Join(parts, "; ")
	trace.Log(ctx, "recover-interrupted", "packages", len(pkgs), "recovered", len(recovered), "notice", notice)
	return notice
}

func runRemove(
	cfg domain.WorkspaceConfig,
	configPath string,
	pkgCatalog catalog.PackageCatalog,
	provider git.Provider,
	forge git.Forge,
	name string,
) {
	release := acquireWorkspaceLock(cfg, "aur-curator remove")
	defer func() { _ = release() }()

	ctx := context.Background()
	ctx = trace.Start(ctx, "remove")

	pkgName := domain.PackageName(name)
	paths := store.NewStorePaths(cfg.RootPath)

	// Step 1: Pre-flight existence check
	repoPath, err := pkgCatalog.RepositoryPath(pkgName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "remove %q: catalog: %v\n", name, err)
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("pre-flight catalog lookup failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "failed", "error", err.Error())
		os.Exit(1)
	}
	// parseArgs has already checked the name (#504); this cannot fail for
	// a name RepositoryPath accepted, but is not assumed.
	pkgDir, err := paths.PackageDir(pkgName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "remove %q: %v\n", name, err)
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("store path: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "failed", "error", err.Error())
		os.Exit(1)
	}
	if _, err := os.Stat(repoPath); err != nil {
		fmt.Fprintf(os.Stderr, "remove %q: package not found at %q\n", name, repoPath)
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("package directory not found: %s", repoPath))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "not_found", "path", repoPath)
		os.Exit(1)
	}

	// Step 2: Confirmation prompt
	builds := deps.NewDependencies(cfg, configPath, provider, pkgCatalog)

	// aur-curator never uninstalls (workflow.md § Remove Mechanics, #351):
	// it only checks whether the package is installed and, if so, tells the
	// user how to remove it. pacman -Q needs no root.
	installedVersion, installedErr := pacmanInstalledVersion(ctx, name)

	fmt.Printf("This will delete:\n")
	fmt.Printf("  - Package directory: %s\n", repoPath)
	fmt.Printf("  - Store metadata: %s\n", pkgDir)
	fmt.Printf("  - Build binaries in: %s\n", paths.BuildsDir())
	fmt.Printf("  - Gitea repository: %s/%s\n", cfg.GiteaOrg, name)

	fmt.Printf("It will not uninstall the package.\n")
	switch {
	case installedErr != nil:
		fmt.Printf("  Could not check whether %s is installed: %v\n", name, installedErr)
	case installedVersion != "":
		fmt.Printf("  Installed: %s — stays installed\n", installedVersion)
	}

	reader := bufio.NewReader(os.Stdin)
	fmt.Printf("Continue? [y/N]: ")
	answer, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(answer)), "y") {
		fmt.Printf("Cancelled.\n")
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "cancelled", "reason", "user_abort")
		os.Exit(0)
	}

	// Step 3: record whether the package is installed (never uninstalled).
	switch {
	case installedErr != nil:
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("remove %s: installed check failed: %v", name, installedErr))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "installed", "unknown", "error", installedErr.Error())
	case installedVersion != "":
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "installed", "yes", "version", installedVersion)
	default:
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "installed", "no")
	}

	// Step 4: Gitea remote deletion (best-effort)
	remoteErr := forge.DeleteRepository(ctx, name)
	if remoteErr != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("remote delete failed: %v", remoteErr))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "remote_delete", "failed", "error", remoteErr.Error())
	} else {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "remote_delete", "success")
	}

	// Step 5: Build binary cleanup
	ids, err := packageBuildRefs(builds.BuildDB, pkgName)
	if err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("build dirs unknown: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "build_binaries_delete", "failed", "error", err.Error())
	} else {
		for _, id := range ids {
			if err := os.RemoveAll(paths.BuildArtifactsDir(id)); err != nil {
				_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("build dir delete failed (build_id=%s): %v", id, err))
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "build_binaries_delete", "failed", "build_id", string(id), "error", err.Error())
			} else {
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "build_binaries_delete", "success", "build_id", string(id))
			}
		}
	}

	// Step 6: Store record deletion
	if err := builds.ReviewDB.Delete(pkgName); err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("review delete failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "review_delete", "failed", "error", err.Error())
	} else {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "review_delete", "success")
	}

	if err := builds.BuildDB.Delete(pkgName); err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("build delete failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "build_delete", "failed", "error", err.Error())
	} else {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "build_delete", "success")
	}

	artifacts, err := builds.ArtifactDB.GetArtifactsByPackage(pkgName)
	if err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("artifact list failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "artifact_delete", "failed", "error", err.Error())
	}
	for _, a := range artifacts {
		if err := builds.ArtifactDB.Delete(a.ID); err != nil {
			_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("artifact delete failed (id=%s): %v", a.ID, err))
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "artifact_delete", "failed", "error", err.Error())
		} else {
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "artifact_delete", "success", "artifact_id", string(a.ID))
		}
	}

	if err := os.RemoveAll(pkgDir); err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("store metadata delete failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "store_metadata_delete", "failed", "path", pkgDir, "error", err.Error())
	} else {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "store_metadata_delete", "success", "path", pkgDir)
	}

	// Step 7: Local clone directory removal
	if err := os.RemoveAll(repoPath); err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "remove", fmt.Sprintf("clone delete failed: %v", err))
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "partial", "error", "clone_delete: "+err.Error())
	} else {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "remove", name, "status", "success")
		fmt.Printf("Removed %q.\n", name)
	}

	switch {
	case installedErr != nil:
		fmt.Printf("Could not check whether %s is installed: %v\n", name, installedErr)
	case installedVersion != "":
		fmt.Printf("Still installed: run sudo pacman -Rs %s\n", name)
	}
}

// pacmanInstalledVersion reports the installed version of name, or "" if
// it is not installed. It never needs root and never changes the system.
func pacmanInstalledVersion(ctx context.Context, name string) (string, error) {
	out, err := exec.CommandContext(ctx, "pacman", "-Q", "--", name).Output() //nolint:gosec // pacman itself; the name follows --
	return interpretPacmanQ(out, err)
}

// interpretPacmanQ turns the result of `pacman -Q <name>` into an installed
// version. pacman exits 1 when the package is not installed; any other
// failure (pacman missing, another exit code) is an error, never reported
// as "not installed" (#351).
func interpretPacmanQ(out []byte, err error) (string, error) {
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "", nil
		}
		return "", fmt.Errorf("pacman -Q: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return "", fmt.Errorf("pacman -Q: unexpected output %q", strings.TrimSpace(string(out)))
	}
	return fields[1], nil
}

func runCheck(
	cfg domain.WorkspaceConfig,
	configPath string,
	pkgCatalog catalog.PackageCatalog,
	provider git.Provider,
) {
	release := acquireWorkspaceLock(cfg, "aur-curator check")
	defer func() { _ = release() }()

	d := deps.NewDependencies(cfg, configPath, provider, pkgCatalog)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ctx = trace.Start(ctx, "check")

	paths := store.NewStorePaths(cfg.RootPath)

	var (
		packagesChecked       int
		check1OrphanFixes     int
		check1MissingRev      int
		check1Corrupted       int
		check1InvalidNames    int
		check1BuildNetwork    int
		check2DanglingRefs    int
		check2OrphanArts      int
		check2StaleArts       int
		check2OrphanBuildDirs int
		check3MissingBins     int
		check3RepoFiles       int
		check3NotMarked       int
		check3NotInRepo       int
		check4Failed          int
		findings              []string
	)

	// ---- Check 0: workspace root and .aur-curator/ accessibility (fail-fast) ----
	if _, err := os.Stat(cfg.RootPath); err != nil {
		fmt.Fprintf(os.Stderr, "check 0: workspace root %q does not exist: %v\n", cfg.RootPath, err)
		os.Exit(1)
	}
	aurDir := filepath.Join(cfg.RootPath, ".aur-curator")
	if info, err := os.Stat(aurDir); err != nil {
		fmt.Fprintf(os.Stderr, "check 0: %q not found: %v\n", aurDir, err)
		os.Exit(1)
	} else if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "check 0: %q exists but is not a directory\n", aurDir)
		os.Exit(1)
	}
	trace.Log(ctx, "check0", "state", "passed")

	// Fetch catalog and build lookup set
	packages, rejected, err := pkgCatalog.Packages(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "check: catalog error: %v\n", err)
		_ = errorlog.Log(ctx, cfg.RootPath, "check", "catalog.Packages failed: "+err.Error())
		os.Exit(1)
	}
	packagesChecked = len(packages)
	// A directory in the workspace root whose name is not a package name
	// (#504): report-only.
	for _, r := range rejected {
		check1InvalidNames++
		findings = append(findings, fmt.Sprintf("workspace directory %q: %v", r.Name, r.Err))
	}

	catSet := make(map[domain.PackageName]bool, len(packages))
	for _, pkg := range packages {
		catSet[pkg] = true
	}
	// A buildNetwork name that is not curated (#522): report-only.
	for _, n := range uncuratedBuildNetwork(cfg.BuildNetwork, catSet) {
		check1BuildNetwork++
		findings = append(findings, uncuratedBuildNetworkFinding(n))
	}

	// ---- Check 1: catalog ↔ store review-record cross-check ----
	ctx = trace.Start(ctx, "check1")

	// Forward: catalog → store (report-only)
	for _, pkg := range packages {
		if _, err := d.ReviewDB.Get(pkg); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				check1MissingRev++
				findings = append(findings, fmt.Sprintf("package %q: no Review record", pkg))
			} else {
				check1Corrupted++
				findings = append(findings, fmt.Sprintf("package %q: corrupted review record: %v", pkg, err))
			}
		}
	}

	// Reverse: stores → catalog (auto-fix orphaned package dirs)
	storePkgDirs, err := os.ReadDir(paths.PackagesDir())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			_ = errorlog.Log(ctx, cfg.RootPath, "check", "cannot read packages directory: "+err.Error())
		}
	} else {
		for _, entry := range storePkgDirs {
			if !entry.IsDir() {
				continue
			}
			pkgName := domain.PackageName(entry.Name())
			if catSet[pkgName] {
				continue
			}
			// A store directory whose name is not a package name is
			// reported, never deleted: it was not written under this
			// name by aur-curator (#504).
			dirPath, err := paths.PackageDir(pkgName)
			if err != nil {
				check1InvalidNames++
				findings = append(findings, fmt.Sprintf("store directory %q: %v", entry.Name(), err))
				continue
			}
			if err := os.RemoveAll(dirPath); err != nil {
				_ = errorlog.Log(ctx, cfg.RootPath, "check", "orphan cleanup failed: "+err.Error())
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(pkgName), "check1", "orphan_cleanup", "status", "failed", "error", err.Error())
				findings = append(findings, fmt.Sprintf("orphaned package dir %q: could not delete: %v", pkgName, err))
			} else {
				check1OrphanFixes++
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(pkgName), "check1", "orphan_cleanup", "status", "success", "path", dirPath)
				fmt.Fprintf(os.Stderr, "check 1: removed orphaned package dir %q\n", pkgName)
			}
		}
	}
	trace.Log(ctx, "check1", "state", "done")

	// ---- Check 2: dangling ArtifactIDs + orphaned artifacts ----
	ctx = trace.Start(ctx, "check2")

	// Dangling ArtifactIDs in Build records
	for _, pkg := range packages {
		build, err := d.BuildDB.Get(pkg)
		if err != nil {
			if !errors.Is(err, domain.ErrNotFound) {
				check1Corrupted++
				findings = append(findings, fmt.Sprintf("package %q: corrupted build record: %v", pkg, err))
			}
			continue
		}
		if len(build.ArtifactIDs) == 0 {
			continue
		}

		removed, refFindings := removeDanglingArtifactRefs(ctx, cfg.ActivityLogPath, d.BuildDB, d.ArtifactDB, pkg, build)
		check2DanglingRefs += removed
		findings = append(findings, refFindings...)
	}

	// Orphaned artifacts (package no longer in catalog)
	allArts, err := d.ArtifactDB.ListAll()
	if err != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "check", "artifact list failed: "+err.Error())
		var errs []error
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			errs = j.Unwrap()
		} else {
			errs = []error{err}
		}
		for _, e := range errs {
			findings = append(findings, "artifact record unreadable: "+e.Error())
		}
	}
	for _, art := range allArts {
		if catSet[art.PackageName] {
			continue
		}
		if err := d.ArtifactDB.Delete(art.ID); err != nil {
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(art.ID), "check2", "orphaned_artifact", "status", "failed", "error", err.Error())
			findings = append(findings, fmt.Sprintf("orphaned artifact %q: could not delete: %v", art.ID, err))
		} else {
			check2OrphanArts++
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(art.ID), "check2", "orphaned_artifact", "status", "success", "package", string(art.PackageName))
			fmt.Fprintf(os.Stderr, "check 2: removed orphaned artifact %q\n", art.ID)
		}
	}

	// Stale artifacts (old build IDs for packages still in catalog)
	current := make(map[domain.PackageName]domain.BuildID, len(packages))
	skip := make(map[domain.PackageName]bool, len(packages))
	for _, pkg := range packages {
		ls, err := d.BuildDB.GetLastSuccess(pkg)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(pkg), "check2", "stale_artifact", "status", "failed", "error", err.Error())
			findings = append(findings, fmt.Sprintf("package %q: GetLastSuccess failed: %v", pkg, err))
			skip[pkg] = true
			continue
		}
		if ls != nil {
			current[pkg] = ls.ID
		}
	}
	var staleArts []domain.Artifact
	for _, art := range allArts {
		if !catSet[art.PackageName] {
			continue
		}
		if skip[art.PackageName] {
			continue
		}
		staleArts = append(staleArts, art)
	}
	if len(staleArts) > 0 {
		stale := build.StaleArtifacts(staleArts, current)
		for _, art := range stale {
			if err := d.ArtifactDB.Delete(art.ID); err != nil {
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(art.ID), "check2", "stale_artifact", "status", "failed", "error", err.Error())
				findings = append(findings, fmt.Sprintf("stale artifact %q: could not delete: %v", art.ID, err))
			} else {
				check2StaleArts++
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(art.ID), "check2", "stale_artifact", "status", "success", "package", string(art.PackageName), "build_id", string(art.BuildID))
				fmt.Fprintf(os.Stderr, "check 2: removed stale artifact %q (build %q, package %q)\n", art.ID, art.BuildID, art.PackageName)
			}
		}
	}

	// Orphaned build directories (#357)
	removedDirs, sweepFindings := sweepOrphanBuildDirs(ctx, cfg.ActivityLogPath, paths, d.BuildDB, d.ArtifactDB, packages)
	check2OrphanBuildDirs += removedDirs
	findings = append(findings, sweepFindings...)

	trace.Log(ctx, "check2", "state", "done")

	// ---- Check 3: physical/state checks (report-only) ----
	ctx = trace.Start(ctx, "check3")

	for _, pkg := range packages {
		// Missing binaries of the last success, not the latest attempt:
		// after a failed rebuild the latest attempt has no artifacts, and
		// the last success's files must still be checked (#378). An
		// unreadable last success was already reported by check 2.
		ls, err := d.BuildDB.GetLastSuccess(pkg)
		if err != nil || ls == nil {
			continue
		}
		for _, artID := range ls.ArtifactIDs {
			art, err := d.ArtifactDB.Get(artID)
			if err != nil {
				continue
			}
			binPath := filepath.Join(paths.BuildArtifactsDir(ls.ID), art.Filename)
			if _, err := os.Stat(binPath); err != nil {
				check3MissingBins++
				_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", string(pkg), "check3", "missing_binary", "artifact_id", string(artID), "path", binPath)
				findings = append(findings, fmt.Sprintf("package %q: missing binary %q (artifact %q)", pkg, art.Filename, artID))
			}
		}
	}

	// Repository integrity (#378): report-only.
	repo := checkRepository(ctx, cfg.ActivityLogPath, d.Repo.Location, cfg.RepoDBName, d.BuildDB, d.ArtifactDB, packages)
	check3RepoFiles = repo.fileProblems
	check3NotMarked = repo.notMarked
	check3NotInRepo = repo.notInRepo
	findings = append(findings, repo.findings...)

	trace.Log(ctx, "check3", "state", "done")

	// ---- Check 4: the build sandbox's self-test (report-only, #496) ----
	ctx = trace.Start(ctx, "check4")
	sbx, sbxErr := build.CheckSandbox(ctx, d.SandboxPaths, aurDir)
	for _, info := range sbx.Info {
		fmt.Fprintf(os.Stderr, "check 4: sandbox: %s\n", info)
	}
	switch {
	case len(sbx.Failed()) > 0:
		for _, f := range sbx.Failed() {
			check4Failed++
			findings = append(findings, fmt.Sprintf("build sandbox: %s: %s", f.Check, f.Detail))
		}
	case sbxErr != nil:
		check4Failed++
		findings = append(findings, "build sandbox: "+sbxErr.Error())
	}
	if sbxErr != nil {
		_ = errorlog.Log(ctx, cfg.RootPath, "check", "sandbox self-test: "+sbxErr.Error())
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "check", "", "check4", "sandbox_selftest", "status", "failed", "error", sbxErr.Error())
	}
	trace.Log(ctx, "check4", "state", "done", "failed", check4Failed)

	// ---- Summary ----
	fmt.Println("\n=== Internal Consistency Check ===")
	fmt.Printf("Packages checked: %d\n", packagesChecked)
	fmt.Printf("Check 1 — orphaned store records auto-fixed: %d\n", check1OrphanFixes)
	fmt.Printf("Check 1 — missing reviews (report-only): %d\n", check1MissingRev)
	fmt.Printf("Check 1 — corrupted records (report-only): %d\n", check1Corrupted)
	fmt.Printf("Check 1 — invalid package names (report-only): %d\n", check1InvalidNames)
	fmt.Printf("Check 1 — buildNetwork names not curated (report-only): %d\n", check1BuildNetwork)
	fmt.Printf("Check 2 — dangling artifact refs auto-fixed: %d\n", check2DanglingRefs)
	fmt.Printf("Check 2 — orphaned artifacts auto-fixed: %d\n", check2OrphanArts)
	fmt.Printf("Check 2 — stale artifacts auto-fixed: %d\n", check2StaleArts)
	fmt.Printf("Check 2 — orphaned build dirs auto-fixed: %d\n", check2OrphanBuildDirs)
	fmt.Printf("Check 3 — missing binaries (report-only): %d\n", check3MissingBins)
	fmt.Printf("Check 3 — repository files missing or mismatched (report-only): %d\n", check3RepoFiles)
	fmt.Printf("Check 3 — in repository, not marked published (report-only): %d\n", check3NotMarked)
	fmt.Printf("Check 3 — marked published, not in repository (report-only): %d\n", check3NotInRepo)
	fmt.Printf("Check 4 — build sandbox self-test failures (report-only): %d\n", check4Failed)

	if len(findings) > 0 {
		fmt.Println()
		for _, f := range findings {
			_, _ = fmt.Fprintln(os.Stdout, f)
			_ = errorlog.Log(ctx, cfg.RootPath, "check", f)
		}
		os.Exit(1)
	}

	fmt.Println("\nNo issues found.")
	os.Exit(0)
}

// runUpdate checks every reviewed package's reviewed commit against the
// AUR (workflow.md § Local Version, #426) and interactively confirms
// which to fetch and queue for review. Never installs anything.
func runUpdate(
	cfg domain.WorkspaceConfig,
	configPath string,
	pkgCatalog catalog.PackageCatalog,
	provider git.Provider,
) {
	release := acquireWorkspaceLock(cfg, "aur-curator update")
	defer func() { _ = release() }()

	d := deps.NewDependencies(cfg, configPath, provider, pkgCatalog)
	// No deadline on the run as a whole: each call that can hang has its
	// own — every git call git.GitTimeout, the AUR request the client's
	// timeout, each FetchAndReview its own GitTimeout (#409) — so a
	// timeout names the call that hung and its limit (#417), and time
	// spent at a prompt counts against nothing (#416).
	ctx := trace.Start(context.Background(), "update")

	// Step 1: Fetch catalog.
	packages, rejected, err := pkgCatalog.Packages(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "update: catalog error: %v\n", err)
		_ = errorlog.Log(ctx, cfg.RootPath, "update", "catalog.Packages failed: "+err.Error())
		os.Exit(1)
	}
	// A directory whose name is not a package name is not checked (#504).
	notPackages := rejectedReasons(rejected)

	if len(packages) == 0 {
		for _, r := range notPackages {
			fmt.Printf("Not checked: %s: %s.\n", r.pkg, r.reason)
		}
		fmt.Println("No curated packages found.")
		os.Exit(0)
	}

	// Step 2: One AUR request. Each package's local version is the
	// version at its reviewed commit, read by the resolver the Dashboard
	// uses too (workflow.md § Local Version, #426); the packages are then
	// sorted by what a fetch would discard.
	aurClient := aurinfo.NewClient("https://aur.archlinux.org/rpc/", 15*time.Second, aurinfo.NewGitLocalResolver(provider, d.ReviewDB), provider.UpstreamHead)
	check := aurClient.BulkCheck(ctx, packages)
	if check.Err != nil {
		fmt.Fprintf(os.Stderr, "update: AUR fetch failed: %v\n", check.Err)
		_ = errorlog.Log(ctx, cfg.RootPath, "update", "AUR fetch failed: "+check.Err.Error())
		os.Exit(1)
	}
	trace.Log(ctx, "update", "phase", "aur_fetch", "count", len(check.Pairs))

	plan := planUpdate(check.Pairs, d.ReviewDB.Get, mergedCheck(ctx, provider))
	summary := newUpdateSummary(len(packages), plan, notPackages)

	// Step 3: Pending reviews the AUR has not moved past.
	for _, pkg := range plan.pendingUpToDate {
		fmt.Println(pendingCurrentLine(pkg))
	}

	// Step 4: Stale packages. Those whose fetch would discard something —
	// a pending review, or an approval never merged — are asked one by
	// one with [y/n/q]; the rest, merged or rejected, are offered with
	// [y/n/a/q] (#424). q or end of input skips everything left (#402).
	fetch := func(pkg domain.PackageName) {
		res, err := review.FetchAndReview(ctx, provider, d.Reviews, pkg)
		summary.recordFetch(os.Stdout, os.Stderr, pkg, res, err)
		switch {
		case err != nil:
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "update", string(pkg), "fetch", "failed", "error", err.Error())
		case res.EmptyResult:
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "update", string(pkg), "fetch", "failed", "error", "upstream commit not readable")
		default:
			_ = aurlog.Log(ctx, cfg.ActivityLogPath, "update", string(pkg), "fetch", "success")
		}
	}
	reader := bufio.NewReader(os.Stdin)
	reason, readErr := offerUpdates(reader, os.Stdout, plan.individual, plan.batch, fetch)
	if reason != "" {
		_ = aurlog.Log(ctx, cfg.ActivityLogPath, "update", "batch", "status", "aborted", "reason", reason)
	}
	if readErr != nil {
		summary.readErr = readErr
		_ = errorlog.Log(ctx, cfg.RootPath, "update", "reading the answer failed: "+readErr.Error())
	}

	// Step 5: Say what happened (#402).
	for _, f := range summary.failed {
		_ = errorlog.Log(ctx, cfg.RootPath, "update", string(f.pkg)+": "+f.reason)
	}
	summary.print(os.Stdout, os.Stderr)
	os.Exit(summary.exitCode())
}

// mergedCheck returns planUpdate's merged function: whether an approved
// review's commit is on local master, each check under its own git
// timeout. On error planUpdate treats the approval as not merged
// (fail-closed) and names the error.
func mergedCheck(ctx context.Context, provider git.Provider) func(domain.PackageName, string) (bool, error) {
	return func(pkg domain.PackageName, commit string) (bool, error) {
		if commit == "" {
			return false, nil
		}
		gitCtx, cancelGit := git.GitTimeoutCtx(ctx)
		defer cancelGit()
		return provider.IsMerged(gitCtx, pkg, commit)
	}
}

// runOutdated prints the curated packages the AUR has a different version
// for, one per line, and changes nothing (workflow.md § Outdated, #403).
// It runs update's scan and stops there: one AUR request and local git
// reads, no fetch, no store or log writes. It takes the workspace lock like
// every command. Errors go to stderr only, so a status bar running it
// every few minutes cannot fill the error log.
func runOutdated(
	cfg domain.WorkspaceConfig,
	pkgCatalog catalog.PackageCatalog,
	provider git.Provider,
) {
	release := acquireWorkspaceLock(cfg, "aur-curator outdated")
	defer func() { _ = release() }()
	ctx := trace.Start(context.Background(), "outdated")

	packages, rejected, err := pkgCatalog.Packages(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "outdated: catalog error: %v\n", err)
		os.Exit(exitOutdatedFailed)
	}
	// Named on stderr, like a package that cannot be compared is left
	// out; the exit status is the AUR check's (#504).
	for _, r := range rejected {
		fmt.Fprintf(os.Stderr, "%s: %v\n", r.Name, r.Err)
	}
	if len(packages) == 0 {
		os.Exit(exitOutdatedOK)
	}

	// Only what the scan reads: the review store, not NewDependencies.
	reviews := jsonstore.NewReviewStore(store.NewStorePaths(cfg.RootPath))
	aurClient := aurinfo.NewClient("https://aur.archlinux.org/rpc/", 15*time.Second, aurinfo.NewGitLocalResolver(provider, reviews), provider.UpstreamHead)
	check := aurClient.BulkCheck(ctx, packages)
	if check.Err != nil {
		fmt.Fprintf(os.Stderr, "outdated: AUR request failed: %s\n", aurRequestReason(check.Err))
		os.Exit(exitOutdatedFailed)
	}
	trace.Log(ctx, "outdated", "phase", "aur_fetch", "count", len(check.Pairs))

	plan := planUpdate(check.Pairs, reviews.Get, mergedCheck(ctx, provider))
	os.Exit(printOutdated(os.Stdout, os.Stderr, packages, plan))
}

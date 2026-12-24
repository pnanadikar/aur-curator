// Package build provides a makepkg concrete Builder implementation.
package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/procgroup"
	"github.com/pramod/aur-curator/internal/sandbox"
	"github.com/pramod/aur-curator/internal/trace"
)

// scratchDir is a writable directory inside every sandbox (an empty
// tmpfs), where the --printsrcinfo run's destinations point.
const scratchDir = "/tmp"

// Backend is recorded in every Build: makepkg in the bubblewrap sandbox
// (#496). Builds before #496 recorded "makepkg".
const Backend = "makepkg+bwrap"

// SandboxPaths are the host paths a build's sandbox is made from
// (domain.md § Build → Build Environment).
type SandboxPaths struct {
	// RootPath and RepositoryPath are absent inside, apart from the
	// path down to the workspace; SelfTest proves it.
	RootPath       string
	RepositoryPath string
	// ConfigFile must not be readable inside. The logs need no field:
	// they are under RootPath's .aur-curator/ (#602).
	ConfigFile string
	// Helper is the aur-curator binary, which starts the command
	// inside (sandbox.ExecArg).
	Helper string
	// Home is the user's home directory: an empty tmpfs inside, with
	// the makepkg configuration file and the keybox bound in.
	Home string
}

// MakepkgBuilder builds with makepkg inside the bubblewrap sandbox.
// There is no unsandboxed path: a sandbox that cannot be set up fails
// the build (#496).
type MakepkgBuilder struct {
	Paths SandboxPaths
}

// NewMakepkgBuilder returns a MakepkgBuilder for paths.
func NewMakepkgBuilder(paths SandboxPaths) MakepkgBuilder {
	return MakepkgBuilder{Paths: paths}
}

// Build runs makepkg in workspaceDir inside the sandbox, capturing
// output to logPath, and returns the produced .pkg.tar.* artifacts.
// The sequence is domain.md § Build Environment's: self-test, read
// validpgpkeys, export the keybox on the host, download the sources
// with the network, build without it unless opts.Network (#522).
func (b MakepkgBuilder) Build(ctx context.Context, workspaceDir string, logPath string, opts BuildOptions) (BuildResult, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o750); err != nil {
		return BuildResult{}, fmt.Errorf("create log directory %s: %w", filepath.Dir(logPath), err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return BuildResult{}, fmt.Errorf("create log file: %w", err)
	}
	result, buildErr := b.build(ctx, workspaceDir, logPath, logFile, opts)
	if err := logFile.Close(); err != nil && buildErr == nil {
		return BuildResult{}, fmt.Errorf("close log file: %w", err)
	}
	return result, buildErr
}

// build is Build after the log is open; Build closes it.
func (b MakepkgBuilder) build(ctx context.Context, workspaceDir, logPath string, logFile io.Writer, opts BuildOptions) (BuildResult, error) {
	if b.Paths.Helper == "" {
		writeLog(logFile, "aur-curator: "+errNoHelper.Error())
		return BuildResult{}, errNoHelper
	}
	if b.Paths.Home == "" {
		writeLog(logFile, "aur-curator: "+errNoHome.Error())
		return BuildResult{}, errNoHome
	}
	env, names := buildEnv(os.Environ(), b.Paths.Home, workspaceDir)
	// The log's first line names what the build gets, never the values.
	if _, err := fmt.Fprintln(logFile, envLogLine(names)); err != nil {
		return BuildResult{}, fmt.Errorf("write log file: %w", err)
	}
	// The second names the network; the Build Log header reads it.
	writeLog(logFile, networkLogLine(opts.Network))

	policy := b.policy(workspaceDir, env, opts.Network)

	// 1. Self-test, under the build's own policy.
	rep, err := sandbox.SelfTest(ctx, policy, b.targets())
	for _, info := range rep.Info {
		writeLog(logFile, "aur-curator: sandbox: "+info)
	}
	for _, f := range rep.Failed() {
		writeLog(logFile, fmt.Sprintf("aur-curator: sandbox self-test failed: %s: %s", f.Check, f.Detail))
	}
	if err != nil {
		if ctx.Err() != nil {
			return BuildResult{}, fmt.Errorf("makepkg cancelled: %w", ctx.Err())
		}
		return BuildResult{}, err
	}

	// 2. validpgpkeys, from a read-only workspace, with the build's
	// network: sourcing a PKGBUILD runs its top-level code, and code that
	// fetches there (tor-browser-bin's curl) gets the network only if
	// the package is in buildNetwork (#522).
	// makepkg refuses to start, even for --printsrcinfo, unless
	// $BUILDDIR is writable. The workspace is not, here, so the
	// destinations point at the sandbox's own /tmp: an empty tmpfs,
	// discarded with the run.
	srcinfo := policy
	srcinfo.WorkspaceWritable = false
	srcinfo.Env, _ = buildEnv(os.Environ(), b.Paths.Home, scratchDir)
	var out, stderr bytes.Buffer
	if err := b.run(ctx, srcinfo, &out, io.MultiWriter(logFile, &stderr), "makepkg", "--printsrcinfo"); err != nil {
		if ctx.Err() != nil {
			return BuildResult{}, fmt.Errorf("makepkg cancelled: %w", ctx.Err())
		}
		// Without the network, top-level code that fetches can leave the
		// PKGBUILD unreadable: tor-browser-bin's quoted curl makes an
		// empty checksum, which makepkg's lint rejects here, before any
		// build (#522). Same hint as the build's.
		failure := &MakepkgError{Failed: "makepkg --printsrcinfo failed", Step: "reading the PKGBUILD", Err: err, Stderr: stderr.String()}
		if !opts.Network {
			hint := noNetwork(opts.Package)
			writeLog(logFile, "aur-curator: "+hint.Full)
			failure.Hints = []Hint{hint}
		}
		return BuildResult{}, failure
	}
	keys, err := validPGPKeys(out.String())
	if err != nil {
		writeLog(logFile, "aur-curator: "+err.Error())
		return BuildResult{}, err
	}

	// 3. The keybox, on the host, outside the workspace, with the keys the
	// user has. A missing one does not stop the build (#652).
	advice := keyAdvice{workspace: workspaceDir, pkg: string(opts.Package), srcinfo: out.String()}
	advice.keys, err = lookUpKeys(ctx, keys)
	var kbx string
	if err == nil {
		kbx, err = exportKeys(ctx, advice.keys.present, filepath.Join(filepath.Dir(logPath), "keyring"))
	}
	if err != nil {
		if ctx.Err() != nil {
			return BuildResult{}, fmt.Errorf("makepkg cancelled: %w", ctx.Err())
		}
		writeLog(logFile, "aur-curator: "+err.Error())
		return BuildResult{}, err
	}
	if kbx != "" {
		policy.ReadOnly = append(policy.ReadOnly, sandbox.Bind{Src: kbx, Dest: filepath.Join(b.Paths.Home, ".gnupg", keyboxName)})
		writeLog(logFile, "aur-curator: validpgpkeys: "+strings.Join(advice.keys.present, ", "))
	}
	if len(advice.keys.missing) > 0 {
		writeLog(logFile, "aur-curator: "+missingKeysLine(advice.keys.missing))
	}

	trace.Log(ctx, "handoff", "to", "subprocess", "from", "builder", "cmd", "makepkg", "backend", Backend, "env", strings.Join(names, ","), "network", opts.Network)

	// 4. The download, always with the network: makepkg downloads and
	// checks every source, then stops (#522). Signatures are checked
	// first here, so the hints on unknown keys (#514, #652) belong to this
	// run.
	download := policy
	download.Network = true
	if err := b.makepkg(ctx, download, logFile, advice, "makepkg failed downloading the sources", "downloading the sources", nil, "--verifysource", "--nocolor"); err != nil {
		return BuildResult{}, err
	}

	// 5. The build: --holdver keeps VCS sources at what step 4 fetched.
	var hint *Hint
	if !opts.Network {
		writeLog(logFile, "aur-curator: sources downloaded; building without network")
		writeLog(logFile, "aur-curator: "+offlineBuildLine(opts.Package))
		h := noNetwork(opts.Package)
		hint = &h
	}
	if err := b.makepkg(ctx, policy, logFile, advice, "makepkg failed", "", hint, "--holdver", "--noconfirm", "--nocolor"); err != nil {
		return BuildResult{}, err
	}

	artifactPaths, err := findArtifacts(workspaceDir)
	if err != nil {
		return BuildResult{}, fmt.Errorf("discover artifacts: %w", err)
	}
	return BuildResult{LogLocation: logPath, ArtifactPaths: artifactPaths}, nil
}

// makepkg runs makepkg with args under p, its output in the log. On
// failure it returns a *MakepkgError: failed starts its Error and step its
// Reason; its hints are those on unknown keys, then hint, if any;
// all go to the log, with their lines.
func (b MakepkgBuilder) makepkg(ctx context.Context, p sandbox.Policy, logFile io.Writer, advice keyAdvice, failed, step string, hint *Hint, args ...string) error {
	var stderr bytes.Buffer
	var unknownKeys unknownKeyWatcher
	err := b.run(ctx, p, logFile, io.MultiWriter(logFile, &stderr, &unknownKeys), "makepkg", args...)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("makepkg cancelled: %w", ctx.Err())
	}
	hints := failureHints(unknownKeys.IDs(), advice, hint)
	for _, h := range hints {
		writeLog(logFile, "aur-curator: "+h.Full)
		for _, l := range h.Lines {
			writeLog(logFile, "aur-curator: "+l)
		}
	}
	return &MakepkgError{Failed: failed, Step: step, Err: err, Stderr: stderr.String(), Hints: hints}
}

// failureHints are a failed makepkg run's hints, in order: those on the
// unknown key IDs ids makepkg reported (signerHints), then hint, if any.
func failureHints(ids []string, advice keyAdvice, hint *Hint) []Hint {
	hints := advice.signerHints(ids)
	if hint != nil {
		hints = append(hints, *hint)
	}
	return hints
}

// networkLogLine is the build log's second line: the network the build
// has (#522). Package Details reads it back (NetworkFromLog).
// It never changes with makepkg's output: aur-curator writes it before
// makepkg runs.
func networkLogLine(network bool) string {
	if network {
		return networkLinePrefix + networkWhole
	}
	return networkLinePrefix + networkDownload
}

const (
	networkLinePrefix = "aur-curator: network: "
	networkDownload   = "for downloading only"
	networkWhole      = "for the whole build (buildNetwork)"
)

// NetworkFromLog reads, from a build log, the network the build had:
// whole is true for a buildNetwork package. ok is false when the log has
// no such line in its second line, the only place aur-curator writes it
// (a build before #522, or one that failed before writing it). Only the
// second line counts: a build's own output could print the same text.
func NetworkFromLog(log string) (whole, ok bool) {
	lines := strings.SplitN(log, "\n", 3)
	if len(lines) < 2 {
		return false, false
	}
	switch strings.TrimSuffix(lines[1], "\r") {
	case networkLinePrefix + networkDownload:
		return false, true
	case networkLinePrefix + networkWhole:
		return true, true
	}
	return false, false
}

// offlineBuildLine is written before a build without the network starts,
// after the line saying so. It names the way out before the build runs,
// so whoever watches a build that hangs in its tool's retries sees it,
// whether the build then fails, hangs or is cancelled: a cancel returns
// before noNetworkHint (#557). The action comes first, since the log pane
// cuts long lines.
func offlineBuildLine(pkg domain.PackageName) string {
	return fmt.Sprintf("if the build needs the network: add %s to buildNetwork in the config (check why first: prepare(), build(), check(); cargo, go, npm)", pkg)
}

// noNetworkHint is said when a build without the network fails, on
// every such failure: no pattern recognises every tool's network
// error, and some failures show none (#522).
func noNetworkHint(pkg domain.PackageName) string {
	return fmt.Sprintf("this build had no network (#522); if the package needs it, check why in the PKGBUILD, then add %s to buildNetwork in the config", pkg)
}

// noNetwork is noNetworkHint with its short form, for the one row on
// screen: the action stays (domain.md § Build, #581).
func noNetwork(pkg domain.PackageName) Hint {
	return Hint{
		Full:  noNetworkHint(pkg),
		Short: fmt.Sprintf("no network: if it needs it, check why, then add %s to buildNetwork", pkg),
	}
}

// run runs name with args in a sandbox built from p, in its own
// process group so cancel ends it.
func (b MakepkgBuilder) run(ctx context.Context, p sandbox.Policy, stdout, stderr io.Writer, name string, args ...string) error {
	cmd, err := sandbox.Command(ctx, p, name, args...)
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return procgroup.Run(ctx, cmd, "to", "subprocess", "from", "builder", "cmd", name)
}

// policy is the sandbox for a build in workspace with env: workspace
// writable, the network only if network (buildNetwork, #522). The
// --printsrcinfo run narrows it; the download widens it to the network.
func (b MakepkgBuilder) policy(workspace string, env []string, network bool) sandbox.Policy {
	p := sandbox.Policy{
		Workspace:         workspace,
		WorkspaceWritable: true,
		Home:              b.Paths.Home,
		Masks:             b.Paths.masks(),
		Helper:            b.Paths.Helper,
		Env:               env,
		Network:           network,
	}
	if conf, dest := userMakepkgConf(os.Getenv("XDG_CONFIG_HOME"), b.Paths.Home); conf != "" {
		p.ReadOnly = append(p.ReadOnly, sandbox.Bind{Src: conf, Dest: dest})
	}
	if target := resolvConfInRun("/etc/resolv.conf"); target != "" {
		p.ReadOnly = append(p.ReadOnly, sandbox.Bind{Src: target, Dest: target})
	}
	return p
}

// masks are the paths a build and the Confirm inspector cover when
// they lie in a system tree: the config file and repositoryPath. One
// list for both (#602). The logs need none: they are under RootPath.
func (p SandboxPaths) masks() []sandbox.Mask {
	return []sandbox.Mask{
		{Path: p.ConfigFile},
		{Path: p.RepositoryPath, Dir: true},
	}
}

// targets are what the self-test proves hidden.
func (b MakepkgBuilder) targets() sandbox.Targets {
	return sandbox.Targets{
		RootPath:       b.Paths.RootPath,
		RepositoryPath: b.Paths.RepositoryPath,
		Hidden:         []string{b.Paths.ConfigFile},
	}
}

// userMakepkgConf returns the user's makepkg configuration file, if
// any, and where makepkg looks for it inside the sandbox. makepkg reads
// the first readable of ${XDG_CONFIG_HOME:-$HOME/.config}/pacman/
// makepkg.conf and $HOME/.makepkg.conf; inside, XDG_CONFIG_HOME is not
// set, so the first lands at $HOME/.config/pacman/makepkg.conf.
func userMakepkgConf(xdgConfigHome, home string) (src, dest string) {
	if xdgConfigHome == "" {
		xdgConfigHome = filepath.Join(home, ".config")
	}
	if p := filepath.Join(xdgConfigHome, "pacman", "makepkg.conf"); readable(p) {
		return p, filepath.Join(home, ".config", "pacman", "makepkg.conf")
	}
	if p := filepath.Join(home, ".makepkg.conf"); readable(p) {
		return p, p
	}
	return "", ""
}

// resolvConfInRun returns the target of path when it is a symlink into
// /run (systemd-resolved's stub), which the sandbox's empty /run would
// otherwise leave dangling.
func resolvConfInRun(path string) string {
	target, err := filepath.EvalSymlinks(path)
	if err != nil || target == path || !strings.HasPrefix(target, "/run/") {
		return ""
	}
	return target
}

func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// writeLog appends one line to the build log. A failed write is not
// worth failing the build over; makepkg's own output would fail the
// same way and be reported.
func writeLog(w io.Writer, line string) {
	_, _ = fmt.Fprintln(w, line)
}

// errNoHelper is returned when the aur-curator binary cannot be found
// to start the sandbox.
var errNoHelper = errors.New("the aur-curator binary could not be located, so the build sandbox cannot start")

// errNoHome is returned when the home directory is unknown: the sandbox
// puts an empty tmpfs there.
var errNoHome = errors.New("the home directory is unknown, so the build sandbox cannot start")

// findArtifacts globs workspaceDir for .pkg.tar.* files and returns their
// absolute paths.
func findArtifacts(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read directory: %w", err)
	}

	var artifacts []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasSuffix(name, ".pkg.tar.zst") ||
			strings.HasSuffix(name, ".pkg.tar.xz") ||
			strings.HasSuffix(name, ".pkg.tar.lz") ||
			strings.HasSuffix(name, ".pkg.tar.bz2") ||
			strings.HasSuffix(name, ".pkg.tar.gz") ||
			strings.HasSuffix(name, ".pkg.tar.lzo") {
			abs, err := filepath.Abs(filepath.Join(dir, name))
			if err != nil {
				return nil, fmt.Errorf("resolve artifact path: %w", err)
			}
			artifacts = append(artifacts, abs)
		}
	}

	return artifacts, nil
}

// CheckSandbox runs the self-test a build runs first, with the same
// paths and environment, in a throwaway workspace under dir (check 4,
// workflow.md § Check (Consistency)). The workspace is removed
// afterwards. The error names every failing check.
func CheckSandbox(ctx context.Context, paths SandboxPaths, dir string) (sandbox.Report, error) {
	b := NewMakepkgBuilder(paths)
	if paths.Helper == "" {
		return sandbox.Report{}, errNoHelper
	}
	if paths.Home == "" {
		return sandbox.Report{}, errNoHome
	}
	tmp, err := os.MkdirTemp(dir, "sandbox-check-")
	if err != nil {
		return sandbox.Report{}, fmt.Errorf("create the self-test workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	ws := filepath.Join(tmp, "work", "src")
	if err := os.MkdirAll(ws, 0o750); err != nil {
		return sandbox.Report{}, fmt.Errorf("create the self-test workspace: %w", err)
	}
	env, _ := buildEnv(os.Environ(), paths.Home, ws)
	return sandbox.SelfTest(ctx, b.policy(ws, env, false), b.targets())
}

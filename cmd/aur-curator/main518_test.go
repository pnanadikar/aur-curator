package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/instancelock"
	"github.com/pramod/aur-curator/internal/sandbox"
)

// runMainEnv makes the test binary run main() with the arguments after
// "--" instead of the tests, so a test can check main's own exits.
const runMainEnv = "AUR_CURATOR_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	// check 4 starts this program again inside the build sandbox, as main
	// does. Without this, that ran every test of the package there (#631).
	if len(os.Args) > 1 && (os.Args[1] == sandbox.ExecArg || os.Args[1] == sandbox.ProbeArg) {
		main()
	}
	if os.Getenv(runMainEnv) == "1" {
		for i, a := range os.Args {
			if a == "--" {
				os.Args = append([]string{appName}, os.Args[i+1:]...)
				break
			}
		}
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runMain runs main() in a child process with args and returns its
// stderr and exit code.
func runMain(t *testing.T, args ...string) (string, int) {
	t.Helper()
	_, stderr, code := runMainOut(t, args...)
	return stderr, code
}

// runMainOut is runMain, with stdout too.
func runMainOut(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^$", "--"}, args...)...) //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), runMainEnv+"=1")
	var out, errOut strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return out.String(), errOut.String(), 0
	case errors.As(err, &exitErr):
		return out.String(), errOut.String(), exitErr.ExitCode()
	default:
		t.Fatalf("run main: %v", err)
		return "", "", 0
	}
}

// A debug log that cannot be opened is reported and ends the run (#518).
// Since #601 the config is read first (the logs open after the workspace
// lock, D12), so a valid config is given; since #510 the debug log is the
// workspace's, so a directory in its place is what cannot be opened.
func TestDebugLogUnopenable(t *testing.T) {
	cfg := writeConfig504(t)
	logPath := filepath.Join(filepath.Dir(cfg), "ws", ".aur-curator", "debug.log")
	if err := os.Mkdir(logPath, 0o750); err != nil {
		t.Fatal(err)
	}

	stderr, code := runMain(t, "--debug", cfg, "check")
	if code != 1 {
		t.Errorf("exit %d, want 1; stderr:\n%s", code, stderr)
	}
	if !strings.HasPrefix(stderr, "log: ") || !strings.Contains(stderr, logPath) {
		t.Errorf("stderr = %q, want a log: error naming %s", stderr, logPath)
	}
}

// TestDebugFreshWorkspace510: on a workspace with no .aur-curator/ yet,
// --debug and AUR_CURATOR_DEBUG=1 create it (0750) and the debug log
// (0600), which gets every record, the command's trace among them (#510,
// #601; domain.md § File Modes).
func TestDebugFreshWorkspace510(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  string
	}{
		{"--debug", []string{"--debug"}, ""},
		{"-debug after the command", nil, ""},
		{"AUR_CURATOR_DEBUG=1", nil, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := writeConfig504(t)
			dir := filepath.Join(filepath.Dir(cfg), "ws", ".aur-curator")
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AUR_CURATOR_DEBUG", tc.env)
			args := append(append([]string{}, tc.args...), cfg, "check")
			if tc.name == "-debug after the command" {
				args = append(args, "-debug")
			}
			stderr, _ := runMain(t, args...)

			info, err := os.Stat(dir)
			if err != nil || info.Mode().Perm() != 0o750 {
				t.Fatalf(".aur-curator/ = %v, %v; want a 0750 directory; stderr:\n%s", info, err, stderr)
			}
			logPath := filepath.Join(dir, "debug.log")
			info, err = os.Stat(logPath)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("debug.log = %v, %v; want a 0600 file; stderr:\n%s", info, err, stderr)
			}
			data, _ := os.ReadFile(logPath) //nolint:gosec // the test's own file
			if !strings.Contains(string(data), `"msg":"start"`) {
				t.Errorf("debug log has no trace start record:\n%s", data)
			}
		})
	}
}

// TestNoDebugLog510: without --debug, and with AUR_CURATOR_DEBUG empty or
// 0, there is no debug log; AUR_CURATOR_TRACE is no longer read.
func TestNoDebugLog510(t *testing.T) {
	for _, env := range []struct{ debug, trace string }{{"", ""}, {"0", ""}, {"", "1"}} {
		cfg := writeConfig504(t)
		t.Setenv("AUR_CURATOR_DEBUG", env.debug)
		t.Setenv("AUR_CURATOR_TRACE", env.trace)
		stderr, _ := runMain(t, cfg, "check")
		logPath := filepath.Join(filepath.Dir(cfg), "ws", ".aur-curator", "debug.log")
		if _, err := os.Stat(logPath); !os.IsNotExist(err) {
			t.Errorf("AUR_CURATOR_DEBUG=%q AUR_CURATOR_TRACE=%q: debug.log exists (%v); stderr:\n%s", env.debug, env.trace, err, stderr)
		}
	}
}

// TestRefusedProcessLeavesLogs601: a process the workspace lock refuses
// touches no log: the logs open after the lock (D12, #601).
func TestRefusedProcessLeavesLogs601(t *testing.T) {
	cfg := writeConfig504(t)
	root := filepath.Join(filepath.Dir(cfg), "ws")
	release, err := instancelock.Acquire(filepath.Join(root, ".aur-curator", "workspace.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = release() }()
	debugPath := filepath.Join(root, ".aur-curator", "debug.log")
	if err := os.WriteFile(debugPath, []byte("previous run\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	stderr, code := runMain(t, "--debug", cfg, "check")
	if code != 1 || !strings.Contains(stderr, "quit it first") {
		t.Fatalf("exit %d, stderr %q; want the lock's refusal", code, stderr)
	}
	if b, _ := os.ReadFile(debugPath); string(b) != "previous run\n" { //nolint:gosec // the test's own file
		t.Errorf("debug log = %q, want it untouched", b)
	}
	if _, err := os.Stat(debugPath + ".1"); !os.IsNotExist(err) {
		t.Errorf("debug log rotated by a refused process: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".aur-curator", "aur-curator.log")); !os.IsNotExist(err) {
		t.Errorf("aur-curator.log created by a refused process: %v", err)
	}
}

// TestDebugLogPath510: --debug or AUR_CURATOR_DEBUG (not empty, not 0)
// is the workspace's debug.log; anything else, none. AUR_CURATOR_TRACE is
// no longer read (#510).
func TestDebugLogPath510(t *testing.T) {
	root := "/ws"
	def := filepath.Join(root, ".aur-curator", "debug.log")
	tests := []struct {
		name         string
		inv          invocation
		debug, trace string
		want         string
	}{
		{name: "none", want: ""},
		{name: "--debug", inv: invocation{debug: true}, want: def},
		{name: "AUR_CURATOR_DEBUG=1", debug: "1", want: def},
		{name: "AUR_CURATOR_DEBUG=yes", debug: "yes", want: def},
		{name: "AUR_CURATOR_DEBUG=0", debug: "0", want: ""},
		{name: "--debug over AUR_CURATOR_DEBUG=0", inv: invocation{debug: true}, debug: "0", want: def},
		{name: "AUR_CURATOR_TRACE", trace: "1", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AUR_CURATOR_TRACE", tt.trace)
			t.Setenv("AUR_CURATOR_DEBUG", tt.debug)
			if got := debugLogPath(tt.inv, root); got != tt.want {
				t.Errorf("debugLogPath = %q, want %q", got, tt.want)
			}
		})
	}
}

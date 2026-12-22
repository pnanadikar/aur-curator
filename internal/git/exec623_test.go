package git

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRunnerNeverPrompts checks git fails at once, with git's own reason,
// when a remote asks for credentials no helper has (#623). Without the
// runner's GIT_TERMINAL_PROMPT=0, git prompts: with no terminal it fails
// with "No such device or address"; in a terminal it stops on the read
// until the timeout. Either way the stderr check fails.
func TestRunnerNeverPrompts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="623"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	// The user's settings that would hide or answer the prompt: the
	// variable itself, askpass programs, credential helpers (global,
	// system and environment config) and proxies.
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_ASKPASS", "")
	t.Setenv("SSH_ASKPASS", "")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	for _, v := range []string{"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"} {
		t.Setenv(v, "")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	_, err := ExecRunner{}.Run(ctx, t.TempDir(), "ls-remote", srv.URL+"/x.git")
	if err == nil {
		t.Fatal("ls-remote of a remote answering 401: no error")
	}
	var gitErr *Error
	if !errors.As(err, &gitErr) {
		t.Fatalf("error %T %v, want *git.Error", err, err)
	}
	if !strings.Contains(gitErr.Stderr, "terminal prompts disabled") {
		t.Fatalf("stderr %q, want git's \"terminal prompts disabled\" (after %v)", gitErr.Stderr, time.Since(start))
	}
	if ctx.Err() != nil {
		t.Fatalf("git ended only with the context: %v", err)
	}
}

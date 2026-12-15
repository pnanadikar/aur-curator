package screens

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/aurinfo"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// The Available column after #442: staleness comes from the commits; a
// new commit with the same version is "new commit"; a version that cannot
// be read no longer hides a new commit; a failed AUR commit check is "?".
func TestFormatAvailable442(t *testing.T) {
	cases := []struct {
		name string
		pair aurinfo.VersionPair
		want string
	}{
		{"new commit, same version", aurinfo.VersionPair{AURVersion: "1.0-1", LocalVersion: "1.0-1", AURStale: true}, "new commit"},
		{"new commit, same version but for case", aurinfo.VersionPair{AURVersion: "1.0A-1", LocalVersion: "1.0a-1", AURStale: true}, "new commit"},
		{"new commit, local version unreadable: the AUR's", aurinfo.VersionPair{AURVersion: "1.0-1", LocalErr: aurinfo.ErrVersionNotReadable, AURStale: true}, "1.0-1"},
		{"up to date, local version unreadable", aurinfo.VersionPair{AURVersion: "1.0-1", LocalErr: aurinfo.ErrVersionNotReadable}, "—"},
		{"AUR commit check failed", aurinfo.VersionPair{AURVersion: "1.0-1", LocalVersion: "1.0-1", AURCommitErr: errors.New("timed out")}, "?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatAvailable(true, nil, tc.pair, true); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A failed AUR commit check is written to the error log, with the
// package and the reason; nothing else is (#442).
func TestLogAURCommitFailures442(t *testing.T) {
	root := t.TempDir()
	logAURCommitFailures(context.Background(), root, []aurinfo.VersionPair{
		{Pkg: "yay", AURCommitErr: errors.New("timed out after 15s")},
		{Pkg: "pfetch", AURStale: true},
		{Pkg: "rua", ReviewErr: aurinfo.ErrNoReview},
	})
	data, err := os.ReadFile(filepath.Join(root, ".aur-curator", "errors.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], "[aur] AUR commit check failed for yay: timed out after 15s") {
		t.Fatalf("errors.log:\n%s", data)
	}
}

// The Dashboard's check logs each failed AUR commit check: through
// loadAURUpdatesCmd, with a real aurinfo.Client on a test server.
func TestLoadAURUpdatesLogsCommitFailures442(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":5,"type":"info","resultcount":1,"results":[{"Name":"yay","Version":"1-1"}]}`))
	}))
	defer ts.Close()
	local := func(context.Context, domain.PackageName) (aurinfo.Local, error) {
		return aurinfo.Local{Commit: "c1", Version: "1-1"}, nil
	}
	heads := func(context.Context, domain.PackageName) (string, error) {
		return "", errors.New("could not resolve host")
	}
	root := t.TempDir()
	m := DashboardModel{deps: deps.Dependencies{
		AUR:    aurinfo.NewClient(ts.URL, 5*time.Second, local, heads),
		Config: domain.WorkspaceConfig{RootPath: root},
	}}
	msg, ok := m.loadAURUpdatesCmd(context.Background(), []domain.PackageName{"yay"})().(msgs.AURUpdateMsg)
	if !ok || len(msg.Pairs) != 1 || msg.Pairs[0].AURCommitErr == nil {
		t.Fatalf("msg %+v", msg)
	}
	data, err := os.ReadFile(filepath.Join(root, ".aur-curator", "errors.log"))
	if err != nil || !strings.Contains(string(data), "AUR commit check failed for yay: could not resolve host") {
		t.Fatalf("errors.log: %q, %v", data, err)
	}
}

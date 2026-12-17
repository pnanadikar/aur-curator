package screens

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/build"
	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// #582 — the build gate's checks that fail without asking the user go to
// the error log, not only the trace.

// errorLog582 returns root's error log lines; none when it does not exist.
func errorLog582(t *testing.T, root string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".aur-curator", "errors.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// failingLastSuccess582 is a build store whose last success cannot be read.
type failingLastSuccess582 struct {
	*mockBuildStore
}

func (failingLastSuccess582) GetLastSuccess(domain.PackageName) (*domain.Build, error) {
	return nil, errors.New("build.json: permission denied")
}

// TestBuildGateStatusFailureLogged582: a failed git status skips the
// uncommitted-changes question and is written to the error log; a
// successful one writes nothing.
func TestBuildGateStatusFailureLogged582(t *testing.T) {
	for _, tc := range []struct {
		name string
		gp   gateGit
		want string
	}{
		{"failed", gateGit{statusErr: errors.New("index unreadable")},
			"yay: git status before Build failed; uncommitted changes not checked: index unreadable"},
		{"clean", gateGit{status: &git.RepositoryStatus{Clean: true}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.gp.mockGitProvider = &mockGitProvider{}
			_, cmd := NewBuildGate(deps.Dependencies{Git: tc.gp, Config: domain.WorkspaceConfig{RootPath: root}}).Start("yay")
			cmd()
			lines := errorLog582(t, root)
			switch {
			case tc.want == "" && len(lines) != 0:
				t.Fatalf("errors.log: %q, want nothing", lines)
			case tc.want != "" && (len(lines) != 1 || !strings.Contains(lines[0], " [build] ") || !strings.HasSuffix(lines[0], tc.want)):
				t.Fatalf("errors.log: %q, want one [build] line ending %q", lines, tc.want)
			}
		})
	}
}

// TestBuildGateRebuildReadFailuresLogged582: a last success or a local
// HEAD that cannot be read skips the rebuild question (an ordinary build)
// and is written to the error log; never built writes nothing.
func TestBuildGateRebuildReadFailuresLogged582(t *testing.T) {
	built := map[domain.PackageName]*domain.Build{"yay": {ReviewedCommit: "abc"}}
	for _, tc := range []struct {
		name string
		bs   domain.BuildStore
		gp   gateGit
		want string
	}{
		{"last success unreadable", failingLastSuccess582{&mockBuildStore{}}, gateGit{head: "abc"},
			"yay: last successful build not read before Build; rebuild not checked: build.json: permission denied"},
		{"HEAD unreadable", &mockBuildStore{lastSuccess: built}, gateGit{headErr: errors.New("bad object HEAD")},
			"yay: local HEAD not read before Build; rebuild not checked: bad object HEAD"},
		{"never built", &mockBuildStore{}, gateGit{head: "abc"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.gp.mockGitProvider = &mockGitProvider{}
			eng := build.NewEngine(&mockBuilder{}, tc.bs, &mockArtStore{}, tc.gp, nil)
			g := gateAt("yay", buildGateRebuildChecking)
			g.deps = deps.Dependencies{Git: tc.gp, BuildEngine: eng, Config: domain.WorkspaceConfig{RootPath: root}}
			msg := g.rebuildCheckCmd()().(buildGateRebuildMsg)
			if msg.verified {
				t.Fatal("a failed read verified the last success")
			}
			lines := errorLog582(t, root)
			switch {
			case tc.want == "" && len(lines) != 0:
				t.Fatalf("errors.log: %q, want nothing", lines)
			case tc.want != "" && (len(lines) != 1 || !strings.Contains(lines[0], " [build] ") || !strings.HasSuffix(lines[0], tc.want)):
				t.Fatalf("errors.log: %q, want one [build] line ending %q", lines, tc.want)
			}
		})
	}
}

package screens

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/errorlog"
	"github.com/pramod/aur-curator/internal/git"
)

// failingDiff597 is a Git whose Diff fails.
type failingDiff597 struct{ fakeGitProvider }

func (failingDiff597) Diff(context.Context, domain.PackageName) (*git.GitDiff, error) {
	return nil, errors.New("not a git repository")
}

// A failed load is written to the error log as "<pkg>: <error>" (#597).
func TestFailedLoadLogged597(t *testing.T) {
	for _, tt := range []struct {
		name string
		git  git.Provider
		want string
	}{
		{"no Git", nil, "[detail] foo: git not configured"},
		{"Diff fails", failingDiff597{}, "[detail] foo: not a git repository"},
	} {
		root := t.TempDir()
		d := deps.Dependencies{Git: tt.git}
		d.Config.RootPath = root
		m := NewPackageDetailModel(d)
		m.pkgName = "foo"
		msg := m.loadDetailCmd()().(detailLoadedMsg)
		if msg.err == nil {
			t.Fatalf("%s: the load did not fail", tt.name)
		}
		log, err := os.ReadFile(errorlog.Path(root))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if !strings.Contains(string(log), tt.want) {
			t.Errorf("%s: errors.log:\n%s", tt.name, log)
		}
	}
}

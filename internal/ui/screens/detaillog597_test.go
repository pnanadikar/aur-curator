package screens

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// failingDiff597 is a Git whose Diff fails.
type failingDiff597 struct{ fakeGitProvider }

func (failingDiff597) Diff(context.Context, domain.PackageName) (*git.GitDiff, error) {
	return nil, errors.New("not a git repository")
}

// A failed load is written to the error log, naming the package (#597,
// #607).
func TestFailedLoadLogged597(t *testing.T) {
	for _, tt := range []struct {
		name string
		git  git.Provider
		want string
	}{
		{"no Git", nil, "[detail] package details not read cause=git not configured err=git not configured pkg=foo"},
		{"Diff fails", failingDiff597{}, "[detail] package details not read cause=not a git repository err=not a git repository pkg=foo"},
	} {
		root := openLog601(t)
		d := deps.Dependencies{Git: tt.git}
		d.Config.RootPath = root
		m := NewPackageDetailModel(d)
		m.pkgName = "foo"
		msg := m.loadDetailCmd(context.Background())().(detailLoadedMsg)
		if msg.err == nil {
			t.Fatalf("%s: the load did not fail", tt.name)
		}
		if log := errorLog601(t, root); !strings.Contains(log, tt.want) {
			t.Errorf("%s: error log:\n%s", tt.name, log)
		}
	}
}

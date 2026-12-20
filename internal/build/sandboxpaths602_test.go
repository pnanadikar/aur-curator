package build

import (
	"reflect"
	"testing"

	"github.com/pramod/aur-curator/internal/sandbox"
)

// TestSandboxPaths602 pins what a build, its self-test and the Confirm
// inspector hide besides rootPath: the config file and repositoryPath
// are masked, and the self-test proves the config file unreadable. The
// logs have no mask: they are under rootPath, which the self-test's
// chain check covers (#602). A config file or repository under /etc
// makes the masks matter, as they would on a real system.
func TestSandboxPaths602(t *testing.T) {
	paths := SandboxPaths{
		RootPath:       "/srv/aur",
		RepositoryPath: "/etc/repo",
		ConfigFile:     "/etc/aur-curator.jsonc",
		Helper:         "/usr/bin/aur-curator",
		Home:           "/home/u",
	}
	want := []sandbox.Mask{
		{Path: "/etc/aur-curator.jsonc"},
		{Path: "/etc/repo", Dir: true},
	}

	b := NewMakepkgBuilder(paths)
	for _, network := range []bool{false, true} {
		if got := b.policy("/srv/aur/.aur-curator/builds/b1/work/src", nil, network).Masks; !reflect.DeepEqual(got, want) {
			t.Errorf("build policy (network %v) masks = %+v, want %+v", network, got, want)
		}
	}
	if got := (ArchiveInspector{Paths: paths}).policy("/srv/aur/.aur-curator/builds/b1").Masks; !reflect.DeepEqual(got, want) {
		t.Errorf("inspector masks = %+v, want %+v", got, want)
	}

	tg := b.targets()
	if want := []string{"/etc/aur-curator.jsonc"}; !reflect.DeepEqual(tg.Hidden, want) {
		t.Errorf("self-test hidden = %q, want %q", tg.Hidden, want)
	}
	if tg.RootPath != "/srv/aur" || tg.RepositoryPath != "/etc/repo" {
		t.Errorf("self-test targets = %+v, want rootPath /srv/aur and repositoryPath /etc/repo", tg)
	}
}

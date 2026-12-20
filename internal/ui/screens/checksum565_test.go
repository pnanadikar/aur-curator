package screens

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pramod/aur-curator/internal/deps"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/store"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// #565 — the Confirm modal and the Artifacts tab show the package file's
// SHA-256, read with its inspection, and warn when it is not the one the
// build recorded.

func sha256Hex(content string) string {
	s := sha256.Sum256([]byte(content))
	return hex.EncodeToString(s[:])
}

// writeArtifactFile writes a build's package file and returns its
// SHA-256.
func writeArtifactFile(t *testing.T, paths *store.StorePaths, id domain.BuildID, name, content string) string {
	t.Helper()
	dir := paths.BuildArtifactsDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return sha256Hex(content)
}

func TestFileChecksum565(t *testing.T) {
	missing := &fs.PathError{Op: "open", Path: "/r/builds/b/a.pkg", Err: fs.ErrNotExist}
	for _, tc := range []struct {
		name         string
		record       string
		insp         []artifactInspection
		sum, warning string
	}{
		{"no inspection", "rec", nil, "rec", ""},
		{"no inspection or record", "", nil, "", ""},
		{"matches", "abc", []artifactInspection{{sum: "abc"}}, "abc", ""},
		{"differs", "abc", []artifactInspection{{sum: "def"}}, "def", notTheBuiltFile},
		{"no record", "", []artifactInspection{{sum: "def"}}, "def", notTheBuiltFile},
		{"unreadable path error", "abc", []artifactInspection{{sumErr: errors.Join(errors.New("read x"), missing)}}, "", "⚠ cannot read the file: file does not exist"},
		{"unreadable other error", "abc", []artifactInspection{{sumErr: errors.New("boom\nagain")}}, "", "⚠ cannot read the file: boom again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum, warning := fileChecksum(domain.Artifact{Checksum: tc.record}, tc.insp, 0)
			if sum != tc.sum || warning != tc.warning {
				t.Errorf("got (%q, %q), want (%q, %q)", sum, warning, tc.sum, tc.warning)
			}
		})
	}
}

// TestInspectArtifactsChecksum565: the file's checksum is read with its
// inspection; a file that cannot be read is logged.
func TestInspectArtifactsChecksum565(t *testing.T) {
	root := openLog601(t)
	paths := store.NewStorePaths(root)
	want := writeArtifactFile(t, paths, "b1", "a.pkg", "a")
	d := deps.Dependencies{Inspector: &fakeInspector{}, Config: domain.WorkspaceConfig{RootPath: root}}
	got := inspectArtifacts(context.Background(), d, "x", []domain.Artifact{{BuildID: "b1", Filename: "a.pkg"}, {BuildID: "b1", Filename: "gone.pkg"}})
	if len(got) != 2 || got[0].sum != want || got[0].sumErr != nil {
		t.Fatalf("present file: %+v", got)
	}
	if got[1].sumErr == nil || !errors.Is(got[1].sumErr, fs.ErrNotExist) {
		t.Fatalf("missing file: %+v", got[1])
	}
	if log := errorLog601(t, root); !strings.Contains(log, "[inspect] checksum not computed ") || !strings.Contains(log, " file=gone.pkg") ||
		!strings.Contains(log, " pkg=x") {
		t.Errorf("error log %q", log)
	}
}

// TestConfirmGateChecksum565: a package file changed after the build
// shows its own checksum and the warning, and y stays available; a
// missing one says why.
func TestConfirmGateChecksum565(t *testing.T) {
	const name = "yay-1-1-x86_64.pkg.tar.zst"
	d := confirmDeps(t, &fakeInspector{})
	paths := store.NewStorePaths(d.Config.RootPath)
	changed := writeArtifactFile(t, paths, "b2", name, "changed after the build")

	g := startConfirm(t, d)
	text := modalText(ansi.Strip(g.View()))
	if want := name + "\nsha256 " + changed + "\n" + notTheBuiltFile; !strings.Contains(text, want) {
		t.Errorf("modal lacks %q:\n%s", want, text)
	}
	if n := strings.Count(text, notTheBuiltFile); n != 1 {
		t.Errorf("%d warnings, want 1 (only the changed file):\n%s", n, text)
	}
	_, cmd, _ := g.Update(runeKey("y"))
	if msg, ok := cmd().(msgs.ConfirmRequestedMsg); !ok || msg.BuildID != "b2" {
		t.Fatalf("y with a changed file → %+v", msg)
	}

	if err := os.Remove(filepath.Join(paths.BuildArtifactsDir("b2"), name)); err != nil {
		t.Fatal(err)
	}
	text = modalText(ansi.Strip(startConfirm(t, d).View()))
	if want := name + "\n⚠ cannot read the file: no such file or directory"; !strings.Contains(text, want) {
		t.Errorf("modal lacks %q:\n%s", want, text)
	}
}

// TestArtifactsTabChecksum565: the tab shows the file's checksum, and the
// warning under it when it differs from the record.
func TestArtifactsTabChecksum565(t *testing.T) {
	arts := []domain.Artifact{
		{Filename: "a-1-1-any.pkg.tar.zst", Architecture: "any", Version: "1-1", Checksum: "abc"},
		{Filename: "b-1-1-any.pkg.tar.zst", Architecture: "any", Version: "1-1", Checksum: "abc"},
	}
	view := ansi.Strip(renderArtifactsView(false, arts, nil, "", []artifactInspection{{sum: "abc"}, {sum: "def"}}))
	for _, want := range []string{
		"  1. a-1-1-any.pkg.tar.zst (any) 1-1\n     Checksum: abc\n     Nothing with special power.\n",
		"  2. b-1-1-any.pkg.tar.zst (any) 1-1\n     Checksum: def\n     " + notTheBuiltFile + "\n     Nothing with special power.\n",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

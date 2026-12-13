package jsonstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/store"
)

// readString returns the content of path, failing the test on error.
func readString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// dirNames returns the names in dir, failing the test on error.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestWriteFileAtomicReplacesContent: the new content is in place, the
// file is 0600, and no temporary file remains (#546).
func TestWriteFileAtomicReplacesContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.json")
	for _, content := range []string{"old\n", "new\n"} {
		if err := writeFileAtomic(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if got := readString(t, path); got != "new\n" {
		t.Errorf("content %q, want %q", got, "new\n")
	}
	wantMode(t, path, 0o600)
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "review.json" {
		t.Errorf("directory holds %v, want only review.json", names)
	}
}

// TestWriteFileAtomicReplacesTheFile: the old file is replaced, not
// rewritten in place. A hard link to it keeps the old content, as an open
// reader would; a write into the file would change both (#546).
func TestWriteFileAtomicReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "build.json")
	if err := writeFileAtomic(path, []byte("old\n")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "old-link")
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	if got := readString(t, link); got != "old\n" {
		t.Errorf("old file now holds %q: it was rewritten in place, not replaced", got)
	}
	if got := readString(t, path); got != "new\n" {
		t.Errorf("content %q, want %q", got, "new\n")
	}
}

// TestWriteFileAtomicFailureLeavesNoTemp: when the rename fails (the path
// is a non-empty directory), the error is returned, the path is unchanged,
// and the temporary file is removed (#546).
func TestWriteFileAtomicFailureLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "review.json")
	if err := os.Mkdir(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new\n")); err == nil {
		t.Fatal("writeFileAtomic over a non-empty directory succeeded")
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "review.json" {
		t.Errorf("directory holds %v, want only review.json (no temporary file)", names)
	}
	if got := readString(t, filepath.Join(path, "keep")); got != "x" {
		t.Errorf("existing content changed to %q", got)
	}
}

// TestWriteFileAtomicMissingDir: with no directory there is nothing to
// write into; the error is returned and nothing is created.
func TestWriteFileAtomicMissingDir(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileAtomic(filepath.Join(dir, "missing", "review.json"), []byte("new\n")); err == nil {
		t.Fatal("writeFileAtomic into a missing directory succeeded")
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Errorf("directory holds %v, want nothing", names)
	}
}

// TestStoreSavesReplaceRecords: every store save replaces its record file
// rather than rewriting it (#546): a hard link to the first record keeps
// its content after the second save.
func TestStoreSavesReplaceRecords(t *testing.T) {
	paths := store.NewStorePaths(t.TempDir())
	rs := NewReviewStore(paths)
	bs := NewBuildStore(paths)
	as := NewArtifactStore(paths)

	cases := []struct {
		name string
		path string
		save func(id string) error
	}{
		{"review", mustPath(paths.ReviewPath("yay")), func(id string) error {
			return rs.Save("yay", &domain.Review{ID: domain.ReviewID(id), PackageName: "yay"})
		}},
		{"build", mustPath(paths.BuildPath("yay")), func(id string) error {
			return bs.Save("yay", &domain.Build{ID: domain.BuildID(id)})
		}},
		{"last success", mustPath(paths.LastSuccessBuildPath("yay")), func(id string) error {
			return bs.SaveLastSuccess("yay", &domain.Build{ID: domain.BuildID(id)})
		}},
		{"artifact", paths.ArtifactPath("a1"), func(id string) error {
			return as.Save("a1", &domain.Artifact{ID: "a1", PackageName: domain.PackageName(id)})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.save("first"); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(t.TempDir(), "old-link")
			if err := os.Link(c.path, link); err != nil {
				t.Fatal(err)
			}
			if err := c.save("second"); err != nil {
				t.Fatal(err)
			}
			if got := readString(t, link); !strings.Contains(got, "first") || strings.Contains(got, "second") {
				t.Errorf("old record now holds %q: it was rewritten in place, not replaced", got)
			}
			if got := readString(t, c.path); !strings.Contains(got, "second") {
				t.Errorf("record holds %q, want the second save", got)
			}
		})
	}
}

// TestArtifactDeleteRemovesLeftoverTemp: a temporary file left by a killed
// save does not stop Delete from removing the artifact's directory, and
// Delete leaves other files alone (#546).
func TestArtifactDeleteRemovesLeftoverTemp(t *testing.T) {
	paths := store.NewStorePaths(t.TempDir())
	as := NewArtifactStore(paths)
	if err := as.Save("a1", &domain.Artifact{ID: "a1", PackageName: "yay"}); err != nil {
		t.Fatal(err)
	}
	dir := paths.ArtifactDir("a1")
	if err := os.WriteFile(filepath.Join(dir, ".artifact.json.tmp-123456"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := as.Delete("a1"); err != nil {
		t.Fatalf("Delete with a leftover temporary file: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("artifact directory still there (stat: %v)", err)
	}

	// A file that is not a temporary file of the record stays: the
	// directory is then not empty, and Delete reports it.
	if err := as.Save("a2", &domain.Artifact{ID: "a2", PackageName: "yay"}); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(paths.ArtifactDir("a2"), "notes.txt")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := as.Delete("a2"); err == nil {
		t.Error("Delete removed a directory holding a file it did not write")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("unrelated file removed: %v", err)
	}
}

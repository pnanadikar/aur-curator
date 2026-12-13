package publish

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// Tests for #561: before Publish touches the repository, each package
// file's SHA-256 must match the one its artifact record took at build
// time; a mismatch, or a record with none, refuses the publish.

// sha256Of is the hex SHA-256 of data: what an artifact record holds for
// a file with that content.
func sha256Of(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// recordChecksums gives each artifact whose file exists in buildDir the
// checksum of that file, as the build records it.
func recordChecksums(t *testing.T, buildDir string, arts []domain.Artifact) {
	t.Helper()
	for i := range arts {
		data, err := os.ReadFile(filepath.Join(buildDir, arts[i].Filename))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		arts[i].Checksum = sha256Of(data)
	}
}

// changeBuiltFile rewrites a package file in the publisher's build
// directory after its record was taken.
func changeBuiltFile(t *testing.T, p *impl, name, content string) {
	t.Helper()
	path := filepath.Join(p.workspaceDir, ".aur-curator", "builds", "build-379", name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// wantRefused checks err is #561's refusal naming name.
func wantRefused(t *testing.T, err error, name string) {
	t.Helper()
	if err == nil {
		t.Fatal("Publish succeeded, want it refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, name+" is not the file that was built") || !strings.Contains(msg, "remedy: rebuild, Confirm, Publish") {
		t.Errorf("error = %q, want the #561 refusal naming %s", msg, name)
	}
}

// TestPublish561_Verified: files that match their records publish as
// before.
func TestPublish561_Verified(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("built-a")},
		artifactFile{pkgB, []byte("built-b")},
	)
	if err := p.Publish(context.Background(), "mypkg"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	assertContent(t, filepath.Join(repo, pkgA), []byte("built-a"))
	assertContent(t, filepath.Join(repo, pkgB), []byte("built-b"))
}

// TestPublish561_Mismatch: one file changed after its record was taken:
// the publish is refused, naming it, and the repository is untouched: the
// other file is not copied, the old file not backed up, repo-add not run.
func TestPublish561_Mismatch(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch",
		artifactFile{pkgA, []byte("built-a")},
		artifactFile{pkgB, []byte("built-b")},
	)
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("published-a"))
	changeBuiltFile(t, p, pkgB, "damaged-b")

	wantRefused(t, p.Publish(context.Background(), "mypkg"), pkgB)
	assertContent(t, filepath.Join(repo, pkgA), []byte("published-a"))
	assertRepoNames(t, repo, pkgA)
}

// TestPublish561_MismatchUnchangedPath: the repository already holds the
// changed content under that name, so place would only set its mode:
// still refused, since the file is not the one that was built.
func TestPublish561_MismatchUnchangedPath(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch", artifactFile{pkgA, []byte("built-a")})
	changeBuiltFile(t, p, pkgA, "damaged-a")
	writeRepoFile(t, filepath.Join(repo, pkgA), []byte("damaged-a"))

	wantRefused(t, p.Publish(context.Background(), "mypkg"), pkgA)
	assertRepoNames(t, repo, pkgA)
}

// TestPublish561_EmptyChecksum: a record with no checksum cannot be
// checked, so it is refused too.
func TestPublish561_EmptyChecksum(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch", artifactFile{pkgA, []byte("built-a")})
	store := p.artifactStore.(*fakeArtifactStoreForPublish)
	store.artifacts[0].Checksum = ""

	wantRefused(t, p.Publish(context.Background(), "mypkg"), pkgA)
	assertRepoNames(t, repo)
}

// TestPublish561_Unreadable: a file that cannot be read is an error that
// says so, not a mismatch, and the repository is untouched.
func TestPublish561_Unreadable(t *testing.T) {
	t.Parallel()
	p, repo := newPublisher379(t, "touch", artifactFile{pkgA, []byte("built-a")})
	path := filepath.Join(p.workspaceDir, ".aur-curator", "builds", "build-379", pkgA)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil { // stats, but cannot be read
		t.Fatal(err)
	}

	err := p.Publish(context.Background(), "mypkg")
	if err == nil || !strings.Contains(err.Error(), "publish: read ") || strings.Contains(err.Error(), "not the file that was built") {
		t.Fatalf("error = %v, want a read error", err)
	}
	assertRepoNames(t, repo)
}

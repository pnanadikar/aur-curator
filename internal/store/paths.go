// Package store names every path under a workspace's .aur-curator/
// directory: the per-package review, build and artifact records, build
// logs and the workspace's logs. The JSON stores themselves are in
// internal/store/json.
package store

import (
	"fmt"
	"path/filepath"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/pkgname"
)

// StorePaths is the single owner of all .aur-curator/ path
// construction. No store or engine should construct these paths
// independently.
type StorePaths struct {
	workspace string
}

// NewStorePaths constructs a StorePaths rooted at workspace.
func NewStorePaths(workspace string) *StorePaths {
	return &StorePaths{workspace: workspace}
}

// RootPath returns the workspace root used to construct all paths.
func (p *StorePaths) RootPath() string {
	return p.workspace
}

// Per-package data: <workspace>/.aur-curator/packages/<pkg>/

// PackagesDir returns the workspace-level packages directory.
func (p *StorePaths) PackagesDir() string {
	return filepath.Join(p.workspace, ".aur-curator", "packages")
}

// PackageDir returns the per-package data directory. The name is checked
// against the AUR's rule first (pkgname.Check, #504): every store path for
// a package goes through here, so no name can reach outside PackagesDir.
func (p *StorePaths) PackageDir(pkg domain.PackageName) (string, error) {
	if err := pkgname.Check(string(pkg)); err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	return filepath.Join(p.PackagesDir(), string(pkg)), nil
}

// packageFile returns the path of file in pkg's data directory.
func (p *StorePaths) packageFile(pkg domain.PackageName, file string) (string, error) {
	dir, err := p.PackageDir(pkg)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, file), nil
}

// ReviewPath returns the path to a package's review.json file.
func (p *StorePaths) ReviewPath(pkg domain.PackageName) (string, error) {
	return p.packageFile(pkg, "review.json")
}

// BuildPath returns the path to a package's build.json file.
func (p *StorePaths) BuildPath(pkg domain.PackageName) (string, error) {
	return p.packageFile(pkg, "build.json")
}

// LastSuccessBuildPath returns the path to a package's last-success.json file.
func (p *StorePaths) LastSuccessBuildPath(pkg domain.PackageName) (string, error) {
	return p.packageFile(pkg, "last-success.json")
}

// Imports in progress: <workspace>/.aur-curator/importing/<pkg>/

// ImportingRoot returns the directory that holds the Imports in progress.
func (p *StorePaths) ImportingRoot() string {
	return filepath.Join(p.workspace, ".aur-curator", "importing")
}

// ImportingDir returns the directory an Import of pkg works in until it
// moves the finished repository into the workspace (#629). The name is
// checked as in PackageDir.
func (p *StorePaths) ImportingDir(pkg domain.PackageName) (string, error) {
	if err := pkgname.Check(string(pkg)); err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	return filepath.Join(p.ImportingRoot(), string(pkg)), nil
}

// Removals in progress: <workspace>/.aur-curator/removing/<pkg>/

// RemovingRoot returns the directory that holds the clones of packages
// whose removal has not finished (#630).
func (p *StorePaths) RemovingRoot() string {
	return filepath.Join(p.workspace, ".aur-curator", "removing")
}

// RemovingDir returns where Remove keeps pkg's clone until the removal has
// finished. The name is checked as in PackageDir.
func (p *StorePaths) RemovingDir(pkg domain.PackageName) (string, error) {
	if err := pkgname.Check(string(pkg)); err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	return filepath.Join(p.RemovingRoot(), string(pkg)), nil
}

// Workspace-level data

// ArtifactsDir returns the workspace-level artifacts directory.
func (p *StorePaths) ArtifactsDir() string {
	return filepath.Join(p.workspace, ".aur-curator", "artifacts")
}

// ArtifactDir returns the directory for a specific artifact.
func (p *StorePaths) ArtifactDir(id domain.ArtifactID) string {
	return filepath.Join(p.ArtifactsDir(), string(id))
}

// ArtifactPath returns the path to an artifact's artifact.json file.
func (p *StorePaths) ArtifactPath(id domain.ArtifactID) string {
	return filepath.Join(p.ArtifactDir(id), "artifact.json")
}

// BuildsDir returns the workspace-level builds directory.
func (p *StorePaths) BuildsDir() string {
	return filepath.Join(p.workspace, ".aur-curator", "builds")
}

// BuildLogPath returns the path to a build's build.log file.
func (p *StorePaths) BuildLogPath(id domain.BuildID) string {
	return filepath.Join(p.BuildsDir(), string(id), "build.log")
}

// BuildArtifactsDir returns the directory for a build's artifact binaries.
func (p *StorePaths) BuildArtifactsDir(id domain.BuildID) string {
	return filepath.Join(p.BuildsDir(), string(id))
}

// BuildWorkDir returns a build's workspace: the directory the package is
// cloned into (under "src") and built in. It lives inside the build's own
// directory, so whatever removes that directory (a newer build's purge,
// remove, check's orphan sweep) removes the workspace with it (#307).
func (p *StorePaths) BuildWorkDir(id domain.BuildID) string {
	return filepath.Join(p.BuildArtifactsDir(id), "work")
}

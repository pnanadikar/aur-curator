package ui

import (
	"context"
	"errors"
	"strings"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/trace"
)

// unknown is an activity field whose value could not be read: the change
// happened, so its record is written, and says what it could not say.
const unknown = "unknown"

// buildFiles returns a build's version and its package files (comma
// separated, in the build's order), from its artifact records, for the
// build's and Publish's activity records (domain.md § Workspace → Logs,
// #609). An artifact that cannot be read leaves both unknown; the read's
// error goes to the debug log, not the error log: the change itself
// succeeded.
func (a App) buildFiles(ctx context.Context, b *domain.Build) (version, files string) {
	if a.deps.ArtifactDB == nil {
		return unknown, unknown
	}
	names := make([]string, 0, len(b.ArtifactIDs))
	for _, id := range b.ArtifactIDs {
		art, err := a.deps.ArtifactDB.Get(id)
		if err == nil && art == nil {
			err = errors.New("no artifact record")
		}
		if err != nil {
			trace.Log(ctx, "activity", "read", "artifact", "artifact_id", string(id), "status", "failed", "error", err.Error())
			return unknown, unknown
		}
		if version == "" {
			version = art.Version
		}
		names = append(names, art.Filename)
	}
	return version, strings.Join(names, ", ")
}

// buildActivity is a successful build's activity record's fields after
// local_commits: what was built, from which commit, and with which
// network (#609).
func (a App) buildActivity(ctx context.Context, b *domain.Build, localCommits string) []string {
	version, files := a.buildFiles(ctx, b)
	network := unknown
	if a.deps.BuildEngine != nil {
		network = boolText(a.deps.BuildEngine.Network(b.PackageName))
	}
	return []string{
		"build_id", string(b.ID),
		"status", string(b.Status),
		"version", version,
		"commit", b.ReviewedCommit,
		"local_commits", localCommits,
		"network", network,
		"files", files,
	}
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// headReader is the git read headText needs.
type headReader interface {
	LocalHeadCommit(ctx context.Context, pkg domain.PackageName) (string, error)
}

// headText is pkg's local master HEAD for an activity record, or unknown
// when it cannot be read (#609).
func headText(ctx context.Context, g headReader, pkg domain.PackageName) string {
	head, err := g.LocalHeadCommit(ctx, pkg)
	if err != nil || head == "" {
		if err != nil {
			trace.Log(ctx, "activity", "read", "head", "status", "failed", "error", err.Error())
		}
		return unknown
	}
	return head
}

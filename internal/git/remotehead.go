package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pramod/aur-curator/internal/domain"
)

// upstreamMasterRef is the AUR branch a Fetch updates and Review reads
// (as upstream/master); the AUR accepts no other branch.
const upstreamMasterRef = "refs/heads/master"

// ErrNoUpstreamMaster is an answer from the AUR remote with no master:
// a name the AUR never had answers as an empty repository (#442).
var ErrNoUpstreamMaster = errors.New("the AUR remote has no master")

// UpstreamHead returns the commit the AUR remote's master points at now,
// without fetching: `git ls-remote upstream refs/heads/master` in the
// package's repository (workflow.md § AUR Commit, #442). Nothing local
// changes, upstream/master included. The call is a network request: the
// caller bounds it with ctx, and cancelling ctx stops git and its child
// processes (ExecRunner). An answer with no master is ErrNoUpstreamMaster.
func (p *provider) UpstreamHead(ctx context.Context, packageName domain.PackageName) (string, error) {
	repo, err := p.repoPath(ctx, packageName)
	if err != nil {
		return "", fmt.Errorf("resolve repository %q: %w", packageName, err)
	}

	out, err := p.runner.Run(ctx, repo, "ls-remote", "upstream", upstreamMasterRef)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == upstreamMasterRef {
			return fields[0], nil
		}
	}
	return "", ErrNoUpstreamMaster
}

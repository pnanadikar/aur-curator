package screens

import (
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
)

// reviewLoadedMsg carries the result of loadReviewCmd: the snapshot's
// review and the diff of its stored range (#404). A non-nil err
// leaves diff/review at their zero values — callers must check err
// before touching either field. upstreamVersion is filled only for the
// reload after a refusal (#399), and is "" when it cannot be read.
type reviewLoadedMsg struct {
	diff            git.GitDiff
	review          *domain.Review
	err             error
	upstreamVersion string
	// seq is the load this result belongs to: a result from an earlier
	// snapshot's load is dropped (#404).
	seq int
}

func (m reviewLoadedMsg) GetReview() *domain.Review { return m.review }
func (m reviewLoadedMsg) GetDiff() git.GitDiff      { return m.diff }
func (m reviewLoadedMsg) GetErr() error             { return m.err }

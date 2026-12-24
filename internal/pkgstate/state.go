package pkgstate

import (
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/lifecycle"
)

// Unknown says why a snapshot's state could not be derived: the read the
// derivation needed, and its error. The zero value means the state is
// known. Unknown is a display of a failed read, not a lifecycle state,
// and nothing is stored (domain.md § Package → Lifecycle).
type Unknown struct {
	Read Read
	Err  error
}

// IsUnknown reports whether the state is unknown.
func (u Unknown) IsUnknown() bool {
	return u.Read != ReadNone
}

// State derives the package's lifecycle state with lifecycle.DeriveState
// when every read the derivation uses succeeded. Which reads it uses
// depends on the review (developer-guide.md § State and Unknown):
//
//	none, Pending or Rejected   the review
//	Approved                    the review, the merge check
//	Approved and merged         the review, the merge check, master HEAD,
//	                            the last success
//
// When one of those failed, the state is unknown: State returns "" and
// the first such read in read order. A failed read the derivation does
// not use (HEAD, with a Pending review) leaves the state known.
func (s Snapshot) State() (lifecycle.State, Unknown) {
	if s.ReviewErr != nil {
		return "", Unknown{ReadReview, s.ReviewErr}
	}
	if s.Review != nil && s.Review.Status == domain.ReviewApproved {
		if s.MergeErr != nil {
			return "", Unknown{ReadMerge, s.MergeErr}
		}
		if s.IsMerged {
			if s.HeadErr != nil {
				return "", Unknown{ReadHead, s.HeadErr}
			}
			if s.LastSuccessErr != nil {
				return "", Unknown{ReadLastSuccess, s.LastSuccessErr}
			}
		}
	}
	in := lifecycle.Inputs{
		HasReview:   s.Review != nil,
		IsMerged:    s.IsMerged,
		HeadCommit:  s.Head,
		LastSuccess: s.LastSuccess,
	}
	if s.Review != nil {
		in.ReviewStatus = s.Review.Status
	}
	return lifecycle.DeriveState(in), Unknown{}
}

// NextBuildCommit is the commit the package's next build would use, as far
// as the snapshot can say (#650): the reviewed commit while its review is
// Pending or Approved and it is not merged yet, else local master HEAD,
// which is what Build builds. "" with known true means there is nothing to
// build: a first review that was rejected, or no review, leaves master
// empty. known is false when a read it depends on failed.
func (s Snapshot) NextBuildCommit() (commit string, known bool) {
	switch {
	case s.ReviewErr != nil, s.MergeErr != nil:
		return "", false
	case s.Review == nil:
		return "", true
	case !s.IsMerged && s.Review.Status != domain.ReviewRejected:
		return s.Review.UpstreamCommit, true
	case !s.IsMerged && s.Review.BaseCommit == "":
		return "", true
	}
	return s.Head, s.HeadErr == nil
}

package ui

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

// publisher628 is a Publisher that fails with err.
type publisher628 struct{ err error }

func (p publisher628) Publish(context.Context, string) error { return p.err }

// TestPublishCancelled628: a cancelled Publish is reported as cancelled and
// leaves the build unmarked; any other error is a failure.
func TestPublishCancelled628(t *testing.T) {
	for _, tt := range []struct {
		name      string
		err       error
		cancelled bool
	}{
		{"cancelled", fmt.Errorf("stopped before repo-add: %w", context.Canceled), true},
		{"failed", errors.New("repo-add failed"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ls := &domain.Build{ID: "b1", Status: domain.BuildSuccess, Confirmed: true, ReviewedCommit: "abc123"}
			a := App{deps: Dependencies{BuildDB: &mirrorTrackingBuildStore{lastSuccess: ls}, Git: &fakeGitProviderOps{}, Publisher: publisher628{tt.err}}}

			msg := a.executeOperation(Operation{ID: "yay", Kind: OpPublish, Pkg: "yay", TraceCtx: context.Background()})()
			got, cancelled := msg.(msgs.OperationCancelledMsg)
			if cancelled != tt.cancelled {
				t.Fatalf("got %#v, cancelled want %v", msg, tt.cancelled)
			}
			if cancelled && got.OpID != "yay" {
				t.Errorf("OpID = %q, want yay", got.OpID)
			}
			if _, failed := msg.(msgs.OperationFailedMsg); failed == tt.cancelled {
				t.Errorf("got %#v, failed want %v", msg, !tt.cancelled)
			}
			if ls.Published {
				t.Error("the build is marked Published")
			}
		})
	}
}

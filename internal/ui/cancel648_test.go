package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pramod/aur-curator/internal/applog/applogtest"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/trace"
	"github.com/pramod/aur-curator/internal/ui/msgs"
	"github.com/pramod/aur-curator/internal/ui/screens"
)

// ctxGit648 is a git provider whose reads fail once their context is
// cancelled, as real git's do.
type ctxGit648 struct{ *fakeGitProviderOps }

func (ctxGit648) LocalHeadCommit(ctx context.Context, _ domain.PackageName) (string, error) {
	return "abc123", ctx.Err()
}

// TestCancelledOpReload648: after the user cancels an operation, the
// Dashboard's reload of its package is not cancelled with it, whether the
// result is a cancel or a failure (#632), and keeps the operation's trace.
func TestCancelledOpReload648(t *testing.T) {
	const pkg = domain.PackageName("paru") // Package Details shows another
	for _, tc := range []struct {
		name   string
		kind   OperationKind
		result func(context.Context) tea.Msg
	}{
		{"cancelled", OpFetch, func(ctx context.Context) tea.Msg {
			return msgs.OperationCancelledMsg{OpID: string(pkg), TraceCtx: ctx}
		}},
		{"reported as failed", OpBuild, func(ctx context.Context) tea.Msg {
			return msgs.OperationFailedMsg{OpID: string(pkg), Kind: "build", Err: errors.New("cancelled, but its record was not restored"), TraceCtx: ctx}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := app404(t)
			a.deps.Git = ctxGit648{&fakeGitProviderOps{}}
			a = updateApp(t, a, screens.PackagesLoadedMsg{Packages: []domain.PackageName{pkg}, TraceCtx: context.Background()})
			ctx, cancel := context.WithCancel(trace.Start(context.Background(), "op648"))
			defer cancel()
			a.ops.Enqueue(Operation{ID: string(pkg), Kind: tc.kind, Pkg: pkg, TraceCtx: ctx})
			a, _ = a.drainQueueCmd()
			cancel() // ^T

			a, cmd := updateCmd545(t, a, tc.result(ctx))
			loads := 0
			for _, m := range run404(cmd) {
				if _, ok := m.(msgs.SnapshotWantedMsg); !ok {
					continue
				}
				var load tea.Cmd
				a, load = updateCmd545(t, a, m)
				for _, l := range loaded404(run404(load)) {
					loads++
					if l.Snapshot.HeadErr != nil || l.Snapshot.Head != "abc123" {
						t.Errorf("reload read head %q, %v; want it read", l.Snapshot.Head, l.Snapshot.HeadErr)
					}
					want, _ := trace.IDFromContext(ctx)
					if got, _ := trace.IDFromContext(l.TraceCtx); got != want {
						t.Errorf("reload's trace = %q, want the operation's %q", got, want)
					}
					a = updateApp(t, a, l)
				}
			}
			if loads != 1 {
				t.Errorf("%d reloads, want 1", loads)
			}
			for _, r := range applogtest.Errors(t, a.deps.Config.RootPath) {
				if strings.Contains(r.Str("err"), context.Canceled.Error()) {
					t.Errorf("error log has the cancel: %v", r)
				}
			}
		})
	}
}

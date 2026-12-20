package aurinfo

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/trace"
)

// TestBulkCheckNamesPackage605: under the Dashboard's trace, each
// package's local read and AUR commit lookup run with that package on
// the context, so their records name it (#605).
func TestBulkCheckNamesPackage605(t *testing.T) {
	ts := aurServer(t, map[string]string{"a": "1-1", "b": "1-1"})
	var mu sync.Mutex
	seen := map[string]domain.PackageName{}
	record := func(what string, ctx context.Context, pkg domain.PackageName) {
		mu.Lock()
		defer mu.Unlock()
		if got := domain.PackageName(trace.Fields(ctx).Pkg); got != pkg {
			seen[what+" "+string(pkg)] = got
		}
	}
	local := func(ctx context.Context, pkg domain.PackageName) (Local, error) {
		record("local", ctx, pkg)
		return Local{Commit: "c1", Version: "1-1"}, nil
	}
	heads := func(ctx context.Context, pkg domain.PackageName) (string, error) {
		record("head", ctx, pkg)
		return "c1", nil
	}
	ctx := trace.Start(context.Background(), "startup")
	res := NewClient(ts.URL, 5*time.Second, local, heads).BulkCheck(ctx, []domain.PackageName{"a", "b"})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	for call, got := range seen {
		t.Errorf("%s: context package %q, want the package", call, got)
	}
}

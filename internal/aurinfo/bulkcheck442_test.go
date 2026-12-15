package aurinfo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
)

// aurServer answers the AUR request with the given name → version.
func aurServer(t *testing.T, versions map[string]string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		resp := aurRPCResponse{Type: "info", Version: 5}
		for name, ver := range versions {
			resp.Results = append(resp.Results, aurResult{Name: name, Version: ver})
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// fixedLocal is a LocalResolver from a table; a package missing from it
// has no review.
func fixedLocal(locals map[domain.PackageName]Local) LocalResolver {
	return func(_ context.Context, pkg domain.PackageName) (Local, error) {
		l, ok := locals[pkg]
		if !ok {
			return Local{}, ErrNoReview
		}
		return l, nil
	}
}

// Staleness is decided by the commits; the versions are shown only
// (#442).
func TestBulkCheckDecidesByCommit442(t *testing.T) {
	boom := errors.New("could not resolve host")
	ts := aurServer(t, map[string]string{
		"same": "1.0-1", "moved": "2.0-1", "samever": "1.0-1", "computed": "1.0-1", "failing": "1.0-1", "noreview": "1.0-1",
	})
	locals := map[domain.PackageName]Local{
		"same":     {Commit: "c1", Version: "1.0-1"},
		"moved":    {Commit: "c1", Version: "1.0-1"},
		"samever":  {Commit: "c1", Version: "1.0-1"},
		"computed": {Commit: "c1", VersionErr: ErrVersionNotReadable},
		"failing":  {Commit: "c1", Version: "1.0-1"},
		"gone":     {Commit: "c1", Version: "1.0-1"},
	}
	var asked sync.Map
	heads := func(_ context.Context, pkg domain.PackageName) (string, error) {
		asked.Store(pkg, true)
		switch pkg {
		case "same":
			return "c1", nil
		case "failing":
			return "", boom
		}
		return "c2", nil
	}
	pkgs := []domain.PackageName{"same", "moved", "samever", "computed", "failing", "noreview", "gone"}
	res := NewClient(ts.URL, 5*time.Second, fixedLocal(locals), heads).BulkCheck(context.Background(), pkgs)
	if res.Err != nil || len(res.Pairs) != len(pkgs) {
		t.Fatalf("result %+v", res)
	}
	byPkg := map[domain.PackageName]VersionPair{}
	for i, p := range res.Pairs {
		if p.Pkg != pkgs[i] {
			t.Fatalf("pair %d is %s, want %s: order kept", i, p.Pkg, pkgs[i])
		}
		byPkg[p.Pkg] = p
	}

	check := func(pkg domain.PackageName, stale, sameVer bool) {
		t.Helper()
		p := byPkg[pkg]
		if p.AURStale != stale || p.SameVersion() != sameVer {
			t.Errorf("%s: stale %v, same version %v; want %v, %v (%+v)", pkg, p.AURStale, p.SameVersion(), stale, sameVer, p)
		}
	}
	check("same", false, true)
	check("moved", true, false)
	check("samever", true, true)   // a new commit with the same version: seen (#442)
	check("computed", true, false) // a computed version no longer stops the check
	check("failing", false, true)
	check("noreview", false, false)
	check("gone", false, false)

	if p := byPkg["moved"]; p.ReviewedCommit != "c1" || p.AURCommit != "c2" || p.AURVersion != "2.0-1" || p.LocalVersion != "1.0-1" {
		t.Errorf("moved: %+v", p)
	}
	if p := byPkg["failing"]; !errors.Is(p.AURCommitErr, boom) || p.AURCommit != "" {
		t.Errorf("failing: AURCommitErr %v, AURCommit %q; want the error, no commit", p.AURCommitErr, p.AURCommit)
	}
	if p := byPkg["noreview"]; !errors.Is(p.ReviewErr, ErrNoReview) {
		t.Errorf("noreview: ReviewErr %v", p.ReviewErr)
	}
	if p := byPkg["gone"]; !p.AURUnknown {
		t.Errorf("gone: not AURUnknown")
	}
	// A package not on the AUR, or with no reviewed commit, is not asked:
	// a deleted package's git repository stays.
	for _, pkg := range []domain.PackageName{"noreview", "gone"} {
		if _, ok := asked.Load(pkg); ok {
			t.Errorf("%s: its AUR commit was asked", pkg)
		}
	}
	if _, ok := asked.Load(domain.PackageName("same")); !ok {
		t.Error("same: its AUR commit was not asked")
	}
}

// At most remoteHeadConcurrency (4) calls run at once, each under its
// own remoteHeadTimeout (15 s), and all of them finish before BulkCheck
// returns.
func TestBulkCheckBoundsTheCalls442(t *testing.T) {
	if remoteHeadConcurrency != 4 || remoteHeadTimeout != 15*time.Second {
		t.Fatalf("concurrency %d, timeout %v; want 4 and 15s (workflow.md § AUR Commit)", remoteHeadConcurrency, remoteHeadTimeout)
	}
	const n = 12
	versions := map[string]string{}
	locals := map[domain.PackageName]Local{}
	var pkgs []domain.PackageName
	for i := range n {
		pkg := domain.PackageName(string(rune('a' + i)))
		pkgs = append(pkgs, pkg)
		versions[string(pkg)] = "1-1"
		locals[pkg] = Local{Commit: "c1", Version: "1-1"}
	}
	ts := aurServer(t, versions)

	var running, peak, done atomic.Int32
	var badDeadline atomic.Value
	heads := func(ctx context.Context, _ domain.PackageName) (string, error) {
		now := running.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > remoteHeadTimeout || time.Until(dl) < remoteHeadTimeout-5*time.Second {
			badDeadline.Store(dl)
		}
		time.Sleep(20 * time.Millisecond)
		running.Add(-1)
		done.Add(1)
		return "c1", nil
	}
	res := NewClient(ts.URL, 5*time.Second, fixedLocal(locals), heads).BulkCheck(context.Background(), pkgs)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := done.Load(); got != n {
		t.Fatalf("%d calls finished before BulkCheck returned, want %d", got, n)
	}
	if p := peak.Load(); p > remoteHeadConcurrency || p < 2 {
		t.Fatalf("peak %d calls at once, want 2..%d", p, remoteHeadConcurrency)
	}
	if dl := badDeadline.Load(); dl != nil {
		t.Fatalf("a call's deadline was %v, want about %v from its start", dl, remoteHeadTimeout)
	}
}

// A client made without a RemoteHeadResolver reports it for every package
// it would have asked, never "up to date".
func TestBulkCheckWithoutRemoteHead442(t *testing.T) {
	ts := aurServer(t, map[string]string{"yay": "1-1"})
	res := NewClient(ts.URL, 5*time.Second, fixedLocal(map[domain.PackageName]Local{"yay": {Commit: "c1"}}), nil).
		BulkCheck(context.Background(), []domain.PackageName{"yay"})
	if p := res.Pairs[0]; !errors.Is(p.AURCommitErr, ErrNoRemoteHeadResolver) || p.AURStale {
		t.Fatalf("%+v", p)
	}
}

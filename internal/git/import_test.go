package git

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

func TestImportPackageNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"resultcount":0,"version":5}`))
	}))
	defer ts.Close()

	p := &provider{
		catalog: &fakeCatalog{},
		runner:  &fakeRunner{},
		forge:   &fakeForge{},
		client: &http.Client{
			Transport: &roundTripper{fn: func(req *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"resultcount":0,"version":5}`))
				return w.Result(), nil
			}},
		},
	}

	err := p.Import(context.Background(), domain.PackageName("nonexistent"))
	if err == nil {
		t.Fatal("expected error for nonexistent package")
	}
	if !errors.Is(err, ErrPackageNotFound) {
		t.Fatalf("expected ErrPackageNotFound, got: %v", err)
	}
	msg := err.Error()
	if strings.Contains(msg, "Before retrying") {
		t.Fatal("package not found should not give cleanup guidance")
	}
}

type roundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt.fn(req)
}

// mockAUROk returns an httpDoer that responds with resultcount=1 for AUR RPC calls.
func mockAUROk() httpDoer {
	return &http.Client{Transport: &roundTripper{fn: func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"resultcount":1,"version":5}`))
		return w.Result(), nil
	}}}
}

func TestImportPackageVerifyNetworkFailure(t *testing.T) {
	p := &provider{
		catalog: &fakeCatalog{},
		runner:  &fakeRunner{},
		forge:   &fakeForge{},
		client: &http.Client{
			Transport: &roundTripper{fn: func(req *http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			}},
		},
	}

	err := p.Import(context.Background(), domain.PackageName("yay"))
	if err == nil {
		t.Fatal("expected error for network failure")
	}
	msg := err.Error()
	if strings.Contains(msg, "package not found") {
		t.Fatalf("network failure should not say 'package not found', got: %s", msg)
	}
	if !strings.Contains(msg, "could not verify package exists on AUR") {
		t.Fatalf("expected 'could not verify' message, got: %s", msg)
	}
	if !strings.Contains(msg, "connection refused") {
		t.Fatalf("expected cause to include connection refused, got: %s", msg)
	}
}

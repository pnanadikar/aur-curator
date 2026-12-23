package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// TestListRepositories631 reads every page, whatever the server's page
// size, and stops at a server that ignores the page number.
func TestListRepositories631(t *testing.T) {
	for _, tt := range []struct {
		name  string
		pages []string // by page number; the last one repeats when sticky
		stick bool
	}{
		{"two pages", []string{`[{"name":"a","empty":false},{"name":"b","empty":true}]`, `[{"name":"c","empty":false}]`, `[]`}, false},
		{"no paging", []string{`[{"name":"a","empty":false},{"name":"b","empty":true},{"name":"c","empty":false}]`}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/orgs/aur/repos" || r.Header.Get("Authorization") != "token t" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				var page int
				_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
				if tt.stick {
					page = 1
				}
				_, _ = w.Write([]byte(tt.pages[page-1]))
			}))
			defer ts.Close()
			got, err := NewGiteaForge(ts.URL, "aur", "t", "the config").ListRepositories(context.Background())
			want := []RemoteRepository{{Name: "a"}, {Name: "b", Empty: true}, {Name: "c"}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, %v; want %v", got, err, want)
			}
		})
	}
}

// TestListRepositoriesFails631: a refusal or an unreadable answer is an
// error, never an empty list.
func TestListRepositoriesFails631(t *testing.T) {
	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{403, `{}`, "needs the read:organization scope"},
		{200, `<html>`, "decode Gitea's answer"},
	} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(tt.body))
		}))
		got, err := NewGiteaForge(ts.URL, "aur", "t", "the config").ListRepositories(context.Background())
		ts.Close()
		if got != nil || !errors.Is(err, ErrListRepositories) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%d: got %v, %v; want an error with %q", tt.status, got, err, tt.want)
		}
	}
}

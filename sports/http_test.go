package sports

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSportsTransportStructuredJSONAndBounds(t *testing.T) {
	for _, tc := range []struct {
		mime, warning, body string
		code                int
		ok                  bool
	}{
		{"application/json", "", "{}", 200, true}, {"application/ld+json; charset=utf-8", "", "{}", 200, true},
		{"text/html", "", "{}", 200, false}, {"application/json", "110 response is stale", "{}", 200, false},
		{"application/json", "", strings.Repeat("x", (2<<20)+1), 200, false}, {"application/json", "", "{}", 302, false},
	} {
		t.Run(tc.mime+tc.warning, func(t *testing.T) {
			calls := 0
			r := NewRequester(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Header.Get("User-Agent") == "" {
					t.Fatal("missing project identity")
				}
				return &http.Response{StatusCode: tc.code, Header: http.Header{"Content-Type": {tc.mime}, "Warning": {tc.warning}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})})
			_, e := r.Get(context.Background(), "https://site.api.espn.com/apis/site/v2/sports/football/college-football/teams?limit=1000")
			if (e == nil) != tc.ok || calls != 1 {
				t.Fatalf("admission mismatch err=%v calls=%d", e, calls)
			}
			for _, endpoint := range []string{"http://site.api.espn.com/apis/site/v2/sports/nba", "https://private.invalid/api", "https://statsapi.mlb.com/secret", "https://site.api.espn.com:443/apis/site/v2/sports/nba"} {
				_, e = r.Get(context.Background(), endpoint)
				if e == nil {
					t.Fatal("unsafe endpoint admitted")
				}
			}
			if calls != 1 {
				t.Fatal("invalid endpoint reached transport")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, _ = r.Get(ctx, "https://api-web.nhle.com/v1/score/2026-12-02")
			if calls != 1 {
				t.Fatal("canceled request reached transport")
			}
		})
	}
}

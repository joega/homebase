package sports

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Requester is shared by this application's sports adapters. Provider-returned
// URLs are never followed. Tests inject a RoundTripper, keeping normal tests offline.
type Requester struct {
	client *http.Client
	slots  chan struct{}
}

func NewRequester(client *http.Client) *Requester {
	if client == nil {
		client = &http.Client{Transport: http.DefaultTransport}
	}
	copy := *client
	copy.Timeout = 10 * time.Second
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Requester{client: &copy, slots: make(chan struct{}, 2)}
}
func (r *Requester) Get(ctx context.Context, endpoint string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || strings.Contains(u.EscapedPath(), "%") {
		return nil, &ProviderError{Kind: "invalid_endpoint"}
	}
	allowed := u.Host == "site.api.espn.com" && (strings.HasPrefix(u.Path, "/apis/site/v2/sports/") || strings.HasPrefix(u.Path, "/apis/v2/sports/")) || u.Host == "api-web.nhle.com" && strings.HasPrefix(u.Path, "/v1/")
	if u.Host == "statsapi.mlb.com" && u.Path == "/api/v1/schedule" {
		allowed = true
	}
	if !allowed || strings.Contains(u.Path, "..") {
		return nil, &ProviderError{Kind: "invalid_endpoint"}
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return nil, &ProviderError{Kind: "invalid_endpoint"}
	}
	req.Header.Set("User-Agent", "Homebase/0.1 (+https://github.com/joega/homebase)")
	req.Header.Set("Accept", "application/json")
	resp, e := r.client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &ProviderError{Kind: "network_unavailable"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		delay := time.Duration(0)
		v := resp.Header.Get("Retry-After")
		if n, e := strconv.Atoi(v); e == nil {
			delay = time.Duration(min(max(n, 0), 3600)) * time.Second
		} else if at, e := http.ParseTime(v); e == nil {
			delay = min(max(time.Until(at), 0), time.Hour)
		}
		return nil, &ProviderError{Kind: "provider_unavailable", RetryAfter: delay}
	}
	content, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || (content != "application/json" && content != "application/ld+json") || resp.Header.Get("Warning") != "" {
		return nil, &ProviderError{Kind: "invalid_content_type"}
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e != nil || len(body) > 2<<20 || len(body) == 0 {
		return nil, &ProviderError{Kind: "invalid_data"}
	}
	return body, nil
}

type Providers struct{ ESPN, NHL Provider }

func (p Providers) Fetch(ctx context.Context, r Request, now time.Time) (Data, error) {
	if e := r.Validate(); e != nil {
		return Data{}, &ProviderError{Kind: "invalid_request"}
	}
	if r.League == "nhl" {
		return p.NHL.Fetch(ctx, r, now)
	}
	return p.ESPN.Fetch(ctx, r, now)
}

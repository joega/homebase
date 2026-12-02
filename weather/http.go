package weather

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Requester bounds network work shared by the adapters in one application.
// Database feed leases additionally bound work across worker processes.
type Requester struct {
	client *http.Client
	slots  chan struct{}
}

func NewRequester(client *http.Client) *Requester {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	copy := *client
	if copy.Timeout <= 0 || copy.Timeout > 10*time.Second {
		copy.Timeout = 10 * time.Second
	}
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("weather redirect rejected") }
	return &Requester{client: &copy, slots: make(chan struct{}, 2)}
}

// Get accepts only Homebase's fixed provider endpoints, never a browser URL.
func (r *Requester) Get(ctx context.Context, raw string, limit int64, accept string) ([]byte, http.Header, error) {
	u, err := url.Parse(raw)
	allowed := map[string]map[string]bool{
		"api.open-meteo.com":             {"/v1/forecast": true},
		"geocoding-api.open-meteo.com":   {"/v1/search": true, "/v1/get": true},
		"air-quality-api.open-meteo.com": {"/v1/air-quality": true},
		"api.weather.gov":                {"/alerts/active": true},
		"opengeo.ncep.noaa.gov":          {"/geoserver/conus/conus_bref_qcd/ows": true},
	}
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || !allowed[u.Hostname()][u.Path] {
		return nil, nil, &ProviderError{Kind: "invalid_endpoint"}
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, &ProviderError{Kind: "request_failed"}
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "Homebase/0.1 (+https://github.com/joega/homebase)")
	response, err := r.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, &ProviderError{Kind: "network_unavailable"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, response.Header, &ProviderError{Kind: "provider_unavailable", RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
	}
	if response.Header.Get("Warning") != "" {
		return nil, response.Header, &ProviderError{Kind: "provider_warning"}
	}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	accepted := false
	for _, kind := range strings.Split(accept, ",") {
		kind = strings.TrimSpace(strings.Split(kind, ";")[0])
		if media == kind {
			accepted = true
		}
	}
	if !accepted {
		return nil, response.Header, &ProviderError{Kind: "invalid_content_type"}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if ctx.Err() != nil {
		return nil, response.Header, ctx.Err()
	}
	if err != nil || int64(len(data)) > limit {
		return nil, response.Header, &ProviderError{Kind: "invalid_response"}
	}
	return data, response.Header, nil
}

func retryAfter(value string) time.Duration {
	var wait time.Duration
	if seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
		if seconds > 3600 {
			return time.Hour
		}
		if seconds > 0 {
			wait = time.Duration(seconds) * time.Second
		}
	} else if when, err := http.ParseTime(value); err == nil {
		wait = time.Until(when)
	}
	if wait < 0 {
		return 0
	}
	if wait > time.Hour {
		return time.Hour
	}
	return wait
}

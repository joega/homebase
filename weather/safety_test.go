package weather

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type safetyRoundTrip func(*http.Request) (*http.Response, error)

func (f safetyRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func safetyTestRequester(handler safetyRoundTrip) *Requester {
	return NewRequester(&http.Client{Transport: handler})
}
func safetyTestResponse(status int, kind, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(strings.NewReader(body))}
}
func safetyEncode(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func safetyTestNow() time.Time { return time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC) }
func safetyTestPlace() Place {
	return Place{ID: 1, Name: "Synthetic place", Latitude: 42, Longitude: -71, CountryCode: "US", Timezone: "America/New_York"}
}
func safetyKind(t *testing.T, err error, want string) {
	t.Helper()
	var provider *ProviderError
	if !errors.As(err, &provider) || provider.Kind != want {
		t.Fatalf("provider error=%v, want kind %s", err, want)
	}
}
func safetyAlertFixture(now time.Time, id string) map[string]any {
	return map[string]any{"type": "Feature", "id": id, "properties": map[string]any{
		"id": id, "status": "Actual", "messageType": "Alert", "sent": now.Add(-time.Minute).Format(time.RFC3339), "effective": now.Add(-time.Minute).Format(time.RFC3339), "expires": now.Add(time.Hour).Format(time.RFC3339), "onset": nil, "ends": nil,
		"event": "Winter Storm Warning", "headline": "Synthetic warning", "severity": "Severe", "urgency": "Expected", "certainty": "Likely", "description": "Line one\nLine two <markup is plain text>", "instruction": "Follow official instructions.",
	}}
}
func safetyAlertFeed(features ...any) map[string]any {
	return map[string]any{"type": "FeatureCollection", "features": features}
}
func safetyAQFixture(now time.Time) map[string]any {
	return map[string]any{
		"latitude": 42.1, "longitude": -71.1,
		"current_units": map[string]any{"time": "unixtime", "interval": "seconds", "us_aqi": "USAQI", "european_aqi": "EAQI", "pm2_5": "μg/m³"},
		"current":       map[string]any{"time": now.Add(-time.Minute).Unix(), "interval": 3600, "us_aqi": 0, "european_aqi": 12.5, "pm2_5": 2.3},
	}
}

func TestSafetyAlertsPointIdentityFutureTimingAndUnalteredText(t *testing.T) {
	now := safetyTestNow()
	first := safetyAlertFixture(now, "a")
	fields := first["properties"].(map[string]any)
	fields["effective"] = now.Add(10 * time.Minute).Format(time.RFC3339)
	fields["onset"] = now.Add(15 * time.Minute).Format(time.RFC3339)
	fields["ends"] = now.Add(45 * time.Minute).Format(time.RFC3339)
	calls := 0
	client := NewSafety(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "api.weather.gov" || r.URL.Path != "/alerts/active" || r.URL.Query().Get("point") != "42.000000,-71.000000" || r.Header.Get("User-Agent") == "" {
			t.Fatalf("unexpected official alert request: %s", r.URL)
		}
		if r.Header.Get("Accept") != "application/geo+json, application/json" {
			t.Fatal("missing GeoJSON accept header")
		}
		return safetyTestResponse(200, "application/geo+json", safetyEncode(t, safetyAlertFeed(first, first))), nil
	}))
	got, err := client.Alerts(t.Context(), safetyTestPlace(), now)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(got) != 1 || got[0].ID != "a" || !got[0].Effective.After(now) || got[0].Onset == nil || got[0].Ends == nil || !strings.Contains(got[0].Description, "<markup is plain text>") {
		t.Fatalf("future warning or official text not retained: %+v", got)
	}
}

func TestSafetyAlertEmptyRequiresCompleteValidatedCollection(t *testing.T) {
	now := safetyTestNow()
	expired := safetyAlertFixture(now, "expired")
	expired["properties"].(map[string]any)["expires"] = now.Format(time.RFC3339)
	test := safetyAlertFixture(now, "test")
	test["properties"].(map[string]any)["status"] = "Test"
	cancel := safetyAlertFixture(now, "cancel")
	cancel["properties"].(map[string]any)["messageType"] = "Cancel"
	for name, feed := range map[string]any{"fresh empty": safetyAlertFeed(), "only expired or nonactual": safetyAlertFeed(expired, test, cancel)} {
		t.Run(name, func(t *testing.T) {
			// A successful empty feed is explicitly [], not a missing/null features field.
			if name == "fresh empty" {
				feed = safetyAlertFeed([]any{}...)
			}
			body := safetyEncode(t, feed)
			if name == "fresh empty" {
				body = `{"type":"FeatureCollection","features":[]}`
			}
			provider := NewSafety(safetyTestRequester(func(*http.Request) (*http.Response, error) {
				return safetyTestResponse(200, "application/json", body), nil
			}))
			got, err := provider.Alerts(t.Context(), safetyTestPlace(), now)
			if err != nil || got == nil || len(got) != 0 {
				t.Fatalf("complete empty collection: %v, %v", got, err)
			}
		})
	}
	badFeeds := map[string]string{
		"missing features": `{"type":"FeatureCollection"}`, "null features": `{"type":"FeatureCollection","features":null}`, "wrong root": `{"type":"Feature","features":[]}`,
		"incomplete":     `{"type":"FeatureCollection","features":[],"pagination":{"next":"https://untrusted.invalid/next"}}`,
		"bad pagination": `{"type":"FeatureCollection","features":[],"pagination":true}`,
		"duplicate keys": `{"type":"FeatureCollection","features":[],"features":[]}`,
		"trailing body":  `{"type":"FeatureCollection","features":[]} {}`,
	}
	for name, body := range badFeeds {
		t.Run(name, func(t *testing.T) {
			p := NewSafety(safetyTestRequester(func(*http.Request) (*http.Response, error) {
				return safetyTestResponse(200, "application/geo+json", body), nil
			}))
			got, err := p.Alerts(t.Context(), safetyTestPlace(), now)
			safetyKind(t, err, "invalid_data")
			if got != nil {
				t.Fatal("bad alert feed became an empty successful collection")
			}
		})
	}
}

func TestSafetyAlertsRejectMalformedActualMessagesAndConflictingIdentity(t *testing.T) {
	now := safetyTestNow()
	for name, mutate := range map[string]func(map[string]any){
		"missing expiry": func(m map[string]any) { delete(m, "expires") }, "wrong text type": func(m map[string]any) { m["headline"] = 12 }, "unknown severity": func(m map[string]any) { m["severity"] = "invented" },
		"future sent": func(m map[string]any) { m["sent"] = now.Add(6 * time.Minute).Format(time.RFC3339) }, "invalid onset": func(m map[string]any) { m["onset"] = "tomorrow" }, "oversized instructions": func(m map[string]any) { m["instruction"] = strings.Repeat("x", 16001) },
	} {
		t.Run(name, func(t *testing.T) {
			feature := safetyAlertFixture(now, "bad")
			mutate(feature["properties"].(map[string]any))
			body := safetyEncode(t, safetyAlertFeed(feature))
			p := NewSafety(safetyTestRequester(func(*http.Request) (*http.Response, error) {
				return safetyTestResponse(200, "application/geo+json", body), nil
			}))
			_, err := p.Alerts(t.Context(), safetyTestPlace(), now)
			safetyKind(t, err, "invalid_data")
		})
	}
	a, b := safetyAlertFixture(now, "same"), safetyAlertFixture(now, "same")
	b["properties"].(map[string]any)["headline"] = "Different official message"
	_, err := parseSafetyAlerts([]byte(safetyEncode(t, safetyAlertFeed(a, b))), now)
	safetyKind(t, err, "invalid_data")
}

func TestSafetyAirQualityCanonicalQueryNullAndIndependentMetrics(t *testing.T) {
	now := safetyTestNow()
	for name, mutate := range map[string]func(map[string]any){
		"zero preserved": func(map[string]any) {}, "null USAQI": func(m map[string]any) { m["current"].(map[string]any)["us_aqi"] = nil },
		"bad one unit": func(m map[string]any) { m["current_units"].(map[string]any)["us_aqi"] = "bad" }, "structured one metric": func(m map[string]any) { m["current"].(map[string]any)["us_aqi"] = []int{1, 2} },
	} {
		t.Run(name, func(t *testing.T) {
			payload := safetyAQFixture(now)
			mutate(payload)
			p := NewSafety(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
				q := r.URL.Query()
				if r.URL.Host != "air-quality-api.open-meteo.com" || r.URL.Path != "/v1/air-quality" || q.Get("current") != "us_aqi,european_aqi,pm2_5" || q.Get("domains") != "cams_global" || q.Get("timeformat") != "unixtime" || q.Get("timezone") != "GMT" || q.Get("forecast_days") != "1" {
					t.Fatalf("incorrect current AQ request: %s", r.URL)
				}
				return safetyTestResponse(200, "application/json", safetyEncode(t, payload)), nil
			}))
			got, err := p.AirQuality(t.Context(), safetyTestPlace(), now)
			if err != nil {
				t.Fatal(err)
			}
			if got.PM25 == nil || *got.PM25 != 2.3 || got.EuropeanAQI == nil || !got.ValidAt.Equal(now.Add(-time.Minute)) {
				t.Fatalf("valid independent AQ metrics lost: %+v", got)
			}
			if name == "zero preserved" && (got.USAQI == nil || *got.USAQI != 0) {
				t.Fatal("valid zero AQI became missing")
			}
			if name != "zero preserved" && got.USAQI != nil {
				t.Fatal("invalid/null AQI became a usable reading")
			}
		})
	}
}

func TestSafetyAirQualityTimeGridUnitsAndAllMissingReject(t *testing.T) {
	now := safetyTestNow()
	for name, mutate := range map[string]func(map[string]any){
		"future": func(m map[string]any) { m["current"].(map[string]any)["time"] = now.Add(61 * time.Second).Unix() }, "expired exact boundary": func(m map[string]any) { m["current"].(map[string]any)["time"] = now.Add(-6 * time.Hour).Unix() },
		"fractional time": func(m map[string]any) { m["current"].(map[string]any)["time"] = float64(now.Unix()) + .5 }, "wrong interval": func(m map[string]any) { m["current"].(map[string]any)["interval"] = 900 }, "missing interval unit": func(m map[string]any) { delete(m["current_units"].(map[string]any), "interval") },
		"distant grid": func(m map[string]any) { m["latitude"] = 0 }, "missing coordinate": func(m map[string]any) { delete(m, "longitude") }, "provider error": func(m map[string]any) { m["error"] = true },
		"all unknown": func(m map[string]any) {
			v := m["current"].(map[string]any)
			v["us_aqi"] = nil
			v["european_aqi"] = -1
			v["pm2_5"] = 5001
		},
	} {
		t.Run(name, func(t *testing.T) {
			payload := safetyAQFixture(now)
			mutate(payload)
			p := NewSafety(safetyTestRequester(func(*http.Request) (*http.Response, error) {
				return safetyTestResponse(200, "application/json", safetyEncode(t, payload)), nil
			}))
			got, err := p.AirQuality(t.Context(), safetyTestPlace(), now)
			safetyKind(t, err, "invalid_data")
			if got.USAQI != nil || got.PM25 != nil {
				t.Fatal("invalid current AQ returned usable metrics")
			}
		})
	}
}

func TestSafetyStreamsFailIndependentlyAndUnsupportedAlertsDoNotFetch(t *testing.T) {
	now := safetyTestNow()
	calls := 0
	p := NewSafety(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host == "api.weather.gov" {
			return safetyTestResponse(503, "application/json", `{"message":"provider failure must not become an all-clear"}`), nil
		}
		return safetyTestResponse(200, "application/json", safetyEncode(t, safetyAQFixture(now))), nil
	}))
	alerts, err := p.Alerts(t.Context(), safetyTestPlace(), now)
	safetyKind(t, err, "provider_unavailable")
	if alerts != nil {
		t.Fatal("failed official feed became fresh empty")
	}
	aq, err := p.AirQuality(t.Context(), safetyTestPlace(), now)
	if err != nil || aq.USAQI == nil {
		t.Fatal("alert failure suppressed independent current AQ")
	}
	other := safetyTestPlace()
	other.CountryCode = "CA"
	_, err = p.Alerts(t.Context(), other, now)
	safetyKind(t, err, "unsupported")
	if calls != 2 {
		t.Fatal("unsupported alerts requested a provider")
	}
}

type safetyCancelBody struct{ cancel context.CancelFunc }

func (b safetyCancelBody) Read([]byte) (int, error) { b.cancel(); return 0, io.EOF }
func (b safetyCancelBody) Close() error             { return nil }
func TestSafetyCancellationRacingEOFIsPreserved(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := NewSafety(safetyTestRequester(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: safetyCancelBody{cancel}}, nil
	}))
	_, err := p.AirQuality(ctx, safetyTestPlace(), safetyTestNow())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation replaced with %v", err)
	}
}

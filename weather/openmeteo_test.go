package weather

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type omTestTransport func(*http.Request) (*http.Response, error)

func (f omTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func omTestPlace() Place {
	return Place{ID: 4930956, Name: "Boston", Region: "Massachusetts", Country: "United States", CountryCode: "US", Latitude: 42.35843, Longitude: -71.05977, Timezone: "America/New_York"}
}

func omTestNow(t *testing.T, input string) time.Time {
	t.Helper()
	value, err := time.Parse(time.RFC3339, input)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func omTestRawPlace(place Place) map[string]any {
	return map[string]any{"id": place.ID, "name": place.Name, "admin1": place.Region, "country": place.Country, "country_code": place.CountryCode,
		"latitude": place.Latitude, "longitude": place.Longitude, "timezone": place.Timezone}
}

// omTestForecast is provider-shaped synthetic data. No saved household records,
// provider cache or live API response is used to construct tests.
func omTestForecast(t *testing.T, place Place, now time.Time) map[string]any {
	t.Helper()
	zone, err := time.LoadLocation(place.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	_, offset := now.In(zone).Zone()
	local := now.In(zone)
	date := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	start := date.Unix() - int64(offset)
	currentUnits := map[string]any{"time": "unixtime", "temperature_2m": "°C", "apparent_temperature": "°C", "relative_humidity_2m": "%", "weather_code": "wmo code", "is_day": "", "cloud_cover": "%", "wind_speed_10m": "m/s", "wind_direction_10m": "°", "precipitation": "mm"}
	hourlyUnits := map[string]any{}
	for field, unit := range currentUnits {
		hourlyUnits[field] = unit
	}
	hourlyUnits["precipitation_probability"], hourlyUnits["uv_index"] = "%", ""
	current := map[string]any{"time": now.Unix() / 900 * 900, "interval": 900, "temperature_2m": 0.0, "apparent_temperature": -1.0, "relative_humidity_2m": 65.0,
		"weather_code": 2, "is_day": 1, "cloud_cover": 55.0, "wind_speed_10m": 4.0, "wind_direction_10m": 225.0, "precipitation": 0.0}
	hourly := map[string]any{}
	for field := range hourlyUnits {
		hourly[field] = []any{}
	}
	for hour := range 240 {
		sample := map[string]any{"time": start + int64(hour)*3600, "temperature_2m": 12.0, "apparent_temperature": 11.0, "relative_humidity_2m": 65.0,
			"weather_code": 2, "is_day": 1, "cloud_cover": 55.0, "wind_speed_10m": 4.0, "wind_direction_10m": 225.0, "precipitation": 0.0, "precipitation_probability": 0.0, "uv_index": 1.5}
		for field := range hourlyUnits {
			hourly[field] = append(hourly[field].([]any), sample[field])
		}
	}
	dailyUnits := map[string]any{"time": "unixtime", "temperature_2m_max": "°C", "temperature_2m_min": "°C", "weather_code": "wmo code", "sunrise": "unixtime", "sunset": "unixtime", "precipitation_sum": "mm", "uv_index_max": ""}
	daily := map[string]any{}
	for field := range dailyUnits {
		daily[field] = []any{}
	}
	for day := range 10 {
		boundary := start + int64(day)*86400
		values := map[string]any{"time": boundary, "temperature_2m_max": 15.0, "temperature_2m_min": 5.0, "weather_code": 2, "sunrise": boundary + 7*3600,
			"sunset": boundary + 17*3600, "precipitation_sum": 0.0, "uv_index_max": 2.0}
		for field := range dailyUnits {
			daily[field] = append(daily[field].([]any), values[field])
		}
	}
	return map[string]any{"latitude": place.Latitude, "longitude": place.Longitude, "timezone": place.Timezone, "utc_offset_seconds": offset,
		"current_units": currentUnits, "hourly_units": hourlyUnits, "daily_units": dailyUnits, "current": current, "hourly": hourly, "daily": daily}
}

func omTestJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func omTestResponse(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}
}

func omTestProvider(handler omTestTransport) *OpenMeteo {
	return NewOpenMeteo(NewRequester(&http.Client{Transport: handler}))
}

func omTestInvalid(t *testing.T, err error) {
	t.Helper()
	var failure *ProviderError
	if !errors.As(err, &failure) || failure.Kind != "invalid_data" {
		t.Fatalf("want sanitized invalid_data, got %T: %v", err, err)
	}
}

func TestOpenMeteoCanonicalForecastUsesBoundedFixedEndpoint(t *testing.T) {
	place := omTestPlace()
	now := omTestNow(t, "2026-12-02T14:15:00Z")
	calls := 0
	provider := omTestProvider(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "api.open-meteo.com" || r.URL.Path != "/v1/forecast" || r.Method != http.MethodGet {
			t.Fatal("forecast did not use its fixed endpoint")
		}
		query := r.URL.Query()
		for key, expected := range map[string]string{"latitude": "42.35843", "longitude": "-71.05977", "timezone": place.Timezone,
			"forecast_days": "10", "timeformat": "unixtime", "temperature_unit": "celsius", "wind_speed_unit": "ms", "precipitation_unit": "mm"} {
			if query.Get(key) != expected {
				t.Errorf("unexpected forecast parameter %s", key)
			}
		}
		if !strings.Contains(query.Get("current"), "precipitation") || !strings.Contains(query.Get("hourly"), "uv_index") || !strings.Contains(query.Get("daily"), "uv_index_max") {
			t.Fatal("precipitation/UV variables were omitted")
		}
		return omTestResponse(http.StatusOK, omTestJSON(t, omTestForecast(t, place, now))), nil
	})
	forecast, err := provider.Forecast(t.Context(), place, now)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(forecast.Daily) != 10 || len(forecast.Hourly) != 240 || forecast.Timezone != place.Timezone || forecast.Daily[0].Date != "2026-12-02" {
		t.Fatal("forecast lost ten-day coverage or timezone identity")
	}
	if forecast.Current.TemperatureC == nil || *forecast.Current.TemperatureC != 0 || forecast.Current.PrecipMM == nil || *forecast.Current.PrecipMM != 0 || forecast.Hourly[0].UV == nil || *forecast.Hourly[0].UV != 1.5 {
		t.Fatal("canonical zero, precipitation or UV values were lost/converted")
	}
	if forecast.Current.At.Equal(forecast.Hourly[9].At) {
		t.Fatal("current 15-minute sample was replaced with an hourly sample")
	}
}

func TestOpenMeteoNullMeasurementsAndPolarSunEventsStayMissing(t *testing.T) {
	place := omTestPlace()
	now := omTestNow(t, "2026-12-02T14:15:00Z")
	raw := omTestForecast(t, place, now)
	for _, field := range []string{"temperature_2m", "apparent_temperature", "relative_humidity_2m", "wind_speed_10m", "wind_direction_10m", "cloud_cover", "weather_code", "is_day", "precipitation"} {
		raw["current"].(map[string]any)[field] = nil
	}
	for _, field := range []string{"apparent_temperature", "relative_humidity_2m", "wind_speed_10m", "wind_direction_10m", "cloud_cover", "weather_code", "is_day", "precipitation", "precipitation_probability", "uv_index"} {
		values := raw["hourly"].(map[string]any)[field].([]any)
		values[0] = nil
	}
	daily := raw["daily"].(map[string]any)
	daily["sunrise"].([]any)[0], daily["sunset"].([]any)[0] = nil, nil
	daily["sunrise"].([]any)[1], daily["sunset"].([]any)[1] = int64(0), int64(0)
	daily["sunrise"].([]any)[2], daily["sunset"].([]any)[2] = daily["time"].([]any)[2], daily["time"].([]any)[2]
	daily["precipitation_sum"].([]any)[0], daily["uv_index_max"].([]any)[0] = nil, nil
	forecast, err := omForecast(omTestJSON(t, raw), place, now)
	if err != nil {
		t.Fatal(err)
	}
	if forecast.Current.TemperatureC != nil || forecast.Current.IsDay != nil || forecast.Current.PrecipMM != nil || forecast.Hourly[0].Humidity != nil || forecast.Hourly[0].UV != nil || forecast.Daily[0].MaxUV != nil {
		t.Fatal("a null measurement became a fabricated zero, daylight flag or value")
	}
	for _, day := range forecast.Daily[:3] {
		if day.Sunrise != nil || day.Sunset != nil {
			t.Fatal("a polar sentinel became an actual midnight sunrise/sunset")
		}
	}
}

func TestOpenMeteoDSTUsesFixedDailyDatesAndRealHourlyInstants(t *testing.T) {
	place := omTestPlace()
	zone, _ := time.LoadLocation(place.Timezone)
	for _, moment := range []string{"2026-10-31T16:00:00Z", "2026-03-07T16:00:00Z"} {
		now := omTestNow(t, moment)
		forecast, err := omForecast(omTestJSON(t, omTestForecast(t, place, now)), place, now)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(moment, "10-31") {
			if forecast.Daily[2].Date != "2026-11-02" {
				t.Fatal("fall DST changed a provider daily date")
			}
			found := map[string]bool{}
			for _, sample := range forecast.Hourly {
				if sample.At.In(zone).Format("2006-01-02 15:04") == "2026-11-01 01:00" {
					found[sample.At.In(zone).Format("MST")] = true
				}
			}
			if !found["EDT"] || !found["EST"] {
				t.Fatal("repeated wall-clock hours lost their distinct UTC instants/zones")
			}
		} else {
			foundOne, foundThree := false, false
			for _, sample := range forecast.Hourly {
				label := sample.At.In(zone).Format("2006-01-02 15:04")
				if label == "2026-03-08 02:00" {
					t.Fatal("spring DST invented a nonexistent hour")
				}
				foundOne = foundOne || label == "2026-03-08 01:00"
				foundThree = foundThree || label == "2026-03-08 03:00"
			}
			if !foundOne || !foundThree {
				t.Fatal("spring DST did not retain ordered surrounding hours")
			}
		}
	}
}

func TestOpenMeteoRejectsInvalidUnitsShapeRangesAndCoverage(t *testing.T) {
	place := omTestPlace()
	now := omTestNow(t, "2026-12-02T14:15:00Z")
	cases := map[string]func(map[string]any){
		"Fahrenheit mislabeled canonical": func(v map[string]any) { v["current_units"].(map[string]any)["temperature_2m"] = "°F" },
		"wrong wind units":                func(v map[string]any) { v["hourly_units"].(map[string]any)["wind_speed_10m"] = "km/h" },
		"null dimensionless unit":         func(v map[string]any) { v["hourly_units"].(map[string]any)["uv_index"] = nil },
		"wrong UV units":                  func(v map[string]any) { v["daily_units"].(map[string]any)["uv_index_max"] = "W/m²" },
		"wrong precipitation units":       func(v map[string]any) { v["current_units"].(map[string]any)["precipitation"] = "inch" },
		"missing current key":             func(v map[string]any) { delete(v["current"].(map[string]any), "cloud_cover") },
		"truncated hourly": func(v map[string]any) {
			h := v["hourly"].(map[string]any)
			h["precipitation"] = h["precipitation"].([]any)[:239]
		},
		"missing hourly field":                func(v map[string]any) { delete(v["hourly"].(map[string]any), "uv_index") },
		"duplicate hourly time":               func(v map[string]any) { h := v["hourly"].(map[string]any)["time"].([]any); h[1] = h[0] },
		"hourly gap":                          func(v map[string]any) { h := v["hourly"].(map[string]any)["time"].([]any); h[1] = h[1].(int64) + 60 },
		"current context temperature missing": func(v map[string]any) { v["hourly"].(map[string]any)["temperature_2m"].([]any)[9] = nil },
		"next hour temperature missing":       func(v map[string]any) { v["hourly"].(map[string]any)["temperature_2m"].([]any)[10] = nil },
		"no next day hourly coverage": func(v map[string]any) {
			h := v["hourly"].(map[string]any)
			for k, a := range h {
				h[k] = a.([]any)[:25]
			}
		},
		"nine daily dates": func(v map[string]any) {
			d := v["daily"].(map[string]any)
			for k, a := range d {
				d[k] = a.([]any)[:9]
			}
		},
		"daily date skipped":          func(v map[string]any) { d := v["daily"].(map[string]any)["time"].([]any); d[4] = d[4].(int64) + 86400 },
		"daily fixed offset boundary": func(v map[string]any) { v["utc_offset_seconds"] = -17999 },
		"missing high":                func(v map[string]any) { v["daily"].(map[string]any)["temperature_2m_max"].([]any)[0] = nil },
		"high lower than low":         func(v map[string]any) { v["daily"].(map[string]any)["temperature_2m_min"].([]any)[0] = 16 },
		"fractional daylight":         func(v map[string]any) { v["current"].(map[string]any)["is_day"] = 0.5 },
		"fractional code":             func(v map[string]any) { v["current"].(map[string]any)["weather_code"] = 2.5 },
		"numeric overflow":            func(v map[string]any) { v["current"].(map[string]any)["temperature_2m"] = json.RawMessage("1e999") },
		"numeric string":              func(v map[string]any) { v["current"].(map[string]any)["temperature_2m"] = "12" },
		"impossible temperature":      func(v map[string]any) { v["current"].(map[string]any)["temperature_2m"] = -151 },
		"negative precipitation":      func(v map[string]any) { v["hourly"].(map[string]any)["precipitation"].([]any)[0] = -1 },
		"impossible UV":               func(v map[string]any) { v["daily"].(map[string]any)["uv_index_max"].([]any)[0] = 101 },
		"humidity over100":            func(v map[string]any) { v["current"].(map[string]any)["relative_humidity_2m"] = 101 },
		"wrong place coordinates":     func(v map[string]any) { v["latitude"] = 1.0 },
		"null place coordinates":      func(v map[string]any) { v["latitude"] = nil },
		"wrong timezone":              func(v map[string]any) { v["timezone"] = "Asia/Tokyo" },
		"future current":              func(v map[string]any) { v["current"].(map[string]any)["time"] = now.Add(61 * time.Second).Unix() },
		"expired current":             func(v map[string]any) { v["current"].(map[string]any)["time"] = now.Add(-2 * time.Hour).Unix() },
		"provider error":              func(v map[string]any) { v["error"], v["reason"] = true, "sensitive provider body must not escape" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			raw := omTestForecast(t, place, now)
			mutate(raw)
			_, err := omForecast(omTestJSON(t, raw), place, now)
			omTestInvalid(t, err)
		})
	}
}

func TestOpenMeteoSearchAndPlaceValidateIdentityWithoutLosingDuplicateNames(t *testing.T) {
	place := omTestPlace()
	calls := 0
	provider := omTestProvider(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "geocoding-api.open-meteo.com" {
			t.Fatal("unexpected geocoding host")
		}
		if r.URL.Path == "/v1/get" {
			if r.URL.Query().Get("id") != "4930956" {
				t.Fatal("Place did not resolve exactly the submitted provider ID")
			}
			return omTestResponse(200, omTestJSON(t, omTestRawPlace(place))), nil
		}
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("name") != "Boston & region" || r.URL.Query().Get("count") != "8" {
			t.Fatal("search query was not encoded/bounded")
		}
		valid := omTestRawPlace(place)
		other := omTestRawPlace(place)
		other["id"], other["admin1"] = 99, "Another region"
		bad := omTestRawPlace(place)
		bad["id"], bad["timezone"] = 100, "Local"
		results := []any{valid, valid, bad, other}
		for id := int64(101); id < 111; id++ {
			item := omTestRawPlace(place)
			item["id"] = id
			results = append(results, item)
		}
		return omTestResponse(200, omTestJSON(t, map[string]any{"results": results})), nil
	})
	for _, query := range []string{"", " ", "B"} {
		results, err := provider.Search(t.Context(), query)
		if err != nil || len(results) != 0 {
			t.Fatal("short search should have no results or request")
		}
	}
	if calls != 0 {
		t.Fatal("short search requested the provider")
	}
	results, err := provider.Search(t.Context(), "  Boston & region  ")
	if err != nil || len(results) != 8 || results[0].ID != place.ID || results[1].ID != 99 || results[1].Region != "Another region" {
		t.Fatal("search lost valid duplicate-name identities or exceeded its bound")
	}
	resolved, err := provider.Place(t.Context(), place.ID)
	if err != nil || resolved != place {
		t.Fatal("provider ID lookup changed selected identity")
	}
	before := calls
	_, err = provider.Place(t.Context(), 0)
	omTestInvalid(t, err)
	_, err = provider.Search(t.Context(), strings.Repeat("x", 101))
	omTestInvalid(t, err)
	_, err = provider.Search(t.Context(), "Boston\x00")
	omTestInvalid(t, err)
	if calls != before {
		t.Fatal("invalid search or ID reached the provider")
	}
	mismatch := omTestProvider(func(*http.Request) (*http.Response, error) {
		wrong := omTestRawPlace(place)
		wrong["id"] = place.ID + 1
		return omTestResponse(200, omTestJSON(t, wrong)), nil
	})
	_, err = mismatch.Place(t.Context(), place.ID)
	omTestInvalid(t, err)
}

func TestOpenMeteoRejectsMalformedJSONAndPropagatesCancellationAndRateLimits(t *testing.T) {
	place := omTestPlace()
	now := omTestNow(t, "2026-12-02T14:15:00Z")
	for _, body := range []string{"{", "null", "[]", `{"error":true,"reason":"private provider diagnostic"}`, `{"current":{},"temperature":1e999}`} {
		provider := omTestProvider(func(*http.Request) (*http.Response, error) { return omTestResponse(200, []byte(body)), nil })
		_, err := provider.Forecast(t.Context(), place, now)
		omTestInvalid(t, err)
		if strings.Contains(err.Error(), "private") {
			t.Fatal("provider body escaped the sanitized error")
		}
	}
	var calls atomic.Int32
	provider := omTestProvider(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := provider.Forecast(ctx, place, now)
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatal("already cancelled forecast should not issue a request")
	}
	ctx, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = provider.Forecast(ctx, place, now)
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatal("forecast did not honor request cancellation")
	}
	for _, value := range []string{"90", time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)} {
		attempts := 0
		provider := omTestProvider(func(*http.Request) (*http.Response, error) {
			attempts++
			response := omTestResponse(http.StatusTooManyRequests, nil)
			response.Header.Set("Retry-After", value)
			return response, nil
		})
		_, err := provider.Forecast(t.Context(), place, now)
		var failure *ProviderError
		if !errors.As(err, &failure) || failure.RetryAfter <= 0 || failure.RetryAfter > time.Hour || attempts != 1 {
			t.Fatal("rate limit did not propagate bounded cooldown without retry")
		}
	}
}

func TestOpenMeteoConditionFamiliesAndInvalidPlaceNeverFabricateWeather(t *testing.T) {
	for _, example := range []struct {
		code            int
		kind, substring string
	}{{66, "sleet", "freezing"}, {97, "thunderstorm", "Heavy"}, {99, "thunderstorm", "hail"}, {456, "unknown", "unavailable"}} {
		kind, label := Condition(&example.code)
		if kind != example.kind || !strings.Contains(label, example.substring) {
			t.Fatal("WMO condition family or truthful label was lost")
		}
	}
	if kind, _ := Condition(nil); kind != "unknown" {
		t.Fatal("missing weather code became known conditions")
	}
	provider := omTestProvider(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid place reached provider")
		return nil, nil
	})
	for _, mutate := range []func(*Place){func(p *Place) { p.Latitude = math.NaN() }, func(p *Place) { p.Longitude = math.Inf(1) }, func(p *Place) { p.ID = -1 }, func(p *Place) { p.Timezone = "Local" }, func(p *Place) { p.Timezone = "Mars/Base" }, func(p *Place) { p.CountryCode = "us" }} {
		place := omTestPlace()
		mutate(&place)
		_, err := provider.Forecast(t.Context(), place, time.Now())
		omTestInvalid(t, err)
	}
}

func TestOpenMeteoTransportRejectsRedirectsWarningsAndOversizedBodies(t *testing.T) {
	place := omTestPlace()
	now := omTestNow(t, "2026-12-02T14:15:00Z")
	for _, example := range []struct {
		name     string
		response func() *http.Response
	}{
		{"redirect", func() *http.Response {
			r := omTestResponse(http.StatusFound, nil)
			r.Header.Set("Location", "https://private.invalid/credential")
			return r
		}},
		{"warning", func() *http.Response {
			r := omTestResponse(http.StatusOK, []byte(`{}`))
			r.Header.Set("Warning", "110 stale cache")
			return r
		}},
		{"HTML", func() *http.Response {
			r := omTestResponse(http.StatusOK, []byte("<html>private upstream diagnostic</html>"))
			r.Header.Set("Content-Type", "text/html")
			return r
		}},
		{"too large", func() *http.Response { return omTestResponse(http.StatusOK, []byte(strings.Repeat("x", (4<<20)+1))) }},
	} {
		t.Run(example.name, func(t *testing.T) {
			calls := 0
			provider := omTestProvider(func(*http.Request) (*http.Response, error) { calls++; return example.response(), nil })
			_, err := provider.Forecast(t.Context(), place, now)
			var failure *ProviderError
			if !errors.As(err, &failure) || calls != 1 || strings.Contains(err.Error(), "private") {
				t.Fatal("unsafe response was accepted, followed or leaked instead of returning a sanitized error")
			}
		})
	}
}

func TestOpenMeteoLocationDateAndCurrentTimeBoundaries(t *testing.T) {
	now := omTestNow(t, "2026-12-02T20:00:00Z")
	for _, timezone := range []string{"Asia/Tokyo", "Asia/Kolkata", "Pacific/Kiritimati"} {
		place := omTestPlace()
		place.Timezone = timezone
		forecast, err := omForecast(omTestJSON(t, omTestForecast(t, place, now)), place, now)
		if err != nil || forecast.Daily[0].Date != "2026-12-03" {
			t.Fatalf("daily identity must use %s local date", timezone)
		}
	}
	place := omTestPlace()
	for _, offset := range []time.Duration{time.Minute, -2*time.Hour + time.Second} {
		raw := omTestForecast(t, place, now)
		raw["current"].(map[string]any)["time"] = now.Add(offset).Unix()
		if _, err := omForecast(omTestJSON(t, raw), place, now); err != nil {
			t.Fatalf("current valid-time boundary inside policy was rejected: %v", err)
		}
	}
}

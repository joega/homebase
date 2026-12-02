package feature_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"sync"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/devices"
	"app/models"
	"app/weather"
)

// These fakes model complete canonical provider results, not parser behavior.
// All source identity, validity and retrieval times are deterministic fixtures.
type weatherServiceProvider struct {
	mu                                                                      sync.Mutex
	searchCalls, placeCalls, forecastCalls, alertCalls, aqCalls, radarCalls int
	emptyAlerts                                                             bool
	forecastErr, alertErr, aqErr, radarErr                                  error
}

func weatherServicePlace(id int64) weather.Place {
	if id == 1850147 {
		return weather.Place{ID: id, Name: "Tokyo", Region: "Tokyo", Country: "Japan", CountryCode: "JP", Latitude: 35.6762, Longitude: 139.6503, Timezone: "Asia/Tokyo"}
	}
	return weather.Place{ID: 4930956, Name: "Boston", Region: "Massachusetts", Country: "United States", CountryCode: "US", Latitude: 42.3601, Longitude: -71.0589, Timezone: "America/New_York"}
}
func weatherServiceNumber(v float64) *float64 { return &v }
func weatherServiceForecast(place weather.Place, now time.Time) weather.Forecast {
	zone, _ := time.LoadLocation(place.Timezone)
	code, isDay := int(2), true
	out := weather.Forecast{Timezone: place.Timezone, Current: weather.Sample{At: now.Truncate(15 * time.Minute), TemperatureC: weatherServiceNumber(0), ApparentC: weatherServiceNumber(-1), PrecipMM: weatherServiceNumber(0), Code: &code, IsDay: &isDay}}
	start := now.Truncate(time.Hour).Add(-2 * time.Hour)
	for hour := range 245 {
		out.Hourly = append(out.Hourly, weather.Sample{At: start.Add(time.Duration(hour) * time.Hour), TemperatureC: weatherServiceNumber(float64(hour % 10)), PrecipMM: weatherServiceNumber(0), PrecipProbability: weatherServiceNumber(0), UV: weatherServiceNumber(0), Code: &code, IsDay: &isDay})
	}
	local := now.In(zone)
	first := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	for day := range 10 {
		out.Daily = append(out.Daily, weather.Day{Date: first.AddDate(0, 0, day).Format("2006-01-02"), LowC: weatherServiceNumber(0), HighC: weatherServiceNumber(10), PrecipMM: weatherServiceNumber(0), MaxUV: weatherServiceNumber(1), Code: &code})
	}
	return out
}
func (p *weatherServiceProvider) Search(ctx context.Context, q string) ([]weather.Place, error) {
	p.mu.Lock()
	p.searchCalls++
	p.mu.Unlock()
	return []weather.Place{weatherServicePlace(4930956)}, ctx.Err()
}
func (p *weatherServiceProvider) Place(ctx context.Context, id int64) (weather.Place, error) {
	p.mu.Lock()
	p.placeCalls++
	p.mu.Unlock()
	return weatherServicePlace(id), ctx.Err()
}
func (p *weatherServiceProvider) Forecast(ctx context.Context, place weather.Place, now time.Time) (weather.Forecast, error) {
	p.mu.Lock()
	p.forecastCalls++
	err := p.forecastErr
	p.mu.Unlock()
	if err != nil {
		return weather.Forecast{}, err
	}
	return weatherServiceForecast(place, now), ctx.Err()
}
func (p *weatherServiceProvider) Alerts(ctx context.Context, place weather.Place, now time.Time) ([]weather.Alert, error) {
	p.mu.Lock()
	p.alertCalls++
	err := p.alertErr
	empty := p.emptyAlerts
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if empty {
		return []weather.Alert{}, ctx.Err()
	}
	return []weather.Alert{{ID: "fixture-alert", Event: "Wind advisory", Headline: "Fixture wind advisory", Severity: "Moderate", Urgency: "Expected", Certainty: "Likely", Sent: now.Add(-time.Minute), Effective: now.Add(-time.Minute), Expires: now.Add(4 * time.Minute), Description: "Fictional source text", Instruction: "Fictional instruction"}}, ctx.Err()
}
func (p *weatherServiceProvider) AirQuality(ctx context.Context, place weather.Place, now time.Time) (weather.AirQuality, error) {
	p.mu.Lock()
	p.aqCalls++
	err := p.aqErr
	p.mu.Unlock()
	if err != nil {
		return weather.AirQuality{}, err
	}
	return weather.AirQuality{ValidAt: now, USAQI: weatherServiceNumber(0), PM25: weatherServiceNumber(0)}, ctx.Err()
}
func (p *weatherServiceProvider) Radar(ctx context.Context, place weather.Place, now time.Time) (weather.Radar, error) {
	p.mu.Lock()
	p.radarCalls++
	err := p.radarErr
	p.mu.Unlock()
	if err != nil {
		return weather.Radar{}, err
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 512, 512))); err != nil {
		return weather.Radar{}, err
	}
	return weather.Radar{ObservedAt: now.Add(-time.Minute), West: place.Longitude - 1, South: place.Latitude - 1, East: place.Longitude + 1, North: place.Latitude + 1, PNG: imageData.Bytes()}, ctx.Err()
}
func (p *weatherServiceProvider) counts() [6]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return [6]int{p.searchCalls, p.placeCalls, p.forecastCalls, p.alertCalls, p.aqCalls, p.radarCalls}
}

func weatherServiceFixture(t *testing.T) (*laraveltest.Client, models.User, models.User, *weather.Service, *weatherServiceProvider) {
	t.Helper()
	client, admin, member := preferencesHTTPFixture(t)
	client.TravelTo(time.Date(2026, time.December, 2, 14, 40, 0, 0, time.UTC))
	p := &weatherServiceProvider{}
	return client, admin, member, weather.NewService(p, p, p), p
}
func weatherServiceFeed(t *testing.T, ctx context.Context, kind string) models.WeatherFeed {
	t.Helper()
	feed, err := model.Query[models.WeatherFeed]().WhereEq("kind", kind).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return feed
}
func weatherServiceDenied(t *testing.T, err error) {
	t.Helper()
	var denied *auth.Denial
	if !errors.As(err, &denied) || denied.Status != 403 {
		t.Fatalf("weather setting mutation must reject non-administrator, got %T", err)
	}
}

func TestWeatherServiceAuthorityIsCheckedBeforeProviderOrPersistence(t *testing.T) {
	client, admin, member, s, p := weatherServiceFixture(t)
	for _, actor := range []*models.User{nil, &member} {
		ctx := auth.WithUser(client.Context(), actor)
		_, err := s.Configure(ctx, 0, -1)
		weatherServiceDenied(t, err)
		weatherServiceDenied(t, s.Disconnect(ctx, 0))
		_, err = s.Search(ctx, "Boston")
		weatherServiceDenied(t, err)
	}
	if p.counts() != [6]int{} {
		t.Fatal("denied weather request called external provider")
	}
	client.AssertDatabaseCount("weather_locations", 0)
	client.AssertDatabaseCount("weather_feeds", 0)
	actor := client.ActingAs(&admin).Context()
	first, err := s.Search(actor, " Boston ")
	if err != nil || len(first) != 1 {
		t.Fatal("administrator city search failed")
	}
	second, err := s.Search(actor, "boston")
	if err != nil || len(second) != 1 || p.counts()[0] != 1 {
		t.Fatal("same normalized search did not reuse shared results")
	}
	saved, err := s.Configure(actor, 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	if saved.GeoID != 4930956 || saved.Version != 1 || !saved.Enabled || saved.Timezone != "America/New_York" {
		t.Fatal("resolved location was not persisted")
	}
	_, err = s.Configure(actor, 1850147, 0)
	if !errors.Is(err, weather.ErrConflict) {
		t.Fatalf("stale initial location save must conflict, got %T", err)
	}
	if p.counts()[1] != 1 {
		t.Fatal("already-stale settings request needlessly called geocoder")
	}
	client.AssertDatabaseHas("households", db.Values{"id": 1, "timezone": "UTC", "version": 1})
	client.AssertDatabaseCount("weather_feeds", 4)
}

func TestWeatherServicePassiveReadsShareSnapshotsAndKeepNullableZeroValues(t *testing.T) {
	client, admin, member, s, p := weatherServiceFixture(t)
	actor := client.ActingAs(&admin).Context()
	_, err := s.Configure(actor, 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	reader := client.ActingAs(&member).Context()
	for range 3 {
		reading, err := s.Read(reader)
		if err != nil || reading.Forecast != nil || reading.ForecastStatus.State != "pending" {
			t.Fatal("unfetched weather was not honestly pending")
		}
	}
	if p.counts() != [6]int{0, 1, 0, 0, 0, 0} {
		t.Fatal("browser read called a provider")
	}
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		reading, err := s.Read(reader)
		if err != nil {
			t.Fatal(err)
		}
		if reading.Forecast == nil || reading.Forecast.Current.TemperatureC == nil || *reading.Forecast.Current.TemperatureC != 0 || reading.AQ == nil || reading.AQ.USAQI == nil || *reading.AQ.USAQI != 0 || reading.AQ.EuropeanAQI != nil {
			t.Fatal("valid zero or unavailable optional measurements were changed")
		}
		if reading.ForecastStatus.State != "fresh" || reading.AlertsStatus.State != "fresh" || reading.AQStatus.State != "fresh" || reading.Radar != nil {
			t.Fatal("independent weather snapshots did not have expected status")
		}
	}
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	if p.counts() != [6]int{0, 1, 1, 1, 1, 0} {
		t.Fatal("fresh snapshots or ordinary refresh fetched twice or loaded radar")
	}
}

func TestWeatherServiceForecastFailureDoesNotEraseSuccessfulSafetyOrAdvanceAge(t *testing.T) {
	client, admin, member, s, p := weatherServiceFixture(t)
	actor := client.ActingAs(&admin).Context()
	_, err := s.Configure(actor, 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	p.forecastErr = &weather.ProviderError{Kind: "provider_unavailable"}
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reading, err := s.Read(client.ActingAs(&member).Context())
	if err != nil {
		t.Fatal(err)
	}
	if reading.Forecast != nil || reading.ForecastStatus.State != "unavailable" || reading.AlertsStatus.State != "fresh" || len(reading.Alerts) != 1 || reading.AQStatus.State != "fresh" || reading.AQ == nil {
		t.Fatal("forecast failure contaminated independent safety streams")
	}
	p.forecastErr = nil
	client.Travel(2 * time.Minute)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	saved := weatherServiceFeed(t, client.Context(), weather.ForecastFeed)
	if saved.FetchedAt == nil || saved.Payload == "" {
		t.Fatal("due retry did not persist recovered forecast")
	}
	client.Travel(16 * time.Minute)
	p.forecastErr = &weather.ProviderError{Kind: "provider_unavailable", RetryAfter: 30 * time.Minute}
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	failed := weatherServiceFeed(t, client.Context(), weather.ForecastFeed)
	if failed.FetchedAt == nil || !failed.FetchedAt.Equal(*saved.FetchedAt) || failed.ValidAt == nil || !failed.ValidAt.Equal(*saved.ValidAt) || failed.Payload != saved.Payload || failed.FailureCount < 1 || failed.NextAttemptAt.Before(date.Now(client.Context()).Add(30*time.Minute)) {
		t.Fatal("failed fetch advanced last-good age, lost payload or ignored Retry-After")
	}
	counts := p.counts()
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	if p.counts() != counts {
		t.Fatal("immediate refresh bypassed persisted backoff")
	}
	reading, err = s.Read(client.ActingAs(&member).Context())
	if err != nil {
		t.Fatal(err)
	}
	if reading.Forecast == nil || reading.ForecastStatus.State != "stale" || reading.AlertsStatus.State != "fresh" {
		t.Fatal("recoverable stale forecast was hidden or successful alerts lost")
	}
	client.Travel(2 * time.Hour)
	reading, err = s.Read(client.ActingAs(&member).Context())
	if err != nil {
		t.Fatal(err)
	}
	if reading.Forecast != nil || reading.ForecastStatus.State != "unavailable" {
		t.Fatal("hard-expired current forecast remained visible")
	}
}

func TestWeatherServiceIndividualAlertsAndAirQualityExpireIndependently(t *testing.T) {
	client, admin, member, s, _ := weatherServiceFixture(t)
	_, err := s.Configure(client.ActingAs(&admin).Context(), 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.Travel(5 * time.Minute)
	reader := client.ActingAs(&member).Context()
	reading, err := s.Read(reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(reading.Alerts) != 0 || reading.AlertsStatus.State != "stale" || reading.Forecast == nil || reading.AQ == nil {
		t.Fatal("item expiry did not remove its alert independently or implied fresh all-clear")
	}
	client.Travel(11 * time.Minute)
	reading, err = s.Read(reader)
	if err != nil {
		t.Fatal(err)
	}
	if reading.AlertsStatus.State != "unavailable" || reading.AQStatus.State != "fresh" || reading.AQ == nil {
		t.Fatal("expired alerts poisoned otherwise current AQ")
	}
	client.Travel(2 * time.Hour)
	reading, err = s.Read(reader)
	if err != nil {
		t.Fatal(err)
	}
	if reading.AQ == nil || reading.AQStatus.State != "stale" {
		t.Fatal("modeled AQ was not retained with an explicit stale state")
	}
	client.Travel(4 * time.Hour)
	reading, err = s.Read(reader)
	if err != nil {
		t.Fatal(err)
	}
	if reading.AQ != nil || reading.AQStatus.State != "unavailable" {
		t.Fatal("expired modeled AQ remained visible")
	}
}

func TestWeatherServiceRadarIsExplicitSharedAndRevocableForApprovedDevice(t *testing.T) {
	client, admin, _, s, p := weatherServiceFixture(t)
	actor := client.ActingAs(&admin).Context()
	_, err := s.Configure(actor, 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	pending, token, err := devices.Register(client.Context(), "Weather frame")
	if err != nil {
		t.Fatal(err)
	}
	guest := auth.WithUser(client.Context(), (*models.User)(nil))
	_, err = s.Read(guest)
	if !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("uncredentialed weather read must need sign-in, got %T", err)
	}
	if err = devices.Approve(actor, pending.ID, pending.Version, pending.PairingCode, false); err != nil {
		t.Fatal(err)
	}
	device, err := devices.Resolve(client.Context(), token)
	if err != nil || device == nil {
		t.Fatal("approved device did not resolve")
	}
	reader := devices.WithCurrent(guest, device)
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.Read(reader); err != nil {
			t.Fatal(err)
		}
	}
	if p.counts()[5] != 0 {
		t.Fatal("passive device visits fetched radar")
	}
	if err = s.LoadRadar(reader); err != nil {
		t.Fatal(err)
	}
	if err = s.LoadRadar(reader); err != nil {
		t.Fatal(err)
	}
	reading, err := s.Read(reader)
	if err != nil || reading.Radar == nil || len(reading.Radar.PNG) == 0 || p.counts()[5] != 1 {
		t.Fatal("explicit radar demand did not reuse one shared image")
	}
	client.Travel(16 * time.Minute)
	reading, err = s.Read(reader)
	if err != nil || reading.Radar == nil || reading.RadarStatus.State != "stale" {
		t.Fatal("old usable observed radar lacks stale status")
	}
	client.Travel(15 * time.Minute)
	reading, err = s.Read(reader)
	if err != nil || reading.Radar != nil || reading.RadarStatus.State != "unavailable" {
		t.Fatal("hard-expired observed radar remained visible")
	}
	if err = devices.Revoke(actor, device.ID, device.Version); err != nil {
		t.Fatal(err)
	}
	revoked, err := devices.Resolve(client.Context(), token)
	if err != nil || revoked == nil {
		t.Fatal("revoked status did not resolve")
	}
	deniedReader := devices.WithCurrent(guest, revoked)
	if err = s.LoadRadar(deniedReader); err == nil {
		t.Fatal("revoked device retained radar provider access")
	}
	_, err = s.Read(deniedReader)
	if err == nil {
		t.Fatal("revoked device retained saved weather access")
	}
}

func TestWeatherServiceLocationRevisionAndDisconnectDiscardEveryOldFeed(t *testing.T) {
	client, admin, member, s, _ := weatherServiceFixture(t)
	actor := client.ActingAs(&admin).Context()
	original, err := s.Configure(actor, 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	if err = s.LoadRadar(client.ActingAs(&member).Context()); err != nil {
		t.Fatal(err)
	}
	changed, err := s.Configure(actor, 1850147, original.Version)
	if err != nil {
		t.Fatal(err)
	}
	reading, err := s.Read(client.ActingAs(&member).Context())
	if err != nil {
		t.Fatal(err)
	}
	if changed.Version != original.Version+1 || reading.Location.GeoID != 1850147 || reading.Forecast != nil || reading.AQ != nil || reading.Radar != nil || len(reading.Alerts) != 0 || reading.AlertsStatus.State != "unsupported" {
		t.Fatal("location revision exposed data from the previous city")
	}
	if err = s.Disconnect(actor, original.Version); !errors.Is(err, weather.ErrConflict) {
		t.Fatal("stale disconnect overwrote newer location")
	}
	if err = s.Disconnect(actor, changed.Version); err != nil {
		t.Fatal(err)
	}
	reading, err = s.Read(client.ActingAs(&member).Context())
	if err != nil {
		t.Fatal(err)
	}
	if reading.ForecastStatus.State != "not_connected" || reading.AlertsStatus.State != "not_connected" || reading.AQStatus.State != "not_connected" || reading.RadarStatus.State != "not_connected" {
		t.Fatal("disconnected weather still claimed active sources")
	}
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "enabled": false, "version": 3})
	client.AssertDatabaseHas("households", db.Values{"id": 1, "timezone": "UTC", "version": 1})
}

func TestWeatherServiceFailedEmptyAlertRefreshCannotClaimFreshAllClear(t *testing.T) {
	client, admin, member, s, p := weatherServiceFixture(t)
	p.emptyAlerts = true
	_, err := s.Configure(client.ActingAs(&admin).Context(), 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	before := weatherServiceFeed(t, client.Context(), weather.AlertsFeed)
	reader := client.ActingAs(&member).Context()
	initial, err := s.Read(reader)
	if err != nil || initial.AlertsStatus.State != "fresh" || len(initial.Alerts) != 0 {
		t.Fatal("validated empty alert collection was not represented as fresh")
	}
	client.Travel(3 * time.Minute)
	p.alertErr = &weather.ProviderError{Kind: "provider_unavailable"}
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	after := weatherServiceFeed(t, client.Context(), weather.AlertsFeed)
	reading, err := s.Read(reader)
	if err != nil || reading.AlertsStatus.State != "stale" || len(reading.Alerts) != 0 || after.FetchedAt == nil || before.FetchedAt == nil || !after.FetchedAt.Equal(*before.FetchedAt) || after.Payload != before.Payload {
		t.Fatal("failed empty-alert refresh advanced age or established a fresh all-clear")
	}
}

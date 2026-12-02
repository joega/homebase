//go:build integration

package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/accounts"
	"app/bootstrap"
	"app/devices"
	"app/households"
	"app/models"
	"app/people"
	"app/weather"
)

type integrationWeatherProvider struct {
	mu                                 sync.Mutex
	forecastCalls, alertCalls, aqCalls int
	entered                            chan struct{}
	release                            <-chan struct{}
	once                               sync.Once
}

func integrationWeatherPlace(id int64) weather.Place {
	if id == 1850147 {
		return weather.Place{ID: id, Name: "Tokyo", Region: "Tokyo", Country: "Japan", CountryCode: "JP", Latitude: 35.6762, Longitude: 139.6503, Timezone: "Asia/Tokyo"}
	}
	return weather.Place{ID: 4930956, Name: "Boston", Region: "Massachusetts", Country: "United States", CountryCode: "US", Latitude: 42.3601, Longitude: -71.0589, Timezone: "America/New_York"}
}
func integrationWeatherValue(value float64) *float64 { return &value }
func integrationWeatherForecast(place weather.Place, now time.Time) weather.Forecast {
	zone, _ := time.LoadLocation(place.Timezone)
	code, isDay := 2, true
	f := weather.Forecast{Timezone: place.Timezone, Current: weather.Sample{At: now.Truncate(15 * time.Minute), TemperatureC: integrationWeatherValue(0), Code: &code, IsDay: &isDay}}
	start := now.Truncate(time.Hour).Add(-2 * time.Hour)
	for hour := range 245 {
		f.Hourly = append(f.Hourly, weather.Sample{At: start.Add(time.Duration(hour) * time.Hour), TemperatureC: integrationWeatherValue(float64(hour % 10)), Code: &code, IsDay: &isDay})
	}
	local := now.In(zone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	for offset := range 10 {
		f.Daily = append(f.Daily, weather.Day{Date: day.AddDate(0, 0, offset).Format("2006-01-02"), LowC: integrationWeatherValue(0), HighC: integrationWeatherValue(10), Code: &code})
	}
	return f
}
func (p *integrationWeatherProvider) Search(ctx context.Context, q string) ([]weather.Place, error) {
	return []weather.Place{integrationWeatherPlace(4930956)}, ctx.Err()
}
func (p *integrationWeatherProvider) Place(ctx context.Context, id int64) (weather.Place, error) {
	return integrationWeatherPlace(id), ctx.Err()
}
func (p *integrationWeatherProvider) Forecast(ctx context.Context, place weather.Place, now time.Time) (weather.Forecast, error) {
	p.mu.Lock()
	p.forecastCalls++
	p.mu.Unlock()
	if p.entered != nil {
		p.once.Do(func() { close(p.entered) })
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return weather.Forecast{}, ctx.Err()
		}
	}
	return integrationWeatherForecast(place, now), ctx.Err()
}
func (p *integrationWeatherProvider) Alerts(ctx context.Context, place weather.Place, now time.Time) ([]weather.Alert, error) {
	p.mu.Lock()
	p.alertCalls++
	p.mu.Unlock()
	return []weather.Alert{}, ctx.Err()
}
func (p *integrationWeatherProvider) AirQuality(ctx context.Context, place weather.Place, now time.Time) (weather.AirQuality, error) {
	p.mu.Lock()
	p.aqCalls++
	p.mu.Unlock()
	return weather.AirQuality{ValidAt: now, USAQI: integrationWeatherValue(0)}, ctx.Err()
}
func (p *integrationWeatherProvider) Radar(context.Context, weather.Place, time.Time) (weather.Radar, error) {
	return weather.Radar{}, errors.New("radar was not requested by this test")
}
func (p *integrationWeatherProvider) counts() [3]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return [3]int{p.forecastCalls, p.alertCalls, p.aqCalls}
}

func weatherApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, context.Context, context.Context) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, _ := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	second, _ := application(t, vars)
	owner, err := accounts.CreateAdministrator(first.Context(ctx), "Weather administrator", "weather-admin@example.invalid", householdPassword(t))
	checked(t, "create weather administrator", err)
	firstActor := auth.WithUser(first.Context(ctx), &owner)
	otherOwner := owner
	secondActor := auth.WithUser(second.Context(ctx), &otherOwner)
	_, err = households.Setup(firstActor, households.SetupInput{Name: "Weather test home", Timezone: "UTC"})
	checked(t, "configure weather test home", err)
	return first, second, firstActor, secondActor
}
func integrationWeatherFeed(t *testing.T, ctx context.Context, kind string) models.WeatherFeed {
	t.Helper()
	feed, err := model.Query[models.WeatherFeed]().WhereEq("kind", kind).First(ctx)
	checked(t, "read saved weather stream", err)
	return feed
}
func waitWeatherEntered(t *testing.T, ctx context.Context, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("provider did not enter before deadline")
	}
}
func waitWeatherResult(t *testing.T, ctx context.Context, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		t.Fatal("weather operation did not finish before deadline")
		return ctx.Err()
	}
}

func TestWeatherPostgresLocationCompareAndSwapIsAtomic(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := weatherApplications(t, ctx)
	provider := &integrationWeatherProvider{}
	one, two := weather.NewService(provider, provider, provider), weather.NewService(provider, provider, provider)
	ids := []int64{4930956, 1850147}
	winner := conflictingEdits(t, ctx, weather.ErrConflict,
		func() error { _, err := one.Configure(firstActor, ids[0], 0); return err },
		func() error { _, err := two.Configure(secondActor, ids[1], 0); return err })
	saved, err := weather.CurrentLocation(second.Context(ctx))
	checked(t, "read concurrent location winner", err)
	if saved == nil || saved.ID != 1 || saved.Version != 1 || saved.GeoID != ids[winner] || !saved.Enabled {
		t.Fatal("competing initial weather settings partially persisted or lost their winner")
	}
	householdCount(t, first.Context(ctx), "weather_locations", 1)
	householdCount(t, first.Context(ctx), "weather_feeds", 4)
	feeds, err := model.Query[models.WeatherFeed]().Get(second.Context(ctx))
	checked(t, "read competing setup feed generations", err)
	for _, feed := range feeds {
		if feed.LocationVersion != 1 || feed.WeatherLocationID != saved.ID || feed.Payload != "" {
			t.Fatal("initial location setup left a partial feed generation")
		}
	}
	winner = conflictingEdits(t, ctx, weather.ErrConflict,
		func() error { _, err := one.Configure(firstActor, ids[0], saved.Version); return err },
		func() error { _, err := two.Configure(secondActor, ids[1], saved.Version); return err })
	current, err := weather.CurrentLocation(first.Context(ctx))
	checked(t, "read winning location update", err)
	if current == nil || current.Version != 2 || current.GeoID != ids[winner] {
		t.Fatal("competing weather edits advanced revision incorrectly")
	}
	if err := two.Disconnect(secondActor, saved.Version); !errors.Is(err, weather.ErrConflict) {
		t.Fatalf("stale disconnect must conflict, got %T", err)
	}
	home, err := model.Find[models.Household](second.Context(ctx), int64(1))
	checked(t, "read household after weather edits", err)
	if home.Timezone != "UTC" || home.Version != 1 {
		t.Fatal("weather location changed household date settings")
	}
}

func TestWeatherPostgresIndependentWorkersCoalesceSharedRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := weatherApplications(t, ctx)
	release := make(chan struct{})
	provider := &integrationWeatherProvider{entered: make(chan struct{}), release: release}
	one, two := weather.NewService(provider, provider, provider), weather.NewService(provider, provider, provider)
	_, err := one.Configure(firstActor, 4930956, 0)
	checked(t, "select shared weather location", err)
	done := make(chan error, 1)
	go func() { done <- one.Refresh(first.Context(ctx)) }()
	waitWeatherEntered(t, ctx, provider.entered)
	checked(t, "join another worker while forecast lease is held", two.Refresh(second.Context(ctx)))
	close(release)
	checked(t, "complete first shared weather refresh", waitWeatherResult(t, ctx, done))
	if provider.counts() != [3]int{1, 1, 1} {
		t.Fatalf("workers did not coalesce independent feed fetches: %v", provider.counts())
	}
	reading, err := two.Read(secondActor)
	checked(t, "read shared snapshots through another application", err)
	if reading.Forecast == nil || reading.AQ == nil || reading.ForecastStatus.State != "fresh" || reading.AlertsStatus.State != "fresh" {
		t.Fatal("shared results were not visible across independent connections")
	}
	checked(t, "repeat due-aware refresh through another worker", two.Refresh(second.Context(ctx)))
	if provider.counts() != [3]int{1, 1, 1} {
		t.Fatal("new worker or browser revived a provider polling loop")
	}
	for _, kind := range []string{weather.ForecastFeed, weather.AlertsFeed, weather.AQFeed} {
		feed := integrationWeatherFeed(t, first.Context(ctx), kind)
		if feed.LeaseToken != "" || feed.LeaseUntil != nil || feed.FetchedAt == nil {
			t.Fatal("completed feed did not release its shared lease")
		}
	}
}

func TestWeatherPostgresOldLocationCannotPublishAfterNewSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := weatherApplications(t, ctx)
	release := make(chan struct{})
	oldProvider := &integrationWeatherProvider{entered: make(chan struct{}), release: release}
	newProvider := &integrationWeatherProvider{}
	oldService, newService := weather.NewService(oldProvider, oldProvider, oldProvider), weather.NewService(newProvider, newProvider, newProvider)
	original, err := oldService.Configure(firstActor, 4930956, 0)
	checked(t, "select old-location fixture", err)
	done := make(chan error, 1)
	go func() { done <- oldService.Refresh(first.Context(ctx)) }()
	waitWeatherEntered(t, ctx, oldProvider.entered)
	changed, err := newService.Configure(secondActor, 1850147, original.Version)
	checked(t, "change location while provider result is in flight", err)
	checked(t, "refresh new location before old result returns", newService.Refresh(second.Context(ctx)))
	before := integrationWeatherFeed(t, second.Context(ctx), weather.ForecastFeed)
	close(release)
	checked(t, "finish superseded old-location work", waitWeatherResult(t, ctx, done))
	after := integrationWeatherFeed(t, first.Context(ctx), weather.ForecastFeed)
	if after.LocationVersion != changed.Version || after.Payload != before.Payload || after.FetchedAt == nil || before.FetchedAt == nil || !after.FetchedAt.Equal(*before.FetchedAt) {
		t.Fatal("late provider completion overwrote the newer location generation")
	}
	reading, err := newService.Read(secondActor)
	checked(t, "read weather after late old-location completion", err)
	if reading.Location == nil || reading.Location.GeoID != 1850147 || reading.Forecast == nil || reading.Forecast.Timezone != "Asia/Tokyo" || reading.AlertsStatus.State != "unsupported" {
		t.Fatal("old-city weather escaped into the new location view")
	}
	if oldProvider.counts() != [3]int{1, 0, 0} {
		t.Fatal("superseded work fetched additional old-location safety streams")
	}
}

func TestWeatherPostgresCancellationReleasesLeaseWithoutPublishing(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, _ := weatherApplications(t, ctx)
	never := make(chan struct{})
	provider := &integrationWeatherProvider{entered: make(chan struct{}), release: never}
	s := weather.NewService(provider, provider, provider)
	_, err := s.Configure(firstActor, 4930956, 0)
	checked(t, "select cancellation fixture", err)
	work, stop := context.WithCancel(first.Context(ctx))
	done := make(chan error, 1)
	go func() { done <- s.Refresh(work) }()
	waitWeatherEntered(t, ctx, provider.entered)
	stop()
	if err := waitWeatherResult(t, ctx, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled refresh must retain cancellation, got %T", err)
	}
	saved := integrationWeatherFeed(t, second.Context(ctx), weather.ForecastFeed)
	if saved.Payload != "" || saved.FetchedAt != nil || saved.LeaseToken != "" || saved.LeaseUntil != nil || saved.LastError != "cancelled" || saved.FailureCount != 1 || !saved.NextAttemptAt.After(time.Now().UTC()) {
		t.Fatal("cancelled fetch published partial data, leaked its lease or lost retry bounds")
	}
	if provider.counts() != [3]int{1, 0, 0} {
		t.Fatal("cancelled refresh continued into other provider streams")
	}
}

func TestWeatherPostgresMigrationPreservesM1cAccountsPeopleAndDevices(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	options.Migrations = append([]db.Migration(nil), options.Migrations[:6]...)
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, err := laravel.New(options)
	checked(t, "build M1c application", err)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close old migration fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	admin, err := accounts.CreateAdministrator(old.Context(ctx), "Retained administrator", "weather-migration@example.invalid", householdPassword(t))
	checked(t, "create M1c account", err)
	actor := auth.WithUser(old.Context(ctx), &admin)
	_, err = households.Setup(actor, households.SetupInput{Name: "Retained home", Timezone: "America/New_York", CreateProfile: true})
	checked(t, "create M1c household/person", err)
	beforeUser, err := model.Find[models.User](old.Context(ctx), admin.ID)
	checked(t, "read M1c account link", err)
	if beforeUser.PersonID == nil {
		t.Fatal("fixture failed to link administrator person")
	}
	beforePerson, err := people.Find(actor, *beforeUser.PersonID)
	checked(t, "read retained M1c person", err)
	checked(t, "archive retained M1c person", people.Archive(actor, beforePerson.ID, beforePerson.Version))
	beforePerson, err = people.Find(actor, beforePerson.ID)
	checked(t, "read archived person", err)
	device, token, err := devices.Register(old.Context(ctx), "Retained frame")
	checked(t, "register M1c device", err)
	checked(t, "approve M1c device", devices.Approve(actor, device.ID, device.Version, device.PairingCode, true))
	_, err = devices.SavePreferences(old.Context(ctx), token, devices.PreferencesInput{Layout: "personal", Version: 1})
	checked(t, "save retained M1c preferences", err)
	beforeDevice, err := devices.Find(actor, device.ID)
	checked(t, "read M1c device", err)
	closed := old
	old = nil
	checked(t, "close M1c before weather migration", closed.Close())
	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	user, err := model.Find[models.User](upgraded.Context(ctx), admin.ID)
	checked(t, "read preserved account", err)
	if user.ID != beforeUser.ID || user.Role != beforeUser.Role || user.Password != beforeUser.Password || user.Email != beforeUser.Email || user.PersonID == nil || *user.PersonID != *beforeUser.PersonID || !user.CreatedAt.Equal(beforeUser.CreatedAt) || !user.UpdatedAt.Equal(beforeUser.UpdatedAt) {
		t.Fatal("weather migration changed existing account credentials, link or authority")
	}
	person, err := model.Find[models.Person](upgraded.Context(ctx), beforePerson.ID)
	checked(t, "read preserved person", err)
	if person.Name != beforePerson.Name || person.Version != beforePerson.Version || person.ArchivedAt == nil || beforePerson.ArchivedAt == nil || !person.ArchivedAt.Equal(*beforePerson.ArchivedAt) {
		t.Fatal("weather migration changed retained person identity/history")
	}
	stored, err := model.Find[models.Device](upgraded.Context(ctx), device.ID)
	checked(t, "read preserved approved frame", err)
	if stored.TokenHash != beforeDevice.TokenHash || stored.State != beforeDevice.State || stored.Version != beforeDevice.Version || stored.PreferencesVersion != beforeDevice.PreferencesVersion || stored.Layout != "personal" || stored.ApprovedBy == nil || beforeDevice.ApprovedBy == nil || *stored.ApprovedBy != *beforeDevice.ApprovedBy {
		t.Fatal("weather migration changed device authority, credential or preferences")
	}
	resolved, err := devices.Resolve(upgraded.Context(ctx), token)
	checked(t, "resolve retained device credential", err)
	if resolved == nil || resolved.ID != device.ID {
		t.Fatal("weather migration invalidated existing device access")
	}
	householdCount(t, upgraded.Context(ctx), "weather_locations", 0)
	householdCount(t, upgraded.Context(ctx), "weather_feeds", 0)
	p := &integrationWeatherProvider{}
	s := weather.NewService(p, p, p)
	_, err = s.Configure(auth.WithUser(upgraded.Context(ctx), &user), 4930956, 0)
	checked(t, "configure first weather location after upgrade", err)
	householdCount(t, upgraded.Context(ctx), "weather_feeds", 4)
}

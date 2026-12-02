package feature_test

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/accounts"
	"app/households"
	"app/models"
	"app/services"
	"app/tests"
	"app/weather"
)

func weatherHTTPFixture(t *testing.T) (*laraveltest.Client, models.User, models.User, *weather.Service, *weatherServiceProvider) {
	t.Helper()
	client, admin, member, s, p := weatherServiceFixture(t)
	services.From(client.Context()).Weather = s
	return client, admin, member, s, p
}
func weatherHTTPConfigure(t *testing.T, client *laraveltest.Client, admin models.User) {
	t.Helper()
	response := client.NewBrowser().ActingAs(&admin).WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"4930956"}, "version": {"0"}})
	if response.Status != 302 && response.Status != 303 {
		t.Fatalf("valid weather configuration returned status %d", response.Status)
	}
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 4930956, "version": 1, "enabled": true})
}
func weatherHTTPDenied(t *testing.T, response *webtest.Response) {
	t.Helper()
	if response.Status == 403 {
		return
	}
	if response.Status == 302 || response.Status == 303 {
		u, err := url.Parse(response.Header.Get("Location"))
		if err == nil && u.Path == "/login" {
			return
		}
	}
	t.Fatalf("weather administrative request was not denied, status %d", response.Status)
}
func weatherHTTPRedirect(t *testing.T, response *webtest.Response) {
	t.Helper()
	if response.Status != 302 && response.Status != 303 {
		t.Fatalf("weather action expected redirect, got %d", response.Status)
	}
}

func TestWeatherHTTPRequiresAccountsOrApprovedDeviceAndAdminForSharedChanges(t *testing.T) {
	client, admin, member, _, p := weatherHTTPFixture(t)
	for _, path := range []string{"/weather", "/preview/weather", "/settings/weather"} {
		client.NewBrowser().WithoutRedirects().Get(path).AssertRedirect("/login")
	}
	memberBrowser := client.NewBrowser().ActingAs(&member)
	memberBrowser.Get("/weather").AssertOK().AssertHeader("Cache-Control", "no-store").AssertDontSee("Boston")
	weatherHTTPDenied(t, memberBrowser.WithoutRedirects().Get("/settings/weather?q=Boston"))
	for _, path := range []string{"/settings/weather", "/settings/weather/disconnect", "/weather/refresh"} {
		weatherHTTPDenied(t, memberBrowser.WithoutRedirects().Post(path, url.Values{"location_id": {"4930956"}, "version": {"0"}, "role": {"admin"}, "user_id": {deviceVersion(admin.ID)}}))
	}
	if p.counts() != [6]int{} {
		t.Fatal("unauthorized request or passive unconfigured view called a weather provider")
	}
	manager := client.NewBrowser().ActingAs(&admin)
	browser, pending := requestedBrowser(t, client, "Weather HTTP display")
	browser.WithoutRedirects().Get("/weather").AssertRedirect("/device")
	approveBrowser(t, manager, pending, false)
	browser.Get("/weather").AssertOK().AssertDontSee("Boston")
	weatherHTTPDenied(t, browser.WithoutRedirects().Get("/settings/weather"))
	weatherHTTPDenied(t, browser.WithoutRedirects().Post("/weather/refresh", nil))
	manager.WithoutRedirects().Post(devicePath(pending)+"/revoke", url.Values{"version": {"2"}}).AssertRedirect(devicePath(pending))
	browser.WithoutRedirects().Get("/weather").AssertRedirect("/device")
	browser.WithoutRedirects().Get("/preview/weather").AssertRedirect("/device")
	client.AssertDatabaseCount("weather_locations", 0)
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
}

func TestWeatherHTTPSettingsResolveProviderIdentityAndRetainConflicts(t *testing.T) {
	client, admin, _, _, p := weatherHTTPFixture(t)
	manager := client.NewBrowser().ActingAs(&admin)
	manager.Get("/settings/weather?q=Boston").AssertOK().AssertSee("Boston").AssertSee("Massachusetts")
	if p.counts()[0] != 1 {
		t.Fatal("city search did not use injected server provider")
	}
	response := manager.WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"4930956"}, "version": {"0"}, "name": {"Forged private house"}, "latitude": {"0"}, "longitude": {"0"}, "timezone": {"Local"}, "role": {"member"}})
	weatherHTTPRedirect(t, response)
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 4930956, "name": "Boston", "latitude": 42.3601, "longitude": -71.0589, "timezone": "America/New_York", "enabled": true, "version": 1})
	manager.Get("/weather").AssertOK().AssertSee("Boston").AssertSee("Open-Meteo").AssertDontSee("Forged private house")
	manager.Post("/settings/weather", url.Values{"location_id": {"1850147"}, "version": {"0"}, "query": {"Tokyo"}}).AssertStatus(409).AssertSee("saved").AssertSee("1850147")
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 4930956, "version": 1})
	manager.Post("/settings/weather", url.Values{"location_id": {"0"}, "version": {"1"}}).AssertUnprocessable()
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 4930956, "version": 1})
	weatherHTTPRedirect(t, manager.WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"1850147"}, "version": {"1"}}))
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 1850147, "name": "Tokyo", "version": 2})
	manager.Post("/settings/weather/disconnect", url.Values{"version": {"1"}}).AssertStatus(409)
	weatherHTTPRedirect(t, manager.WithoutRedirects().Post("/settings/weather/disconnect", url.Values{"version": {"2"}}))
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "enabled": false, "version": 3})
	manager.Get("/weather").AssertOK().AssertDontSee("Current model conditions")
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House", "timezone": "UTC", "version": 1})
}

func TestWeatherHTTPReadsSelectionsAndUnitsNeverPollOrRewriteSnapshots(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	// An explicit call also supports an asynchronously queued test connection;
	// an already fresh feed is due-aware and makes no second provider request.
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reader := client.NewBrowser().ActingAs(&member)
	other := client.NewBrowser().ActingAs(&member)
	stored := weatherServiceFeed(t, client.Context(), weather.ForecastFeed)
	forecast := weatherServiceForecast(weatherServicePlace(4930956), client.Now())
	hour := forecast.Hourly[5].At.Unix()
	path := "/weather?hour=" + strconv.FormatInt(hour, 10) + "&expanded=1"
	counts := p.counts()
	initial := reader.Get("/weather").AssertOK().AssertSee("Boston").AssertSee("Current model conditions")
	if strings.Count(initial.Body, `<details class="weather-day"`) != 5 || strings.Count(initial.Body, `class="weather-hour-link"`) != 25 {
		t.Fatal("initial forecast did not expose five days plus current and next24 hourly samples")
	}
	expanded := reader.Get(path).AssertOK().AssertSee("Selected-hour conditions")
	if strings.Count(expanded.Body, `<details class="weather-day"`) != 10 {
		t.Fatal("expanded view did not expose ten forecast dates")
	}
	fragment := reader.WithHeader("HX-Request", "true").Get(path+"&version=1").AssertOK().AssertHeader("Cache-Control", "no-store").AssertHeaderContains("Vary", "HX-Request")
	if !strings.Contains(fragment.Body, `id="weather-content"`) || strings.Contains(fragment.Body, "<!doctype") || strings.Contains(fragment.Body, "<html") || strings.Contains(fragment.Body, "/weather/units") || strings.Contains(fragment.Body, "Load observed radar") {
		t.Fatal("hourly fragment replaced outer document, unit form or independent safety/radar controls")
	}
	reader.Get("/weather?hour=946684800").AssertNotFound()
	unitResponse := reader.WithoutRedirects().Post("/weather/units", url.Values{"unit": {"c"}, "hour": {strconv.FormatInt(hour, 10)}, "expanded": {"1"}, "device_id": {"999"}, "role": {"admin"}, "return_to": {"https://untrusted.example.invalid/"}})
	weatherHTTPRedirect(t, unitResponse)
	unitResponse.AssertCookie("homebase_weather_units", "c")
	destination, err := url.Parse(unitResponse.Header.Get("Location"))
	if err != nil || destination.Path != "/weather" || destination.Host != "" && destination.Host != "example.com" || destination.Query().Get("hour") != strconv.FormatInt(hour, 10) {
		t.Fatal("unit selection lost context or trusted an external redirect")
	}
	reader.Get("/weather").AssertOK().AssertSeeHTML(`value="c" selected`)
	other.Get("/weather").AssertOK().AssertSeeHTML(`value="auto" selected`)
	reader.Post("/weather/units", url.Values{"unit": {"kelvin"}}).AssertUnprocessable()
	reader.Get("/weather").AssertOK().AssertSeeHTML(`value="c" selected`)
	reader.Get("/").AssertOK().AssertSee("Boston").AssertSee("Open-Meteo")
	if p.counts() != counts {
		t.Fatal("weather/Today visits, selections or unit changes contacted a provider")
	}
	after := weatherServiceFeed(t, client.Context(), weather.ForecastFeed)
	if after.Payload != stored.Payload || after.FetchedAt == nil || stored.FetchedAt == nil || !after.FetchedAt.Equal(*stored.FetchedAt) || !after.NextAttemptAt.Equal(stored.NextAttemptAt) {
		t.Fatal("view selection or units changed canonical payload or refresh age")
	}
	client.AssertDatabaseCount("devices", 0)
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
}

func TestWeatherHTTPMutationsRequireCSRFIncludingBrowserPreferencesAndRadar(t *testing.T) {
	client, admin, member, _, _ := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	manager := client.NewBrowser().ActingAs(&admin).WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/settings/weather", "/settings/weather/disconnect", "/weather/refresh"} {
		manager.Post(path, url.Values{"location_id": {"1850147"}, "version": {"1"}}).AssertStatus(419)
	}
	reader := client.NewBrowser().ActingAs(&member).WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/weather/units", "/weather/radar", "/preview/weather/units", "/preview/weather/radar"} {
		reader.Post(path, url.Values{"unit": {"c"}}).AssertStatus(419)
	}
	token := csrf(t, reader, "/weather")
	reader.WithoutRedirects().Post("/weather/units", url.Values{"_token": {token}, "unit": {"c"}}).AssertCookie("homebase_weather_units", "c")
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 4930956, "version": 1, "enabled": true})
}

func TestWeatherHTTPRadarServesOnlyExactAuthorizedSavedFrame(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	reader := client.NewBrowser().ActingAs(&member)
	reader.Get("/weather").AssertOK()
	if p.counts()[5] != 0 {
		t.Fatal("opening weather loaded radar without explicit demand")
	}
	weatherHTTPRedirect(t, reader.WithoutRedirects().Post("/weather/radar", url.Values{"version": {"1"}}))
	reading, err := s.Read(client.ActingAs(&member).Context())
	if err != nil || reading.Location == nil || reading.Radar == nil {
		t.Fatal("explicit radar request did not save an observed image")
	}
	path := "/weather/radar/image?version=" + strconv.FormatInt(reading.Location.Version, 10) + "&time=" + strconv.FormatInt(reading.Radar.ObservedAt.Unix(), 10)
	image := reader.Get(path).AssertOK().AssertHeader("Content-Type", "image/png").AssertHeader("Cache-Control", "no-store")
	if !strings.HasPrefix(image.Body, "\x89PNG\r\n\x1a\n") {
		t.Fatal("radar image route did not return a real PNG")
	}
	reader.Get("/weather").AssertOK().AssertSee("Observed").AssertSee("NOAA")
	count := p.counts()
	reader.Get(path).AssertOK()
	weatherHTTPRedirect(t, reader.WithoutRedirects().Post("/weather/radar", url.Values{"version": {"1"}}))
	if p.counts() != count {
		t.Fatal("radar image delivery or repeated recent demand refetched provider")
	}
	wrong := reader.Get("/weather/radar/image?version=999&time=" + strconv.FormatInt(reading.Radar.ObservedAt.Unix(), 10))
	if wrong.Status != 404 && wrong.Status != 410 {
		t.Fatal("radar image accepted a different location generation")
	}
	client.NewBrowser().WithoutRedirects().Get(path).AssertRedirect("/login")
	weatherHTTPRedirect(t, client.NewBrowser().ActingAs(&admin).WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"1850147"}, "version": {"1"}}))
	old := reader.Get(path)
	if old.Status != 404 && old.Status != 410 {
		t.Fatal("old city radar remained accessible after location changed")
	}
}

func TestWeatherHTTPPreviewIsReadOnlyAndCannotBecomeRealWeather(t *testing.T) {
	client, _, member, _, p := weatherHTTPFixture(t)
	reader := client.NewBrowser().ActingAs(&member)
	for _, scenario := range []string{"ready", "stale", "unavailable", "mixed", "alert", "empty"} {
		response := reader.Get("/preview/weather?scenario="+scenario).AssertOK().AssertHeader("Cache-Control", "no-store").AssertSee("Demo weather")
		expected := map[string]string{"ready": "fresh", "stale": "stale", "unavailable": "unavailable", "mixed": "unavailable", "alert": "fresh", "empty": "unavailable"}[scenario]
		weatherHTTPForecastState(t, response.Body, expected)
		if scenario == "ready" || scenario == "stale" || scenario == "mixed" {
			response.AssertSee("Boston")
		}
		if scenario == "stale" {
			response.AssertSee("Out of date")
		}
		if scenario == "unavailable" {
			response.AssertSee("Unavailable").AssertDontSee("Partly cloudy")
		}
		if scenario == "alert" {
			response.AssertDontSee("No active alerts")
		}
	}
	reader.Get("/preview/weather?scenario=not-a-scenario").AssertNotFound()
	response := reader.WithoutRedirects().Post("/preview/weather/units", url.Values{"unit": {"c"}, "scenario": {"ready"}})
	weatherHTTPRedirect(t, response)
	response.AssertCookie("homebase_weather_units", "c")
	radarResponse := reader.Post("/preview/weather/radar", url.Values{"scenario": {"stale"}, "version": {"1"}}).AssertOK().AssertSee("Demo weather")
	weatherHTTPForecastState(t, radarResponse.Body, "stale")
	pattern := regexp.MustCompile(`(?:src|href)="(/preview/weather/radar/image[^\"]*)"`)
	match := pattern.FindStringSubmatch(radarResponse.Body)
	if len(match) != 2 {
		t.Fatal("demo radar demand did not render a local image URL")
	}
	reader.Get(html.UnescapeString(match[1])).AssertOK().AssertHeader("Content-Type", "image/png")
	reader.Get("/weather?demo=1&scenario=ready").AssertOK().AssertDontSee("Demo weather").AssertDontSee("Boston").AssertDontSee("Partly cloudy")
	reader.Get("/").AssertOK().AssertDontSee("Boston").AssertDontSee("Open-Meteo (demo)")
	if p.counts() != [6]int{} {
		t.Fatal("fictional preview or disconnected page called a real provider")
	}
	client.AssertDatabaseCount("weather_locations", 0)
	client.AssertDatabaseCount("weather_feeds", 0)
	client.AssertDatabaseCount("jobs", 0)
	client.AssertDatabaseCount("households", 1)
	client.AssertDatabaseCount("people", 1)
}

func TestWeatherHTTPPreviewRoutesAreAbsentInProductionAndStaging(t *testing.T) {
	for _, env := range []string{"production", "staging"} {
		t.Run(env, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": env}))
			p := &weatherServiceProvider{}
			s := weather.NewService(p, p, p)
			services.From(client.Context()).Weather = s
			admin, err := accounts.CreateAdministrator(client.Context(), "Weather administrator", "weather-preview@example.invalid", "weather administrator password")
			if err != nil {
				t.Fatal(err)
			}
			_, err = households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: "Real home", Timezone: "UTC"})
			if err != nil {
				t.Fatal(err)
			}
			browser := client.NewBrowser().ActingAs(&admin)
			for _, path := range []string{"/preview/weather", "/preview/weather?scenario=ready", "/preview/weather/radar/image?version=1&time=1"} {
				browser.Get(path).AssertNotFound()
				client.NewBrowser().Get(path).AssertNotFound()
			}
			for _, path := range []string{"/preview/weather/units", "/preview/weather/radar"} {
				browser.Post(path, url.Values{"unit": {"c"}, "scenario": {"ready"}}).AssertNotFound()
			}
			browser.Get("/weather?demo=1&scenario=ready").AssertOK().AssertDontSee("Demo weather").AssertDontSee("Boston")
			if p.counts() != [6]int{} {
				t.Fatal("production route check called providers")
			}
		})
	}
}

func TestWeatherHTTPCannotBypassHouseholdSetup(t *testing.T) {
	client := tests.New(t)
	p := &weatherServiceProvider{}
	services.From(client.Context()).Weather = weather.NewService(p, p, p)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "weather-unconfigured@example.invalid", "administrator test password")
	if err != nil {
		t.Fatal(err)
	}
	member, err := accounts.Create(client.Context(), "Member", "weather-member@example.invalid", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []*models.User{&admin, &member} {
		browser := client.NewBrowser().ActingAs(user)
		for _, path := range []string{"/weather", "/preview/weather"} {
			browser.WithoutRedirects().Get(path).AssertRedirect("/")
		}
	}
	if p.counts() != [6]int{} {
		t.Fatal("unconfigured household contacted providers")
	}
	client.AssertDatabaseCount("weather_locations", 0)
	client.AssertDatabaseCount("weather_feeds", 0)
}

type weatherHTTPRain struct{ *weatherServiceProvider }

func (p weatherHTTPRain) Forecast(ctx context.Context, place weather.Place, now time.Time) (weather.Forecast, error) {
	f, err := p.weatherServiceProvider.Forecast(ctx, place, now)
	code := 61
	f.Current.Code = &code
	return f, err
}

func TestWeatherHTTPTodayUsesRealCanonicalWeatherWithoutCallingProvidersOnRead(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	s.Forecasts = weatherHTTPRain{p}
	_, err := s.Configure(client.ActingAs(&admin).Context(), 4930956, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reader := client.NewBrowser().ActingAs(&member)
	before := p.counts()
	reader.Get("/").AssertOK().AssertSee("Boston").AssertSee("Light rain").AssertSee("Open-Meteo").AssertDontSee("Partly cloudy")
	reader.Post("/weather/units", url.Values{"unit": {"c"}})
	reader.Get("/").AssertOK().AssertSee("Boston").AssertSee("Light rain")
	if p.counts() != before {
		t.Fatal("Today or unit preference created a provider polling loop")
	}
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member"})
	// The location setting belongs to the household; account/avatar context cannot change it.
	stored, err := model.Find[models.WeatherLocation](auth.WithUser(client.Context(), &member), int64(1))
	if err != nil || stored.GeoID != 4930956 || stored.Version != 1 {
		t.Fatal("reading Today altered household weather identity")
	}
}

func TestWeatherHTTPFailedOrExpiredEmptyAlertsNeverRenderAllClear(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	p.emptyAlerts = true
	weatherHTTPConfigure(t, client, admin)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reader := client.NewBrowser().ActingAs(&member)
	reader.Get("/weather").AssertOK().AssertSee("No active alerts").AssertSee("Current model conditions")
	client.Travel(3 * time.Minute)
	p.alertErr = &weather.ProviderError{Kind: "provider_unavailable"}
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reader.Get("/weather").AssertOK().AssertDontSee("No active alerts").AssertSee("Out of date").AssertSee("Current model conditions").AssertSee("Modeled CAMS")
	client.Travel(13 * time.Minute)
	reader.Get("/weather").AssertOK().AssertDontSee("No active alerts").AssertSee("Unavailable").AssertSee("Current model conditions")
}

func TestWeatherHTTPHXHistoryRestoreReturnsDocumentRatherThanFragment(t *testing.T) {
	client, admin, member, s, _ := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	response := client.NewBrowser().ActingAs(&member).WithHeader("HX-Request", "true").WithHeader("HX-History-Restore-Request", "true").Get("/weather").AssertOK().AssertHeader("Cache-Control", "no-store")
	if !strings.Contains(strings.ToLower(response.Body), "<!doctype html>") || !strings.Contains(response.Body, `id="weather-content"`) || !strings.Contains(response.Body, "Official alerts") {
		t.Fatal("htmx history restore omitted the complete authorized weather document")
	}
}

type weatherHTTPTextSafety struct{ *weatherServiceProvider }

func (p weatherHTTPTextSafety) Alerts(ctx context.Context, place weather.Place, now time.Time) ([]weather.Alert, error) {
	alerts, err := p.weatherServiceProvider.Alerts(ctx, place, now)
	if len(alerts) > 0 {
		alerts[0].Headline = `<script>alert("fictional")</script>`
		alerts[0].Description = `<img src=x onerror="fictional()">`
		alerts[0].Instruction = `First line` + "\n" + `Second line <b>verbatim</b>`
	}
	return alerts, err
}

func TestWeatherHTTPOfficialTextRemainsEscapedProviderContent(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	s.Safety = weatherHTTPTextSafety{p}
	weatherHTTPConfigure(t, client, admin)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	response := client.NewBrowser().ActingAs(&member).Get("/weather").AssertOK()
	if strings.Contains(response.Body, `<script>alert("fictional")</script>`) || strings.Contains(response.Body, `<img src=x onerror="fictional()">`) || !strings.Contains(response.Body, "&lt;script&gt;") || !strings.Contains(response.Body, "&lt;img") || !strings.Contains(response.Body, "&lt;b&gt;verbatim&lt;/b&gt;") {
		t.Fatal("official alert wording was interpreted as HTML or discarded rather than displayed as escaped source text")
	}
}

func weatherHTTPForecastState(t *testing.T, body, want string) {
	t.Helper()
	match := regexp.MustCompile(`<div id="weather-content"[^>]*data-state="([^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 || match[1] != want {
		t.Fatalf("forecast state = %v, want %s", match, want)
	}
}

func TestWeatherHTTPFragmentsCannotMixOldLocationWithNewSavedForecast(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reader := client.NewBrowser().ActingAs(&member)
	hourly := weatherServiceForecast(weatherServicePlace(4930956), client.Now()).Hourly[5].At.Unix()
	selected := "/weather?hour=" + strconv.FormatInt(hourly, 10) + "&expanded=1"
	hx := reader.WithHeader("HX-Request", "true")
	hx.Get(selected + "&version=1").AssertOK().AssertSee("Selected-hour conditions")
	hx.Get(selected).AssertStatus(409).AssertHeader("X-Weather-Location-Changed", "true").AssertHeader("Cache-Control", "no-store").AssertSee("Load the saved weather")
	weatherHTTPRedirect(t, client.NewBrowser().ActingAs(&admin).WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"1850147"}, "version": {"1"}}))
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	before := p.counts()
	stale := hx.Get(selected+"&version=1").AssertStatus(409).AssertHeader("X-Weather-Location-Changed", "true").AssertHeader("Cache-Control", "no-store").AssertSee("Load the saved weather").AssertDontSee("Tokyo")
	if strings.Contains(stale.Body, `id="weather-content"`) || strings.Contains(stale.Body, `class="weather-temperature"`) {
		t.Fatal("conflicting fragment returned a new-city forecast eligible for swapping into the old page")
	}
	reader.Get("/weather?version=1").AssertOK().AssertSee("Tokyo").AssertDontSee("Boston")
	restored := hx.WithHeader("HX-History-Restore-Request", "true").Get(selected + "&version=1").AssertOK().AssertSee("Tokyo")
	if !strings.Contains(strings.ToLower(restored.Body), "<!doctype html>") {
		t.Fatal("history restore could not explicitly load the newly saved location")
	}
	hx.Get(selected + "&version=2").AssertOK().AssertSee("Selected-hour conditions")
	if p.counts() != before {
		t.Fatal("location conflict/recovery views called a provider")
	}
	client.AssertDatabaseHas("weather_locations", db.Values{"id": 1, "geo_id": 1850147, "version": 2})
}

type weatherHTTPNullCurrent struct{ *weatherServiceProvider }

func (p weatherHTTPNullCurrent) Forecast(ctx context.Context, place weather.Place, now time.Time) (weather.Forecast, error) {
	forecast, err := p.weatherServiceProvider.Forecast(ctx, place, now)
	forecast.Current.TemperatureC = nil
	forecast.Current.ApparentC = nil
	return forecast, err
}

func TestWeatherHTTPNullCurrentTemperatureKeepsForecastAndHourlyCoverage(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	s.Forecasts = weatherHTTPNullCurrent{p}
	weatherHTTPConfigure(t, client, admin)
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	reading, err := s.Read(client.ActingAs(&member).Context())
	if err != nil || reading.Forecast == nil || reading.Forecast.Current.TemperatureC != nil || reading.Forecast.Current.ApparentC != nil || reading.ForecastStatus.State != "fresh" {
		t.Fatal("nullable current measurements erased a valid hourly/daily forecast or were replaced with zero")
	}
	reader := client.NewBrowser().ActingAs(&member)
	before := p.counts()
	current := reader.Get("/weather").AssertOK().AssertSee("Current model conditions")
	if !strings.Contains(current.Body, `class="weather-temperature">—</span>`) || strings.Count(current.Body, `class="weather-hour-link"`) != 25 || strings.Count(current.Body, `<details class="weather-day"`) != 5 {
		t.Fatal("missing current temperature did not render unknown alongside usable hourly/daily samples")
	}
	weatherHTTPRedirect(t, reader.WithoutRedirects().Post("/weather/units", url.Values{"unit": {"c"}}))
	celsius := reader.Get("/weather").AssertOK()
	if !strings.Contains(celsius.Body, `class="weather-temperature">—</span>`) {
		t.Fatal("unit conversion invented a zero for missing current temperature")
	}
	selected := "/weather?version=1&hour=" + strconv.FormatInt(reading.Forecast.Hourly[5].At.Unix(), 10)
	hour := reader.WithHeader("HX-Request", "true").Get(selected).AssertOK().AssertSee("Selected-hour conditions")
	if !strings.Contains(hour.Body, `class="weather-temperature">5°</span>`) {
		t.Fatal("valid selected-hour temperature was lost with missing current values")
	}
	if p.counts() != before {
		t.Fatal("nullable current rendering or hour selection fetched a new provider snapshot")
	}
}

func TestWeatherHTTPRadarDemandCannotFetchANewLocationFromAnOldView(t *testing.T) {
	client, admin, member, s, p := weatherHTTPFixture(t)
	weatherHTTPConfigure(t, client, admin)
	reader := client.NewBrowser().ActingAs(&member)
	reader.Get("/weather").AssertOK().AssertSee("Boston")
	before := p.counts()
	missing := reader.WithoutRedirects().Post("/weather/radar", nil).AssertStatus(409).AssertHeader("Cache-Control", "no-store")
	if strings.Contains(missing.Body, "<img") || p.counts() != before {
		t.Fatal("radar demand without a location version fetched or returned an image")
	}
	weatherHTTPRedirect(t, client.NewBrowser().ActingAs(&admin).WithoutRedirects().Post("/settings/weather", url.Values{"location_id": {"1850147"}, "version": {"1"}}))
	if err := s.Refresh(client.Context()); err != nil {
		t.Fatal(err)
	}
	before = p.counts()
	stale := reader.WithHeader("HX-Request", "true").Post("/weather/radar", url.Values{"version": {"1"}}).AssertStatus(409).AssertHeader("Cache-Control", "no-store").AssertDontSee("Tokyo")
	if strings.Contains(stale.Body, "<img") || p.counts() != before {
		t.Fatal("old-city radar demand fetched or returned another location's image")
	}
	saved := weatherServiceFeed(t, client.Context(), weather.RadarFeed)
	if saved.LocationVersion != 2 || saved.Payload != "" || saved.FetchedAt != nil || saved.LeaseToken != "" || saved.LeaseUntil != nil {
		t.Fatal("rejected old radar demand changed the new location's pending radar stream")
	}
	reader.Get("/weather").AssertOK().AssertSee("Tokyo").AssertDontSee("Boston")
	if p.counts() != before {
		t.Fatal("explicit saved-location reload fetched a provider")
	}
	// The local demo also binds its explicit demand to its displayed location.
	demo := reader.WithHeader("HX-Request", "true").Post("/preview/weather/radar", url.Values{"scenario": {"ready"}}).AssertStatus(409)
	if strings.Contains(demo.Body, "<img") || p.counts() != before {
		t.Fatal("unversioned demo demand returned an image or contacted a provider")
	}
}

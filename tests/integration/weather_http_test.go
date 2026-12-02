//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/services"
	"app/weather"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

func TestWeatherPostgresHTTPQueueWorkerAndSchedulerShareSnapshots(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	web, _ := application(t, vars)
	call(t, ctx, web, "migrate", "--force")
	provider := &integrationWeatherProvider{}
	services.From(web.Context(ctx)).Weather = weather.NewService(provider, provider, provider)
	password := householdPassword(t)
	owner, err := accounts.CreateAdministrator(web.Context(ctx), "Weather owner", "owner@example.invalid", password)
	checked(t, "create weather HTTP owner", err)
	_, err = households.Setup(auth.WithUser(web.Context(ctx), &owner), households.SetupInput{Name: "Weather fixture home", Timezone: "America/New_York"})
	checked(t, "configure weather HTTP household", err)
	server := httptest.NewServer(web)
	defer server.Close()
	jar, err := cookiejar.New(nil)
	checked(t, "create weather HTTP browser", err)
	browser := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer browser.CloseIdleConnections()
	login := exchange(t, ctx, browser, server.URL, http.MethodGet, "/login", nil, false)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {password}}, false).status(t, http.StatusFound)
	settings := exchange(t, ctx, browser, server.URL, http.MethodGet, "/settings/weather", nil, false)
	settings.status(t, http.StatusOK)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/settings/weather", url.Values{"_token": {settings.csrf(t)}, "location_id": {"4930956"}, "version": {"0"}}, false).status(t, http.StatusFound)
	pending := exchange(t, ctx, browser, server.URL, http.MethodGet, "/weather", nil, false)
	pending.status(t, http.StatusOK)
	pending.contains(t, "Boston")
	queued, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read queued weather update", err)
	if queued != 1 {
		t.Fatalf("first location selection queued %d jobs; want one", queued)
	}
	provider.mu.Lock()
	callsBefore := provider.forecastCalls + provider.alertCalls + provider.aqCalls
	provider.mu.Unlock()
	if callsBefore != 0 {
		t.Fatal("HTTP settings/read fetched background weather sources")
	}
	worker, closeWorker := application(t, vars)
	services.From(worker.Context(ctx)).Weather = weather.NewService(provider, provider, provider)
	call(t, ctx, worker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeWorker()
	weatherPage := exchange(t, ctx, browser, server.URL, http.MethodGet, "/weather", nil, false)
	weatherPage.status(t, http.StatusOK)
	weatherPage.contains(t, "Boston", "Current model conditions", "Open-Meteo")
	if weatherPage.header.Get("Cache-Control") != "no-store" {
		t.Fatal("weather response must not cache household data")
	}
	exchange(t, ctx, browser, server.URL, http.MethodGet, "/", nil, false).contains(t, "Boston", "Open-Meteo")
	fragment := exchange(t, ctx, browser, server.URL, http.MethodGet, "/weather?expanded=1&version=1", nil, true)
	fragment.status(t, http.StatusOK)
	fragment.contains(t, `id="weather-content"`)
	scheduler, closeScheduler := application(t, vars)
	call(t, ctx, scheduler, "schedule:run")
	closeScheduler()
	nextWorker, closeNext := application(t, vars)
	services.From(nextWorker.Context(ctx)).Weather = weather.NewService(provider, provider, provider)
	call(t, ctx, nextWorker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeNext()
	provider.mu.Lock()
	forecastCalls, alertCalls, aqCalls := provider.forecastCalls, provider.alertCalls, provider.aqCalls
	provider.mu.Unlock()
	if forecastCalls != 1 || alertCalls != 1 || aqCalls != 1 {
		t.Fatalf("fresh shared sources were fetched repeatedly: forecast=%d alerts=%d AQ=%d", forecastCalls, alertCalls, aqCalls)
	}
	remaining, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read processed weather queue", err)
	if remaining != 0 {
		t.Fatal("weather/heartbeat jobs remained queued")
	}
	failed, err := db.Table("failed_jobs").Count(web.Context(ctx))
	checked(t, "read failed weather jobs", err)
	if failed != 0 {
		t.Fatal("weather workflow left failed jobs")
	}
}

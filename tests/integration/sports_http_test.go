//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/services"
	"app/sports"
	"app/tests"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

func TestSportsPostgresHTTPQueueWorkerAndSchedulerShareSnapshots(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	web, _ := application(t, vars)
	call(t, ctx, web, "migrate", "--force")
	provider := &integrationSportsProvider{}
	services.From(web.Context(ctx)).Sports = sports.NewService(provider)
	password := householdPassword(t)
	owner, err := accounts.CreateAdministrator(web.Context(ctx), "Sports owner", "sports-owner@example.invalid", password)
	checked(t, "create sports HTTP owner", err)
	_, err = households.Setup(auth.WithUser(web.Context(ctx), &owner), households.SetupInput{Name: "Sports HTTP fixture home", Timezone: "UTC"})
	checked(t, "configure sports HTTP household", err)
	server := httptest.NewServer(web)
	defer server.Close()
	jar, err := cookiejar.New(nil)
	checked(t, "create sports HTTP browser", err)
	browser := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer browser.CloseIdleConnections()
	login := exchange(t, ctx, browser, server.URL, http.MethodGet, "/login", nil, false)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {password}}, false).status(t, http.StatusFound)
	settings := exchange(t, ctx, browser, server.URL, http.MethodGet, "/settings/sports?league=nhl", nil, false)
	settings.status(t, http.StatusOK)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/settings/sports", url.Values{"_token": {settings.csrf(t)}, "version": {"0"}, "league": {"nhl"}, "followed[]": {"nhl"}}, false).status(t, http.StatusFound)
	pending := exchange(t, ctx, browser, server.URL, http.MethodGet, "/sports", nil, false)
	pending.status(t, http.StatusOK)
	pending.contains(t, "Following", "No saved update is available")
	if strings.Contains(pending.body, "Fixture home") || provider.count() != 0 {
		t.Fatal("HTTP settings or passive Sports read fetched provider before the worker")
	}
	queued, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read queued following update", err)
	if queued != 1 {
		t.Fatalf("following save queued %d jobs, want one", queued)
	}
	savedSettings, err := sports.CurrentSettings(web.Context(ctx))
	checked(t, "read following saved over real HTTP", err)
	if savedSettings.Version != 1 || len(savedSettings.Followed) != 1 || savedSettings.Followed[0] != "nhl" {
		t.Fatal("real HTTP following form did not persist its selected league")
	}

	// Every invocation below is a new application/pool with the same durable
	// database queue. The web process itself never executes provider work.
	worker, closeWorker := application(t, vars)
	services.From(worker.Context(ctx)).Sports = sports.NewService(provider)
	call(t, ctx, worker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeWorker()
	if provider.count() != 1 {
		remaining, _ := db.Table("jobs").Count(web.Context(ctx))
		failed, _ := db.Table("failed_jobs").Count(web.Context(ctx))
		feeds, _ := db.Table("sports_feeds").Count(web.Context(ctx))
		t.Fatalf("first worker made %d sports calls, want one score feed (pending=%d failed=%d feeds=%d)", provider.count(), remaining, failed, feeds)
	}
	page := exchange(t, ctx, browser, server.URL, http.MethodGet, "/sports", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, "Fixture home", "0 – —", "Integration fixture")
	if page.header.Get("Cache-Control") != "no-store" {
		t.Fatal("sports response must not cache household data")
	}
	settings = exchange(t, ctx, browser, server.URL, http.MethodGet, "/settings/sports?league=nhl", nil, false)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/settings/sports/teams", url.Values{"_token": {settings.csrf(t)}, "league": {"nhl"}}, false).status(t, http.StatusFound)
	if provider.count() != 1 {
		t.Fatal("team-list HTTP demand fetched provider synchronously")
	}
	catalogWorker, closeCatalogWorker := application(t, vars)
	services.From(catalogWorker.Context(ctx)).Sports = sports.NewService(provider)
	call(t, ctx, catalogWorker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeCatalogWorker()
	if provider.count() != 2 {
		t.Fatalf("catalog worker made %d total calls, want scores plus catalog", provider.count())
	}
	settings = exchange(t, ctx, browser, server.URL, http.MethodGet, "/settings/sports?league=nhl", nil, false)
	settings.status(t, http.StatusOK)
	settings.contains(t, "Fixture home", `name="favorites[]"`, `value="nhl:6"`)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/settings/sports", url.Values{"_token": {settings.csrf(t)}, "version": {"1"}, "league": {"nhl"}, "followed[]": {"nhl"}, "favorites[]": {"nhl:6"}}, false).status(t, http.StatusFound)
	today := exchange(t, ctx, browser, server.URL, http.MethodGet, "/", nil, false)
	today.status(t, http.StatusOK)
	today.contains(t, "Sports today", "HOM", "AWY", "0 – —", "Integration fixture", "tab=detail")
	if provider.count() != 2 {
		t.Fatal("favorite save or Today read fetched providers before queued worker")
	}
	before := integrationSportsFeed(t, web.Context(ctx), sportsIntegrationRequest())

	scheduler, closeScheduler := application(t, vars)
	call(t, ctx, scheduler, "schedule:run")
	closeScheduler()
	nextWorker, closeNext := application(t, vars)
	services.From(nextWorker.Context(ctx)).Sports = sports.NewService(provider)
	call(t, ctx, nextWorker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeNext()
	if provider.count() != 2 {
		t.Fatal("scheduler/new worker refetched fresh shared score or catalog snapshots")
	}
	after := integrationSportsFeed(t, web.Context(ctx), sportsIntegrationRequest())
	if before.Payload != after.Payload || before.FetchedAt == nil || after.FetchedAt == nil || !before.FetchedAt.Equal(*after.FetchedAt) {
		t.Fatal("fresh scheduler/worker changed canonical snapshot age or payload")
	}
	remaining, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read processed sports queue", err)
	failed, err := db.Table("failed_jobs").Count(web.Context(ctx))
	checked(t, "read failed sports jobs", err)
	if remaining != 0 || failed != 0 {
		t.Fatalf("sports workflow left pending=%d failed=%d jobs", remaining, failed)
	}
}

func TestSportsPostgresPreviewNavigationUsesItsFixedClockAfterRealTimeMoves(t *testing.T) {
	// Request-level regression complements the actual-network/worker check above.
	// A fixture's December 2026 date remains navigable years after deployment.
	c := tests.New(t)
	c.TravelTo(time.Date(2028, 6, 1, 12, 0, 0, 0, time.UTC))
	p := &integrationSportsProvider{}
	services.From(c.Context()).Sports = sports.NewService(p)
	admin, err := accounts.CreateAdministrator(c.Context(), "Sports preview owner", "sports-future-preview@example.invalid", "sports administrator password")
	checked(t, "create future-clock preview owner", err)
	_, err = households.Setup(auth.WithUser(c.Context(), &admin), households.SetupInput{Name: "Preview clock fixture", Timezone: "UTC"})
	checked(t, "configure future-clock preview household", err)
	browser := c.NewBrowser().ActingAs(&admin)
	for _, path := range []string{"/preview/sports", "/preview/sports?date=2026-12-02", "/preview/sports?league=nhl&date=2026-12-02&tab=standings", "/preview/sports?league=nhl&date=2026-12-02&tab=schedule", "/preview/sports?league=nhl&date=2026-12-02&tab=detail&event=90002"} {
		browser.Get(path).AssertOK().AssertSee("Demo sports").AssertSee("Fictional demo data")
	}
	browser.Get("/preview/sports?date=2026-12-03").AssertOK().AssertSee("Thursday, December 3").AssertDontSee("Boston Celtics").AssertDontSee("Boston Bruins")
	browser.Get("/sports?date=2026-12-02&demo=1").AssertNotFound()
	c.AssertDatabaseCount("sports_feeds", 0)
	c.AssertDatabaseCount("sports_settings", 0)
	if p.count() != 0 {
		t.Fatal("preview navigation or old real date contacted provider")
	}
}

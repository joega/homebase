package feature_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/accounts"
	"app/households"
	"app/tests"
)

func TestTodayNormalViewIsHonestAndCannotEnableFixturesByQuery(t *testing.T) {
	client, admin, member := preferencesHTTPFixture(t)
	for _, browser := range []*laraveltest.Client{client.NewBrowser().ActingAs(&admin), client.NewBrowser().ActingAs(&member)} {
		for _, path := range []string{"/", "/?demo=1&preview=true&scenario=ready"} {
			response := browser.Get(path).AssertOK().AssertHeader("Cache-Control", "no-store").
				AssertSee("Maple House").AssertSee("Today").AssertSee("On the calendar").
				AssertSee("Chores").AssertSee("Shopping").AssertSee("Sports today").AssertSee("Not connected").
				AssertDontSee("Morning walk").AssertDontSee("School pickup").AssertDontSee("Family dinner").
				AssertDontSee("Partly cloudy").AssertDontSee("Boston").AssertDontSee("Open-Meteo (demo)").
				AssertDontSee("4 due today").AssertDontSee("6 needed").AssertDontSee("NYK")
			if strings.Contains(response.Body, `http-equiv="refresh"`) || strings.Contains(response.Body, "hx-trigger=\"every") {
				t.Fatal("Today must not refresh the entire page on a timer")
			}
		}
	}
	client.AssertDatabaseCount("households", 1)
	client.AssertDatabaseCount("people", 1)
	client.AssertDatabaseCount("devices", 0)
}

func TestTodayDemoScenariosStayReadOnlyAndScopedToPreview(t *testing.T) {
	client, _, member := preferencesHTTPFixture(t)
	browser := client.NewBrowser().ActingAs(&member)
	for _, path := range []string{"/preview/today", "/preview/today?scenario=ready"} {
		browser.Get(path).AssertOK().AssertHeader("Cache-Control", "no-store").
			AssertSee("Demo household").AssertSee("Wednesday, December 2").AssertSee("Boston").
			AssertSee("Partly cloudy").AssertSee("Morning walk").AssertSee("Community park").
			AssertSee("School pickup").AssertSee("Family dinner").AssertSee("Market").AssertSee("Warehouse").
			AssertSee("NYK").AssertSee("TOR").AssertSee("NBA").AssertSee("NHL")
	}
	browser.Get("/preview/today?scenario=stale").AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertSee("Demo household").AssertSee("Out of date").AssertSee("Morning walk").AssertSee("Boston").AssertSee("NYK")
	browser.Get("/preview/today?scenario=unavailable").AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertSee("Unavailable").AssertDontSee("Morning walk").AssertDontSee("School pickup").AssertDontSee("Family dinner").
		AssertDontSee("Partly cloudy").AssertDontSee("Boston").AssertDontSee("NYK").AssertDontSee("4 due today").AssertDontSee("6 needed")
	browser.Get("/preview/today?scenario=empty").AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertSee("Up to date").AssertDontSee("Morning walk").AssertDontSee("Family dinner").
		AssertDontSee("Partly cloudy").AssertDontSee("NYK").AssertDontSee("4 due today").AssertDontSee("6 needed")
	browser.Get("/preview/today?scenario=mixed").AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertSee("Out of date").AssertSee("Unavailable").AssertSee("Boston").AssertSee("Morning walk").AssertSee("Market").AssertDontSee("NYK").AssertDontSee("TOR")
	browser.Get("/preview/today?scenario=not-a-scenario").AssertNotFound()
	browser.Get("/").AssertOK().AssertSee("Maple House").AssertSee("Not connected").AssertDontSee("Morning walk").AssertDontSee("Boston")
	client.AssertDatabaseCount("households", 1)
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House", "timezone": "UTC", "version": 1})
	client.AssertDatabaseCount("people", 1)
	client.AssertDatabaseHas("people", db.Values{"name": "Alex", "version": 1, "archived_at": nil})
	client.AssertDatabaseCount("users", 2)
	client.AssertDatabaseCount("devices", 0)
	client.AssertDatabaseCount("jobs", 0)
}

func TestTodayPreviewIsAbsentOutsideLocalAndTesting(t *testing.T) {
	for _, environment := range []string{"production", "staging"} {
		t.Run(environment, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": environment}))
			admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.invalid", "administrator test password")
			if err != nil {
				t.Fatal(err)
			}
			browser := client.ActingAs(&admin)
			_, err = households.Setup(browser.Context(), households.SetupInput{Name: "Real home", Timezone: "UTC"})
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/preview/today", "/preview/today?scenario=ready", "/preview/today?scenario=stale"} {
				client.NewBrowser().WithoutRedirects().Get(path).AssertNotFound()
				browser.Get(path).AssertNotFound()
			}
			browser.Get("/?demo=1&scenario=ready").AssertOK().AssertSee("Real home").AssertSee("Not connected").AssertDontSee("Morning walk").AssertDontSee("Boston")
		})
	}
}

func TestTodayAndPreviewRequireHouseholdReadAccess(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	for _, path := range []string{"/", "/preview/today", "/preview/today?scenario=ready"} {
		client.NewBrowser().WithoutRedirects().Get(path).AssertRedirect("/login")
	}
	manager := client.NewBrowser().ActingAs(&admin)
	browser, pending := requestedBrowser(t, client, "Today frame")
	for _, path := range []string{"/", "/preview/today"} {
		browser.WithoutRedirects().Get(path).AssertRedirect("/device")
	}
	approveBrowser(t, manager, pending, false)
	browser.Get("/").AssertOK().AssertSee("Maple House").AssertSee("Not connected").AssertDontSee("Household settings").AssertDontSee("Attributing to:")
	browser.Get("/preview/today").AssertOK().AssertSee("Demo household").AssertSee("Morning walk").AssertDontSee("Household settings").AssertDontSee("Attributing to:")
	browser.Post("/device/preferences", url.Values{"_method": {"PATCH"}, "version": {"1"}, "layout": {"display"}}).AssertRedirect("/device")
	browser.Get("/preview/today").AssertOK().AssertSeeHTML(`data-layout="display"`)
	manager.WithoutRedirects().Post(devicePath(pending)+"/revoke", url.Values{"version": {"2"}}).AssertRedirect(devicePath(pending))
	for _, path := range []string{"/", "/preview/today?scenario=ready"} {
		browser.WithoutRedirects().Get(path).AssertRedirect("/device")
	}
}

func TestTodayPreviewCannotBypassFirstRunSetup(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.invalid", "administrator test password")
	if err != nil {
		t.Fatal(err)
	}
	member, err := accounts.Create(client.Context(), "Member", "member@example.invalid", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/preview/today"} {
		client.NewBrowser().ActingAs(&admin).WithoutRedirects().Get(path).AssertRedirect("/setup")
		client.NewBrowser().ActingAs(&member).Get(path).AssertOK().AssertSee("setup").AssertDontSee("Morning walk").AssertDontSee("Boston")
	}
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("people", 0)
}

func TestTodayNormalDateUsesHouseholdTimezoneAndPreviewClockIsFixed(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	browser := client.NewBrowser().ActingAs(&admin)
	_, err := households.Update(browser.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	client.TravelTo(time.Date(2026, time.December, 3, 1, 30, 0, 0, time.UTC))
	browser.Get("/").AssertOK().AssertSee("Wednesday, December 2").AssertSee("America/New_York")
	client.TravelTo(time.Date(2027, time.January, 10, 12, 0, 0, 0, time.UTC))
	browser.Get("/").AssertOK().AssertSee("Sunday, January 10")
	browser.Get("/preview/today").AssertOK().AssertSee("Wednesday, December 2").AssertSee("9:40 AM").AssertSee("Demo household")
}

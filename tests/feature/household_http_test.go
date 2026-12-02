package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/accounts"
	"app/tests"
)

func TestHouseholdSetupRequiresAdministratorAccount(t *testing.T) {
	client := tests.New(t)
	client.WithoutRedirects().Get("/setup").AssertRedirect("/login")
	client.WithoutRedirects().Post("/setup", nil).AssertRedirect("/login")
	member, err := accounts.Create(client.Context(), "Member", "member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&member).Get("/").AssertOK().AssertSee("Your home is being set up")
	client.ActingAs(&member).Get("/setup").AssertForbidden()
	client.ActingAs(&member).Post("/setup", url.Values{
		"name": {"Forged home"}, "timezone": {"UTC"}, "role": {"admin"}, "person_id": {"1"},
	}).AssertForbidden()
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
}

func TestAdministratorCanSetUpHomeAndSeparateProfile(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Alex", "admin@example.com", "admin test password")
	if err != nil {
		t.Fatal(err)
	}
	member, err := accounts.Create(client.Context(), "Jamie", "member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&admin)
	authed.WithoutRedirects().Get("/").AssertRedirect("/setup")
	page := authed.Get("/setup").AssertOK().AssertSee("Set up your home").AssertHeader("Cache-Control", "no-store")
	if !strings.Contains(page.Body, `data-suggest-timezone`) {
		t.Fatal("fresh setup should offer the device time zone")
	}
	authed.WithoutRedirects().Post("/setup", url.Values{
		"_token": {csrf(t, authed, "/setup")}, "name": {" Maple House "},
		"timezone": {"America/New_York"}, "create_profile": {"true"},
		"user_id": {"99999"}, "role": {"member"}, "person_id": {"99999"},
	}).AssertRedirect("/")
	authed.Get("/").AssertOK().AssertSee("Maple House").AssertSee("America/New_York").AssertSee("On the calendar")
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House", "timezone": "America/New_York", "version": 1})
	client.AssertDatabaseHas("people", db.Values{"name": "Alex", "household_id": 1})
	client.AssertDatabaseHas("users", db.Values{"id": admin.ID, "role": "admin"})
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
	authed.WithoutRedirects().Get("/setup").AssertRedirect("/")
	authed.Post("/setup", url.Values{"name": {"Overwrite"}, "timezone": {"UTC"}, "create_profile": {"true"}}).
		AssertStatus(409).AssertSee("Your home is already set up")
	client.AssertDatabaseCount("people", 1)
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House"})
	client.ActingAs(&member).Get("/").AssertOK().AssertSee("Maple House")
}

func TestSetupErrorsRetainFieldsAndDoNotWrite(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Alex", "admin@example.com", "admin test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&admin)
	name := strings.Repeat("x", 81)
	res := authed.Post("/setup", url.Values{
		"name": {name}, "timezone": {"Invalid/Zone"}, "create_profile": {"true"},
	}).AssertUnprocessable().AssertSee("between 1 and 80").AssertSee("Choose a valid named time zone").
		AssertSeeHTML(`value="` + name + `"`).AssertSeeHTML(`value="Invalid/Zone"`)
	if strings.Contains(res.Body, "data-suggest-timezone") {
		t.Fatal("validation must not replace a submitted zone with the browser suggestion")
	}
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("people", 0)
}

func TestSetupPostsRetainCSRFProtection(t *testing.T) {
	client := tests.New(t).WithHeader("Sec-Fetch-Site", "")
	admin, err := accounts.CreateAdministrator(client.Context(), "Alex", "admin@example.com", "admin test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&admin)
	form := url.Values{"name": {"Maple House"}, "timezone": {"UTC"}}
	authed.Post("/setup", form).AssertStatus(419)
	form.Set("_token", csrf(t, authed, "/setup"))
	authed.WithoutRedirects().Post("/setup", form).AssertRedirect("/")
	client.AssertDatabaseCount("households", 1)
	client.AssertDatabaseCount("people", 0)
}

func TestConfiguredHouseholdIsUsableWithDiagnosticsDisabled(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	admin, err := accounts.CreateAdministrator(client.Context(), "Alex", "admin@example.com", "admin test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&admin)
	authed.WithoutRedirects().Post("/setup", url.Values{"name": {"Maple House"}, "timezone": {"UTC"}}).AssertRedirect("/")
	authed.Get("/").AssertOK().AssertSee("Maple House")
	authed.Get("/foundation").AssertNotFound()
}

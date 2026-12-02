package feature_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/accounts"
	"app/households"
	"app/models"
	"app/people"
	"app/tests"
)

func preferencesHTTPFixture(t *testing.T) (*laraveltest.Client, models.User, models.User) {
	t.Helper()
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Alex", "admin@example.com", "admin test password")
	if err != nil {
		t.Fatal(err)
	}
	member, err := accounts.Create(client.Context(), "Jamie", "member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	_, err = households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: "Maple House", Timezone: "UTC", CreateProfile: true})
	if err != nil {
		t.Fatal(err)
	}
	return client, admin, member
}

func TestPreferencesRequireAccountsAndAdministratorMutations(t *testing.T) {
	client, _, member := preferencesHTTPFixture(t)
	profile, err := model.Query[models.Person]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	personPath := "/people/" + strconv.FormatInt(profile.ID, 10)
	for _, path := range []string{"/people", "/people/create", personPath, "/settings/household", "/attribution"} {
		client.WithoutRedirects().Get(path).AssertRedirect("/login")
	}
	memberClient := client.ActingAs(&member)
	memberClient.Get("/people").AssertOK().AssertSee("Alex").AssertDontSee("Add person")
	memberClient.Get(personPath).AssertOK().AssertDontSee("Save person")
	memberClient.Get("/settings/household").AssertOK().AssertSee("Maple House").AssertDontSee("Save settings")
	memberClient.Get("/people/create").AssertForbidden()
	for _, path := range []string{"/people", personPath, personPath + "/archive", "/settings/household"} {
		form := url.Values{"name": {"Forged"}, "role": {"admin"}, "version": {"1"}, "timezone": {"UTC"}, "person_id": {"1"}}
		if path == personPath || path == "/settings/household" {
			form.Set("_method", "PATCH")
		}
		memberClient.Post(path, form).AssertForbidden()
	}
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House", "version": 1})
	client.AssertDatabaseCount("people", 1)
}

func TestSettingsValidationConflictAndSavedState(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	client = client.ActingAs(&admin)
	client.Post("/settings/household", url.Values{"_method": {"PATCH"}, "version": {"1"}, "name": {"My draft"}, "timezone": {"Invalid/Zone"}}).
		AssertUnprocessable().AssertSeeHTML(`value="My draft"`).AssertSeeHTML(`value="Invalid/Zone"`)
	client.WithoutRedirects().Post("/settings/household", url.Values{"_method": {"PATCH"}, "version": {"1"}, "name": {"New home"}, "timezone": {"America/New_York"}}).AssertRedirect("/settings/household")
	client.Get("/settings/household").AssertOK().AssertSee("Household settings saved.").AssertSeeHTML(`value="New home"`)
	client.Post("/settings/household", url.Values{"_method": {"PATCH"}, "version": {"1"}, "name": {"Unsaved draft"}, "timezone": {"UTC"}}).
		AssertStatus(409).AssertSee("Your changes haven’t been saved.").AssertSeeHTML(`value="Unsaved draft"`).AssertSeeHTML(`value="1"`)
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "New home", "timezone": "America/New_York", "version": 2})
	client.Get("/").AssertOK().AssertSee("New home").AssertSee("America/New_York")
}

func TestPeopleFormsValidateRenameArchiveAndRetainConflictingDraft(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	client = client.ActingAs(&admin)
	name := strings.Repeat("x", 81)
	client.Post("/people", url.Values{"name": {name}}).AssertUnprocessable().AssertSeeHTML(`value="` + name + `"`)
	client.WithoutRedirects().Post("/people", url.Values{"name": {" Taylor "}, "id": {"999"}, "role": {"admin"}}).AssertRedirect("/people")
	person, err := model.Query[models.Person]().WhereEq("name", "Taylor").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/people/" + strconv.FormatInt(person.ID, 10)
	client.WithoutRedirects().Post(path, url.Values{"_method": {"PATCH"}, "name": {"Tay"}, "version": {"1"}}).AssertRedirect("/people")
	client.Post(path, url.Values{"_method": {"PATCH"}, "name": {"My old draft"}, "version": {"1"}}).AssertStatus(409).AssertSeeHTML(`value="My old draft"`)
	client.Post(path+"/archive", url.Values{"name": {"Taylor"}, "version": {"1"}}).AssertStatus(409).AssertSee("Your changes haven’t been saved.")
	client.WithoutRedirects().Post(path+"/archive", url.Values{"name": {"Tay"}, "version": {"2"}}).AssertRedirect("/people")
	client.Get(path).AssertOK().AssertSee("Archived person").AssertSee("Tay").AssertDontSee("Save person")
	client.Get("/people").AssertOK().AssertSee("Tay").AssertSee("history retained")
	client.Post(path, url.Values{"_method": {"PATCH"}, "name": {"Revived"}, "version": {"3"}}).AssertStatus(409)
	client.Get("/people/999999").AssertNotFound()
	client.Get("/people/bad").AssertNotFound()
	client.AssertDatabaseCount("people", 2)
}

func TestAttributionSessionIsSeparateFromPermissionsAndArchiveFallsBack(t *testing.T) {
	client, admin, member := preferencesHTTPFixture(t)
	adminCtx := client.ActingAs(&admin).Context()
	profile, err := model.Query[models.Person]().First(adminCtx)
	if err != nil {
		t.Fatal(err)
	}
	memberClient := client.ActingAs(&member)
	memberClient.WithoutRedirects().Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}, "role": {"admin"}, "user_id": {strconv.FormatInt(admin.ID, 10)}}).AssertRedirect("/")
	memberClient.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
	memberClient.Get("/settings/household").AssertOK().AssertDontSee("Save settings")
	memberClient.Post("/people", url.Values{"name": {"Unauthorized"}}).AssertForbidden()
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
	memberClient.Post("/attribution", url.Values{"person_id": {"999999"}}).AssertUnprocessable().AssertSee("no longer available")
	memberClient.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
	if err := people.Archive(adminCtx, profile.ID, profile.Version); err != nil {
		t.Fatal(err)
	}
	memberClient.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	memberClient.Get("/attribution").AssertOK().AssertDontSeeHTML(`value="` + strconv.FormatInt(profile.ID, 10) + `"`)
	memberClient.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertUnprocessable()
	memberClient.WithoutRedirects().Post("/attribution", url.Values{"person_id": {"0"}}).AssertRedirect("/")
	memberClient.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
}

func TestPreferencesMutationCSRFProtection(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	client = client.ActingAs(&admin).WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/people", "/attribution", "/people/1/archive"} {
		client.Post(path, url.Values{"name": {"Bad"}, "person_id": {"0"}, "version": {"1"}}).AssertStatus(419)
	}
	client.Post("/settings/household", url.Values{"_method": {"PATCH"}, "version": {"1"}, "name": {"Bad"}, "timezone": {"UTC"}}).AssertStatus(419)
	client.WithoutRedirects().Post("/people", url.Values{"_token": {csrf(t, client, "/people/create")}, "name": {"CSRF works"}}).AssertRedirect("/people")
}

func TestLinkedDefaultNeutralChoiceAndSignInSwitchDoNotLeakAttribution(t *testing.T) {
	client, admin, member := preferencesHTTPFixture(t)
	signIn := func(email, password string) {
		t.Helper()
		client.WithoutRedirects().Post("/login", url.Values{"email": {email}, "password": {password}}).AssertRedirect("/")
	}
	signIn(admin.Email, "admin test password")
	client.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
	client.WithoutRedirects().Post("/attribution", url.Values{"person_id": {"0"}}).AssertRedirect("/")
	client.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	client.WithoutRedirects().Post("/logout", nil).AssertRedirect("/login")
	signIn(member.Email, "member test password")
	client.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	profile, err := model.Query[models.Person]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.WithoutRedirects().Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertRedirect("/")
	client.WithoutRedirects().Post("/logout", nil).AssertRedirect("/login")
	signIn(admin.Email, "admin test password")
	client.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
}

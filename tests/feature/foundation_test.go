package feature_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/accounts"
	"app/models"
	"app/tests"
)

var tokenField = regexp.MustCompile(`name="_token"[^>]*value="([^"]+)"`)

func csrf(t *testing.T, client *laraveltest.Client, path string) string {
	t.Helper()
	res := client.Get(path).AssertOK()
	match := tokenField.FindStringSubmatch(res.Body)
	if len(match) != 2 {
		t.Fatalf("missing CSRF field on %s", path)
	}
	return match[1]
}

func TestGuestsCannotReadOrChangeAnAccount(t *testing.T) {
	client := tests.New(t)
	client.WithoutRedirects().Get("/foundation").AssertRedirect("/login")
	client.WithHeader("Sec-Fetch-Site", "same-origin").WithoutRedirects().
		Post("/foundation/profile", url.Values{"name": {"Someone"}}).
		AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertSee("Sign in").AssertDontSee("password hash")
}

func TestExpiredSessionNavigatesHTMXToSignIn(t *testing.T) {
	client := tests.New(t)
	client.WithHeader("HX-Request", "true").Post("/foundation/profile", url.Values{"name": {"Changed"}}).
		AssertOK().AssertHeader("HX-Redirect", "/login").AssertDontSeeHTML("<form")
}

func TestSignInProfilePersistenceAndSignOut(t *testing.T) {
	client := tests.New(t)
	owner, err := accounts.Create(client.Context(), "Original", "owner@example.com", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := accounts.Create(client.Context(), "Other person", "other@example.com", "another test password")
	if err != nil {
		t.Fatal(err)
	}
	client.WithoutRedirects().Post("/login", url.Values{
		"_token": {csrf(t, client, "/login")},
		"email":  {" OWNER@EXAMPLE.COM "}, "password": {"a test password"},
	}).AssertRedirect("/")

	page := client.Get("/foundation").AssertOK().AssertSee("Original").AssertHeader("Cache-Control", "no-store")
	token := tokenField.FindStringSubmatch(page.Body)[1]
	client.WithHeader("HX-Request", "true").Post("/foundation/profile", url.Values{
		"_token": {token}, "name": {" Updated owner "}, "id": {"999999"},
	}).AssertOK().AssertSee("Name saved.").AssertDontSeeHTML("<!doctype html>")
	client.AssertDatabaseHas("users", map[string]any{"id": owner.ID, "name": "Updated owner"})
	client.AssertDatabaseHas("users", map[string]any{"id": other.ID, "name": "Other person"})
	stored, err := model.Find[models.User](client.Context(), owner.ID)
	if err != nil || stored.Password != owner.Password {
		t.Fatal("name change modified password or failed persistence")
	}
	client.Get("/foundation").AssertOK().AssertSee("Updated owner")
	client.WithHeader("HX-Request", "true").Get("/foundation").AssertOK().
		AssertHeader("Vary", "HX-Request").AssertDontSeeHTML("<!doctype html>")
	client.WithoutRedirects().Post("/logout", url.Values{"_token": {csrf(t, client, "/foundation")}}).
		AssertRedirect("/login")
	client.WithoutRedirects().Get("/foundation").AssertRedirect("/login")
}

func TestProfileValidationReturnsSwappableErrorsWithoutChangingData(t *testing.T) {
	client := tests.New(t)
	user, err := accounts.Create(client.Context(), "Existing", "existing@example.com", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&user)
	token := csrf(t, authed, "/foundation")
	authed.WithHeader("HX-Request", "true").Post("/foundation/profile", url.Values{
		"_token": {token}, "name": {"   "},
	}).AssertUnprocessable().AssertSee("required").AssertDontSeeHTML("<!doctype html>")
	client.AssertDatabaseHas("users", map[string]any{"id": user.ID, "name": "Existing"})
}

func TestProfileRendersUntrustedNamesAsText(t *testing.T) {
	client := tests.New(t)
	user, err := accounts.Create(client.Context(), "<script>alert(1)</script>", "escape@example.com", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Get("/foundation").AssertOK().
		AssertDontSeeHTML("<script>alert(1)</script>").AssertSeeHTML("&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestPlainFormValidationRetainsInputAndStoredName(t *testing.T) {
	client := tests.New(t)
	user, err := accounts.Create(client.Context(), "Existing", "plain@example.com", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	authed := client.ActingAs(&user)
	name := strings.Repeat("x", 81)
	authed.From("/foundation").Post("/foundation/profile", url.Values{
		"_token": {csrf(t, authed, "/foundation")}, "name": {name},
	}).AssertOK().AssertSeeHTML(`value="` + name + `"`)
	client.AssertDatabaseHas("users", map[string]any{"id": user.ID, "name": "Existing"})
}

func TestStateChangesRequireCSRFProtection(t *testing.T) {
	client := tests.New(t).WithHeader("Sec-Fetch-Site", "")
	client.Post("/login", url.Values{"email": {"owner@example.com"}, "password": {"password"}}).AssertStatus(419)
	user, err := accounts.Create(client.Context(), "Owner", "owner@example.com", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Post("/foundation/profile", url.Values{"name": {"Changed"}}).AssertStatus(419)
	client.ActingAs(&user).Post("/logout", nil).AssertStatus(419)
	client.AssertDatabaseHas("users", map[string]any{"id": user.ID, "name": "Owner"})
}

func TestLoginAttemptsAreThrottled(t *testing.T) {
	client := tests.New(t)
	token := csrf(t, client, "/login")
	form := url.Values{"_token": {token}, "email": {"missing@example.com"}, "password": {"wrong"}}
	for range 5 {
		client.From("/login").WithoutRedirects().Post("/login", form).AssertRedirect("/login")
	}
	client.Post("/login", form).AssertStatus(429)
}

func TestFoundationEvaluationIsAbsentInProduction(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	client.Get("/foundation").AssertNotFound()
	client.Post("/foundation/profile", nil).AssertNotFound()
	client.Get("/up").AssertOK()
}

package feature_test

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/models"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func TestLocalPasswordResetPreservesAccountIdentityAndOtherAccounts(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	token := "fictional-remember-token"
	verified := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, e := model.Query[models.User]().WhereEq("id", a.ID).Update(c.Context(), db.Values{"remember_token": token, "email_verified_at": verified}); e != nil {
		t.Fatal(e)
	}
	before, e := model.Find[models.User](c.Context(), a.ID)
	if e != nil {
		t.Fatal(e)
	}
	memberBefore, e := model.Find[models.User](c.Context(), m.ID)
	if e != nil {
		t.Fatal(e)
	}
	password := "  replacement password  "
	if e = accounts.ResetPasswordLocally(c.Context(), "  "+strings.ToUpper(a.Email)+"  ", password); e != nil {
		t.Fatal(e)
	}
	after, e := model.Find[models.User](c.Context(), a.ID)
	if e != nil {
		t.Fatal(e)
	}
	if after.Password == before.Password || !hash.Check(password, after.Password) || hash.Check(strings.TrimSpace(password), after.Password) || after.RememberToken != nil {
		t.Fatal("password was not replaced exactly or remember token survived")
	}
	preserved := after
	preserved.Password = before.Password
	preserved.RememberToken = before.RememberToken
	preserved.UpdatedAt = before.UpdatedAt
	if !reflect.DeepEqual(before, preserved) {
		t.Fatal("password recovery changed account identity, role, verification or household profile")
	}
	memberAfter, e := model.Find[models.User](c.Context(), m.ID)
	if e != nil || !reflect.DeepEqual(memberBefore, memberAfter) {
		t.Fatal("password recovery changed another account")
	}
}
func TestLocalPasswordResetRejectsInvalidInputsAndMissingAccountWithoutWrites(t *testing.T) {
	for _, tc := range []struct {
		email, password string
		want            error
	}{
		{"invalid-private-email", "private invalid password", accounts.ErrPasswordEmail},
		{"Person <test@example.invalid>", "private invalid password", accounts.ErrPasswordEmail},
		{"test@example.invalid", strings.Repeat("x", 11), accounts.ErrPasswordLength},
		{"test@example.invalid", strings.Repeat("x", 73), accounts.ErrPasswordLength},
		{"test@example.invalid", strings.Repeat("界", 25), accounts.ErrPasswordLength},
		{"test@example.invalid", string([]byte{0xff}) + strings.Repeat("x", 13), accounts.ErrPasswordLength},
	} {
		if e := accounts.ResetPasswordLocally(context.Background(), tc.email, tc.password); !errors.Is(e, tc.want) {
			t.Fatal("invalid input accessed storage or returned unsafe diagnostics")
		}
	}
	c := tests.New(t)
	if e := accounts.ResetPasswordLocally(c.Context(), "missing@example.invalid", "a valid replacement password"); !errors.Is(e, accounts.ErrPasswordAccount) {
		t.Fatal("missing-account reset created or selected another account", e)
	}
	c.AssertDatabaseCount("users", 0)
	for i, password := range []string{strings.Repeat("a", 72), strings.Repeat("界", 12)} {
		email := []string{"boundary-one@example.invalid", "boundary-two@example.invalid"}[i]
		u, e := accounts.Create(c.Context(), "Boundary fixture", email, "original fixture password")
		if e != nil {
			t.Fatal(e)
		}
		if e = accounts.ResetPasswordLocally(c.Context(), email, password); e != nil {
			t.Fatal(e)
		}
		saved, e := model.Find[models.User](c.Context(), u.ID)
		if e != nil || !hash.Check(password, saved.Password) {
			t.Fatal("valid boundary password was not retained")
		}
	}
}
func TestLocalPasswordResetCommandHidesSecretsAndRequiresMatchingConfirmation(t *testing.T) {
	c := tests.New(t)
	u, e := accounts.Create(c.Context(), "Private command fixture", "password-command@example.invalid", "original command password")
	if e != nil {
		t.Fatal(e)
	}
	secret := "  FICTIONAL_PRIVATE_NEW_PASSWORD  "
	c.Command("homebase:user-password", laraveltest.Answer("Account email", u.Email), laraveltest.Answer("New password", secret), laraveltest.Answer("Confirm new password", secret+"_mismatch")).AssertFailed().AssertOutputMissing(secret).AssertErrorOutputMissing(secret)
	saved, e := model.Find[models.User](c.Context(), u.ID)
	if e != nil || saved.Password != u.Password {
		t.Fatal("mismatched confirmation changed the account")
	}
	c.Command("homebase:user-password", laraveltest.Answer("Account email", strings.ToUpper(u.Email)), laraveltest.Answer("New password", secret), laraveltest.Answer("Confirm new password", secret)).AssertSuccessful().AssertErrorOutputContains("Password updated.").AssertOutputMissing(secret).AssertErrorOutputMissing(secret)
	saved, e = model.Find[models.User](c.Context(), u.ID)
	if e != nil || !hash.Check(secret, saved.Password) || hash.Check(strings.TrimSpace(secret), saved.Password) {
		t.Fatal("hidden command did not save the replacement")
	}
	c.Command("homebase:user-password", laraveltest.Answer("Account email", u.Email), laraveltest.Answer("New password", "short"), laraveltest.Answer("Confirm new password", "short")).AssertFailed().AssertOutputMissing("short").AssertErrorOutputMissing("short")
}
func TestLocalPasswordResetRevokesActualLoginSessionsAndAcceptsOnlyNewPassword(t *testing.T) {
	c, a, _ := calendarDomainFixture(t)
	old := "original login fixture password"
	replacement := "new login fixture password"
	if e := accounts.ResetPasswordLocally(c.Context(), a.Email, old); e != nil {
		t.Fatal(e)
	}
	browser := c.NewBrowser().WithoutRedirects()
	browser.Post("/login", url.Values{"email": {a.Email}, "password": {old}}).AssertRedirect("/")
	browser.Get("/people").AssertOK()
	if e := accounts.ResetPasswordLocally(c.Context(), a.Email, replacement); e != nil {
		t.Fatal(e)
	}
	browser.Get("/people").AssertRedirect("/login")
	browser.PostJSON("/login", map[string]any{"email": a.Email, "password": old}).AssertStatus(422)
	browser.Post("/login", url.Values{"email": {a.Email}, "password": {replacement}}).AssertRedirect("/people")
	browser.Get("/people").AssertOK()
}
func TestLocalPasswordResetStorageFailureRollsBackAndRedactsDriverDetails(t *testing.T) {
	c := tests.New(t)
	u, e := accounts.Create(c.Context(), "Failure fixture", "reset-failure@example.invalid", "original fixture password")
	if e != nil {
		t.Fatal(e)
	}
	switch db.From(c.Context()).Dialect() {
	case db.SQLite:
		_, e = db.Unprepared(c.Context(), `CREATE TRIGGER reset_failure BEFORE UPDATE OF password ON users BEGIN SELECT RAISE(ABORT,'FICTIONAL_PRIVATE_DATABASE_DETAIL'); END`)
	case db.Postgres:
		_, e = db.Unprepared(c.Context(), `CREATE FUNCTION reset_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'FICTIONAL_PRIVATE_DATABASE_DETAIL'; END $$; CREATE TRIGGER reset_failure BEFORE UPDATE OF password ON users FOR EACH ROW EXECUTE FUNCTION reset_failure()`)
	}
	if e != nil {
		t.Fatal("create reset failure fixture")
	}
	secret := "FICTIONAL_PRIVATE_RESET_PASSWORD"
	if e = accounts.ResetPasswordLocally(c.Context(), u.Email, secret); e != accounts.ErrPasswordReset || strings.Contains(e.Error(), "PRIVATE") {
		t.Fatal("storage failure escaped redaction")
	}
	saved, e := model.Find[models.User](c.Context(), u.ID)
	if e != nil || saved.Password != u.Password {
		t.Fatal("failed reset partially changed the account")
	}
	ctx, cancel := context.WithCancel(c.Context())
	cancel()
	if e = accounts.ResetPasswordLocally(ctx, u.Email, secret); !errors.Is(e, context.Canceled) {
		t.Fatal("reset lost cancellation")
	}
}

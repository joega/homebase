package feature_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"reflect"
	"testing"

	"app/accounts"
	"app/bootstrap"
	"app/models"
	"app/tests"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"golang.org/x/crypto/bcrypt"
)

func TestPasswordRehashCASPreservesIdentityAndRejectsResetStaleHash(t *testing.T) {
	c := tests.New(t)
	u, err := accounts.CreateAdministrator(c.Context(), "Rehash fixture", "rehash@example.invalid", "original fixture password")
	if err != nil {
		t.Fatal(err)
	}
	token := "fictional-existing-remember-token"
	if _, err = model.Query[models.User]().WhereEq("id", u.ID).Update(c.Context(), db.Values{"remember_token": token}); err != nil {
		t.Fatal(err)
	}
	u, err = model.Find[models.User](c.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := u
	upgraded, err := hash.Make(c.Context(), "original fixture password")
	if err != nil {
		t.Fatal(err)
	}
	provider := accounts.AuthUsers{}
	if err = provider.UpdatePassword(c.Context(), &u, upgraded); err != nil || u.Password != upgraded {
		t.Fatal("matching hash update failed", err)
	}
	saved, err := model.Find[models.User](c.Context(), u.ID)
	if err != nil || saved.Password != upgraded {
		t.Fatal("hash update was not persisted")
	}
	preserved := saved
	preserved.Password, preserved.UpdatedAt = before.Password, before.UpdatedAt
	if !reflect.DeepEqual(before, preserved) {
		t.Fatal("rehash changed nonpassword account fields")
	}
	stale := u
	if err = accounts.ResetPasswordLocally(c.Context(), u.Email, "replacement fixture password"); err != nil {
		t.Fatal(err)
	}
	reset, err := model.Find[models.User](c.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = provider.UpdatePassword(c.Context(), &stale, upgraded); !errors.Is(err, auth.ErrUnauthenticated) || stale.Password != u.Password {
		t.Fatal("stale login hash was accepted or mutated its user snapshot", err)
	}
	after, err := model.Find[models.User](c.Context(), u.ID)
	if err != nil || !reflect.DeepEqual(reset, after) || !hash.Check("replacement fixture password", after.Password) {
		t.Fatal("stale login changed the completed reset")
	}
}

// resetDuringRehash schedules recovery exactly after auth has checked the old
// password and created its upgrade, before the provider persists that upgrade.
type resetDuringRehash struct {
	accounts.AuthUsers
	called bool
}

func (p *resetDuringRehash) UpdatePassword(ctx context.Context, user *models.User, hashed string) error {
	p.called = true
	if err := accounts.ResetPasswordLocally(ctx, user.Email, "new concurrent fixture password"); err != nil {
		return err
	}
	return p.AuthUsers.UpdatePassword(ctx, user, hashed)
}

func TestActualLoginRehashCannotUndoConcurrentLocalRecovery(t *testing.T) {
	provider := &resetDuringRehash{}
	options := bootstrap.Options()
	options.Users = []laravel.UserProvider{laravel.Users[models.User](provider)}
	database := "sqlite::memory:"
	if configured := os.Getenv("TEST_DATABASE_URL"); configured != "" {
		database = configured
	}
	c := laraveltest.New(t, options, laraveltest.RefreshDatabase, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "false", "APP_URL": "http://example.com", "DATABASE_URL": database,
		"BCRYPT_ROUNDS": "4", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory", "QUEUE_CONNECTION": "sync",
		"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory", "MAIL_MAILER": "log", "SMS_SENDER": "log",
		"BROADCAST_CONNECTION": "discard", "OTEL_SDK_DISABLED": "true",
	}))
	u, err := accounts.Create(c.Context(), "Race fixture", "rehash-race@example.invalid", "old concurrent fixture password")
	if err != nil {
		t.Fatal(err)
	}
	oldHash, err := bcrypt.GenerateFromPassword([]byte("old concurrent fixture password"), 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = model.Query[models.User]().WhereEq("id", u.ID).Update(c.Context(), db.Values{"password": string(oldHash)}); err != nil {
		t.Fatal(err)
	}
	browser := c.NewBrowser().WithoutRedirects()
	browser.PostJSON("/login", map[string]any{"email": u.Email, "password": "old concurrent fixture password"}).AssertStatus(401).AssertGuest()
	if !provider.called {
		t.Fatal("test did not exercise framework automatic rehash")
	}
	saved, err := model.Find[models.User](c.Context(), u.ID)
	if err != nil || !hash.Check("new concurrent fixture password", saved.Password) || hash.Check("old concurrent fixture password", saved.Password) {
		t.Fatal("login rehash restored the old credential")
	}
	browser.Get("/people").AssertRedirect("/login")
	browser.PostJSON("/login", map[string]any{"email": u.Email, "password": "old concurrent fixture password"}).AssertStatus(422)
	browser.Post("/login", url.Values{"email": {u.Email}, "password": {"new concurrent fixture password"}}).AssertRedirect("/people").AssertAuthenticatedAs(&saved)
	// An authenticated account without a configured household is sent home.
	browser.Get("/people").AssertRedirect("/").AssertAuthenticatedAs(&saved)
}

func TestPasswordRehashStorageFailureIsRedactedAndDoesNotMutateSnapshot(t *testing.T) {
	c := tests.New(t)
	u, err := accounts.Create(c.Context(), "Failure fixture", "rehash-failure@example.invalid", "original fixture password")
	if err != nil {
		t.Fatal(err)
	}
	before := u
	switch db.From(c.Context()).Dialect() {
	case db.SQLite:
		_, err = db.Unprepared(c.Context(), `CREATE TRIGGER rehash_failure BEFORE UPDATE OF password ON users BEGIN SELECT RAISE(ABORT,'FICTIONAL_PRIVATE_REHASH_DETAIL'); END`)
	case db.Postgres:
		_, err = db.Unprepared(c.Context(), `CREATE FUNCTION rehash_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'FICTIONAL_PRIVATE_REHASH_DETAIL'; END $$; CREATE TRIGGER rehash_failure BEFORE UPDATE OF password ON users FOR EACH ROW EXECUTE FUNCTION rehash_failure()`)
	}
	if err != nil {
		t.Fatal("create rehash failure fixture")
	}
	err = db.Transaction(c.Context(), func(ctx context.Context) error {
		return (accounts.AuthUsers{}).UpdatePassword(ctx, &u, "fictional-new-hash")
	})
	if !errors.Is(err, accounts.ErrAuthPasswordUpdate) || !reflect.DeepEqual(before, u) {
		t.Fatal("failed rehash leaked diagnostics or changed its snapshot")
	}
	saved, err := model.Find[models.User](c.Context(), u.ID)
	if err != nil || !reflect.DeepEqual(before, saved) {
		t.Fatal("failed rehash changed storage")
	}
}

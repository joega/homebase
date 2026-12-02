//go:build integration

package integration_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/accounts"
	"app/bootstrap"
	"app/households"
	"app/models"
)

func TestHouseholdPostgresMigrationPreservesExistingAccounts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	options.Migrations = append([]db.Migration(nil), options.Migrations[:3]...)
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, err := laravel.New(options)
	checked(t, "build application with original M0 migrations", err)
	t.Cleanup(func() {
		if old != nil {
			if err := old.Close(); err != nil {
				t.Errorf("close M0 migration fixture application failed (%T)", err)
			}
		}
	})
	call(t, ctx, old, "migrate", "--force")
	scope := old.Context(ctx)
	passwordHash, err := hash.Make(scope, householdPassword(t))
	checked(t, "hash original M0 fixture password", err)
	stamp := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	id, err := db.Table("users").InsertGetID(scope, db.Values{
		"name": "Existing M0 account", "email": "existing@example.invalid",
		"password": passwordHash, "created_at": stamp, "updated_at": stamp,
	})
	checked(t, "insert original-schema account fixture", err)
	closed := old
	old = nil
	checked(t, "close original-schema application before upgrade", closed.Close())

	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	stored, err := model.Find[models.User](upgraded.Context(ctx), id)
	checked(t, "read original account after forward migration", err)
	if stored.ID != id || stored.Name != "Existing M0 account" ||
		stored.Email != "existing@example.invalid" || stored.Password != passwordHash ||
		!stored.CreatedAt.Equal(stamp) || !stored.UpdatedAt.Equal(stamp) {
		t.Fatal("forward migration changed an existing account's identity, password hash, or timestamps")
	}
	if stored.Role != models.RoleMember || stored.PersonID != nil {
		t.Fatal("forward migration must preserve existing accounts as unlinked members")
	}
	householdCount(t, upgraded.Context(ctx), "users", 1)
	householdCount(t, upgraded.Context(ctx), "households", 0)
	householdCount(t, upgraded.Context(ctx), "people", 0)
}

func TestHouseholdSetupPostgresCompetitionIsAtomic(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, _ := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	second, _ := application(t, vars)
	firstContext, secondContext := first.Context(ctx), second.Context(ctx)
	member, err := accounts.Create(firstContext, "Member", "member@example.invalid", householdPassword(t))
	checked(t, "create ordinary member fixture", err)
	administrator, err := accounts.CreateAdministrator(firstContext, "Administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create explicit administrator fixture", err)

	type result struct {
		input households.SetupInput
		err   error
	}
	results := make(chan result, 2)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	inputs := []households.SetupInput{
		{Name: "Morning House", Timezone: "America/New_York", CreateProfile: true},
		{Name: "Evening House", Timezone: "UTC", CreateProfile: true},
	}
	for index, applicationContext := range []context.Context{firstContext, secondContext} {
		go func(ctx context.Context, input households.SetupInput, admin models.User) {
			ready <- struct{}{}
			<-start
			_, err := households.Setup(auth.WithUser(ctx, &admin), input)
			results <- result{input: input, err: err}
		}(applicationContext, inputs[index], administrator)
	}
	for range 2 {
		<-ready
	}
	close(start)

	var winner households.SetupInput
	successes, conflicts := 0, 0
	for range 2 {
		select {
		case outcome := <-results:
			switch {
			case outcome.err == nil:
				successes++
				winner = outcome.input
			case errors.Is(outcome.err, households.ErrAlreadyConfigured):
				conflicts++
			default:
				t.Fatalf("competing setup returned an unexpected error (%T)", outcome.err)
			}
		case <-ctx.Done():
			t.Fatal("competing setup did not finish within its deadline")
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("setup outcomes: %d successes and %d conflicts; want one of each", successes, conflicts)
	}
	householdCount(t, firstContext, "households", 1)
	householdCount(t, firstContext, "people", 1)
	saved, err := model.Find[models.Household](firstContext, 1)
	checked(t, "read winning singleton household", err)
	if saved.Name != winner.Name || saved.Timezone != winner.Timezone || saved.Version != 1 {
		t.Fatal("saved household does not match the complete winning setup")
	}
	person, err := model.Query[models.Person]().First(firstContext)
	checked(t, "read winning household person", err)
	if person.HouseholdID != saved.ID || person.Name != administrator.Name || person.ArchivedAt != nil {
		t.Fatal("winning setup did not create the expected active person")
	}
	storedAdmin, err := model.Find[models.User](secondContext, administrator.ID)
	checked(t, "read administrator link through independent application", err)
	if storedAdmin.Role != models.RoleAdmin || storedAdmin.PersonID == nil || *storedAdmin.PersonID != person.ID {
		t.Fatal("administrator role or winning person link is incorrect")
	}
	storedMember, err := model.Find[models.User](secondContext, member.ID)
	checked(t, "read unaffected ordinary member", err)
	if storedMember.Role != models.RoleMember || storedMember.PersonID != nil {
		t.Fatal("household setup changed an unrelated member's authority or identity")
	}
}

func TestHouseholdSetupPostgresRequiresAdministrator(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	app, _ := application(t, householdEnvironment(t, scratchDatabase(t, ctx)))
	call(t, ctx, app, "migrate", "--force")
	scope := app.Context(ctx)
	member, err := accounts.Create(scope, "First account", "member@example.invalid", householdPassword(t))
	checked(t, "create first account as ordinary member", err)
	administrator, err := accounts.CreateAdministrator(scope, "Administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create explicitly privileged administrator", err)
	input := households.SetupInput{Name: "Private Household", Timezone: "UTC", CreateProfile: true}
	for _, actor := range []*models.User{nil, &member} {
		_, err := households.Setup(auth.WithUser(scope, actor), input)
		var denied *auth.Denial
		if !errors.As(err, &denied) || denied.Status != http.StatusForbidden {
			t.Fatalf("non-administrator domain setup must return forbidden, got %T", err)
		}
	}
	householdCount(t, scope, "households", 0)
	householdCount(t, scope, "people", 0)

	input.CreateProfile = false
	saved, err := households.Setup(auth.WithUser(scope, &administrator), input)
	checked(t, "set up household as administrator", err)
	if saved.ID != 1 || saved.Name != input.Name || saved.Timezone != input.Timezone {
		t.Fatal("administrator setup did not persist the requested singleton")
	}
	householdCount(t, scope, "households", 1)
	householdCount(t, scope, "people", 0)
	_, err = households.Setup(auth.WithUser(scope, &member), input)
	var denied *auth.Denial
	if !errors.As(err, &denied) || denied.Status != http.StatusForbidden {
		t.Fatalf("configured household must not grant members setup authority, got %T", err)
	}
	_, err = households.Setup(auth.WithUser(scope, &administrator), households.SetupInput{
		Name: "Replacement", Timezone: "America/New_York", CreateProfile: true,
	})
	if !errors.Is(err, households.ErrAlreadyConfigured) {
		t.Fatalf("repeated administrator setup must report a conflict, got %T", err)
	}
	householdCount(t, scope, "households", 1)
	householdCount(t, scope, "people", 0)
	persisted, err := model.Find[models.Household](scope, 1)
	checked(t, "read unchanged household after rejected setup", err)
	if persisted.Name != saved.Name || persisted.Timezone != saved.Timezone || persisted.Version != saved.Version {
		t.Fatal("rejected setup changed the configured household")
	}
	for _, expected := range []models.User{member, administrator} {
		stored, err := model.Find[models.User](scope, expected.ID)
		checked(t, "read account authority after setup", err)
		if stored.Role != expected.Role || stored.PersonID != nil {
			t.Fatal("setup changed an account's authority or created an unrequested person link")
		}
	}
}

func TestHouseholdSetupPostgresRollsBackWhenAdministratorDisappears(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	app, _ := application(t, householdEnvironment(t, scratchDatabase(t, ctx)))
	call(t, ctx, app, "migrate", "--force")
	scope := app.Context(ctx)
	administrator, err := accounts.CreateAdministrator(scope, "Departed administrator", "departed@example.invalid", householdPassword(t))
	checked(t, "create administrator for stale-authentication fixture", err)
	actor := auth.WithUser(scope, &administrator)
	deleted, err := model.Query[models.User]().WhereEq("id", administrator.ID).Delete(scope)
	checked(t, "remove account after authentication", err)
	if deleted != 1 {
		t.Fatal("stale-authentication fixture did not remove exactly one account")
	}
	input := households.SetupInput{Name: "Household", Timezone: "UTC", CreateProfile: true}
	_, err = households.Setup(actor, input)
	if err == nil || errors.Is(err, households.ErrAlreadyConfigured) {
		t.Fatalf("missing account must fail profile linking, got %T", err)
	}
	householdCount(t, scope, "households", 0)
	householdCount(t, scope, "people", 0)

	replacement, err := accounts.CreateAdministrator(scope, "Current administrator", "current@example.invalid", householdPassword(t))
	checked(t, "create replacement administrator", err)
	_, err = households.Setup(auth.WithUser(scope, &replacement), input)
	checked(t, "complete setup after rolled-back attempt", err)
	householdCount(t, scope, "households", 1)
	householdCount(t, scope, "people", 1)
	stored, err := model.Find[models.User](scope, replacement.ID)
	checked(t, "read replacement administrator person link", err)
	if stored.PersonID == nil || stored.Role != models.RoleAdmin {
		t.Fatal("replacement administrator did not retain authority and receive the requested person")
	}
}

func householdCount(t *testing.T, ctx context.Context, table string, want int) {
	t.Helper()
	count, err := db.Table(table).Count(ctx)
	checked(t, "count isolated "+table, err)
	if count != want {
		t.Fatalf("%s count=%d, want %d", table, count, want)
	}
}

func householdEnvironment(t *testing.T, databaseURL string) map[string]string {
	t.Helper()
	return map[string]string{
		"APP_ENV": "local", "APP_DEBUG": "false",
		"APP_KEY": "base64:" + base64.StdEncoding.EncodeToString(randomBytes(t, 32)),
		"APP_URL": "http://localhost", "DATABASE_URL": databaseURL,
		"BCRYPT_ROUNDS": "4", "SESSION_DRIVER": "database",
		"CACHE_STORE": "database", "QUEUE_CONNECTION": "database",
		"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
		"BROADCAST_CONNECTION": "discard", "OTEL_SDK_DISABLED": "true",
		"MAIL_MAILER": "log", "SMS_SENDER": "log",
	}
}

func householdPassword(t *testing.T) string {
	t.Helper()
	return base64.RawURLEncoding.EncodeToString(randomBytes(t, 24))
}

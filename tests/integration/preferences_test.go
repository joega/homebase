//go:build integration

package integration_test

import (
	"context"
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
	"go.laravel.com/model"

	"app/accounts"
	"app/bootstrap"
	"app/households"
	"app/models"
	"app/people"
)

func TestHouseholdPreferencesPostgresRejectCompetingEdits(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, _ := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	second, _ := application(t, vars)
	administrator, err := accounts.CreateAdministrator(first.Context(ctx), "Administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create administrator for settings competition", err)
	firstActor := auth.WithUser(first.Context(ctx), &administrator)
	secondAdministrator := administrator
	secondActor := auth.WithUser(second.Context(ctx), &secondAdministrator)
	original, err := households.Setup(firstActor, households.SetupInput{Name: "Original home", Timezone: "UTC"})
	checked(t, "set up household before competing edits", err)
	member, err := accounts.Create(first.Context(ctx), "Member", "member@example.invalid", householdPassword(t))
	checked(t, "create settings reader", err)
	_, err = households.Update(auth.WithUser(first.Context(ctx), &member), households.UpdateInput{
		Name: "Unauthorized change", Timezone: "UTC", Version: original.Version,
	})
	preferenceDenied(t, err)

	inputs := []households.UpdateInput{
		{Name: "Morning home", Timezone: "America/New_York", Version: original.Version},
		{Name: "Evening home", Timezone: "Europe/London", Version: original.Version},
	}
	winner := conflictingEdits(t, ctx, households.ErrConflict,
		func() error { _, err := households.Update(firstActor, inputs[0]); return err },
		func() error { _, err := households.Update(secondActor, inputs[1]); return err },
	)
	saved, err := model.Find[models.Household](second.Context(ctx), original.ID)
	checked(t, "read winning household edit through independent application", err)
	if saved.Name != inputs[winner].Name || saved.Timezone != inputs[winner].Timezone || saved.Version != original.Version+1 {
		t.Fatal("household persisted a partial edit or advanced its version incorrectly")
	}
	_, err = households.Update(firstActor, households.UpdateInput{
		Name: "Stale retry", Timezone: "Asia/Tokyo", Version: original.Version,
	})
	if !errors.Is(err, households.ErrConflict) {
		t.Fatalf("stale household retry must conflict, got %T", err)
	}
	after, err := model.Find[models.Household](first.Context(ctx), original.ID)
	checked(t, "read household after stale retry", err)
	if after.Name != saved.Name || after.Timezone != saved.Timezone || after.Version != saved.Version || !after.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatal("stale household retry overwrote the saved edit")
	}
	storedAdmin, err := model.Find[models.User](second.Context(ctx), administrator.ID)
	checked(t, "read administrator after preference changes", err)
	if storedAdmin.Role != models.RoleAdmin || storedAdmin.PersonID != nil {
		t.Fatal("household preferences changed account authority or attribution")
	}
}

func TestPersonPreferencesPostgresRenameAndArchiveAreAtomic(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, _ := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	second, _ := application(t, vars)
	administrator, err := accounts.CreateAdministrator(first.Context(ctx), "Linked administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create administrator for person competition", err)
	firstActor := auth.WithUser(first.Context(ctx), &administrator)
	secondAdministrator := administrator
	secondActor := auth.WithUser(second.Context(ctx), &secondAdministrator)
	_, err = households.Setup(firstActor, households.SetupInput{Name: "Home", Timezone: "UTC", CreateProfile: true})
	checked(t, "set up linked household person", err)
	linked, err := model.Find[models.User](first.Context(ctx), administrator.ID)
	checked(t, "read linked account", err)
	if linked.PersonID == nil {
		t.Fatal("setup did not create the requested linked person")
	}
	original, err := people.Find(firstActor, *linked.PersonID)
	checked(t, "read person before competing edits", err)
	winner := conflictingEdits(t, ctx, people.ErrConflict,
		func() error {
			_, err := people.Update(firstActor, original.ID, original.Version, "Renamed person")
			return err
		},
		func() error { return people.Archive(secondActor, original.ID, original.Version) },
	)
	saved, err := people.Find(secondActor, original.ID)
	checked(t, "read person after competing rename and archive", err)
	if saved.ID != original.ID || saved.HouseholdID != original.HouseholdID || saved.Version != original.Version+1 {
		t.Fatal("competing person edits changed identity or advanced version incorrectly")
	}
	if winner == 0 && (saved.Name != "Renamed person" || saved.ArchivedAt != nil) {
		t.Fatal("successful rename was overwritten by a stale archive")
	}
	if winner == 1 && (saved.Name != original.Name || saved.ArchivedAt == nil) {
		t.Fatal("successful archive was overwritten by a stale rename")
	}
	_, err = people.Update(firstActor, original.ID, original.Version, "Stale retry")
	if !errors.Is(err, people.ErrConflict) {
		t.Fatalf("stale person rename must conflict, got %T", err)
	}
	if err = people.Archive(secondActor, original.ID, original.Version); !errors.Is(err, people.ErrConflict) {
		t.Fatalf("stale person archive must conflict, got %T", err)
	}
	after, err := people.Find(firstActor, original.ID)
	checked(t, "read person after stale retries", err)
	if after.Name != saved.Name || after.Version != saved.Version || !after.UpdatedAt.Equal(saved.UpdatedAt) ||
		(after.ArchivedAt == nil) != (saved.ArchivedAt == nil) {
		t.Fatal("stale person retry changed the winning edit")
	}
	if after.ArchivedAt == nil {
		checked(t, "archive renamed person using its current version", people.Archive(firstActor, after.ID, after.Version))
	}
	archived, err := people.Find(secondActor, original.ID)
	checked(t, "read archived person by stable identity", err)
	if archived.ArchivedAt == nil || archived.ID != original.ID || archived.HouseholdID != original.HouseholdID {
		t.Fatal("archival failed to retain the person's household identity")
	}
	_, err = people.Update(secondActor, archived.ID, archived.Version, "Archived overwrite")
	if !errors.Is(err, people.ErrConflict) {
		t.Fatalf("an archived person must reject renaming even at its current version, got %T", err)
	}
	if err = people.Archive(firstActor, archived.ID, archived.Version); !errors.Is(err, people.ErrConflict) {
		t.Fatalf("an archived person must reject repeated archive, got %T", err)
	}
	member, err := accounts.Create(first.Context(ctx), "Reader", "reader@example.invalid", householdPassword(t))
	checked(t, "create ordinary household reader", err)
	memberActor := auth.WithUser(second.Context(ctx), &member)
	active, err := people.List(memberActor, false)
	checked(t, "list selectable people as member", err)
	if len(active) != 0 {
		t.Fatal("archived person remains in the active selection list")
	}
	all, err := people.List(memberActor, true)
	checked(t, "read retained archived person as member", err)
	if len(all) != 1 || all[0].ID != original.ID || all[0].ArchivedAt == nil {
		t.Fatal("member cannot read the retained archived identity")
	}
	_, err = people.Update(memberActor, archived.ID, archived.Version, "Unauthorized change")
	preferenceDenied(t, err)
	stored, err := model.Find[models.User](second.Context(ctx), administrator.ID)
	checked(t, "read account after linked person archival", err)
	if stored.Role != models.RoleAdmin || stored.PersonID == nil || *stored.PersonID != original.ID || stored.Name != administrator.Name {
		t.Fatal("person archival changed its account link, account name, or authority")
	}
	householdCount(t, first.Context(ctx), "people", 1)
}

func TestPersonPreferencesPostgresMigrationPreservesM1aIdentity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	options.Migrations = append([]db.Migration(nil), options.Migrations[:4]...)
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, err := laravel.New(options)
	checked(t, "build application with M1a migrations", err)
	t.Cleanup(func() {
		if old != nil {
			if err := old.Close(); err != nil {
				t.Errorf("close M1a migration fixture application failed (%T)", err)
			}
		}
	})
	call(t, ctx, old, "migrate", "--force")
	scope := old.Context(ctx)
	stamp := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	checked(t, "insert pre-version household fixture", db.Table("households").Insert(scope, db.Values{
		"id": int64(1), "name": "Existing home", "timezone": "America/New_York", "version": int64(3),
		"created_at": stamp, "updated_at": stamp,
	}))
	personID, err := db.Table("people").InsertGetID(scope, db.Values{
		"household_id": int64(1), "name": "Retained identity", "archived_at": stamp,
		"created_at": stamp, "updated_at": stamp,
	})
	checked(t, "insert M1a person without version column", err)
	administrator, err := accounts.CreateAdministrator(scope, "Account name", "admin@example.invalid", householdPassword(t))
	checked(t, "create M1a linked account", err)
	_, err = db.Table("users").WhereEq("id", administrator.ID).Update(scope, db.Values{"person_id": personID})
	checked(t, "link M1a account to retained person", err)
	closed := old
	old = nil
	checked(t, "close M1a application before upgrade", closed.Close())

	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	person, err := model.Find[models.Person](upgraded.Context(ctx), personID)
	checked(t, "read person after M1b migration", err)
	if person.ID != personID || person.HouseholdID != 1 || person.Name != "Retained identity" || person.Version != 1 ||
		person.ArchivedAt == nil || !person.ArchivedAt.Equal(stamp) || !person.CreatedAt.Equal(stamp) || !person.UpdatedAt.Equal(stamp) {
		t.Fatal("M1b migration changed retained person values or failed to initialize version one")
	}
	account, err := model.Find[models.User](upgraded.Context(ctx), administrator.ID)
	checked(t, "read preserved account-person link after M1b migration", err)
	if account.PersonID == nil || *account.PersonID != personID || account.Role != models.RoleAdmin || account.Name != administrator.Name {
		t.Fatal("M1b migration changed the existing account-person link or authority")
	}
	household, err := model.Find[models.Household](upgraded.Context(ctx), int64(1))
	checked(t, "read preserved household preferences after migration", err)
	if household.Name != "Existing home" || household.Timezone != "America/New_York" || household.Version != 3 {
		t.Fatal("person version migration changed existing household preferences")
	}
	householdCount(t, upgraded.Context(ctx), "people", 1)
}

func conflictingEdits(t *testing.T, ctx context.Context, conflict error, first, second func() error) int {
	t.Helper()
	type outcome struct {
		index int
		err   error
	}
	results := make(chan outcome, 2)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	for index, attempt := range []func() error{first, second} {
		go func() {
			ready <- struct{}{}
			<-start
			results <- outcome{index, attempt()}
		}()
	}
	for range 2 {
		<-ready
	}
	close(start)
	winner, successes, conflicts := -1, 0, 0
	for range 2 {
		select {
		case result := <-results:
			switch {
			case result.err == nil:
				winner, successes = result.index, successes+1
			case errors.Is(result.err, conflict):
				conflicts++
			default:
				t.Fatalf("competing preference edit returned an unexpected error (%T)", result.err)
			}
		case <-ctx.Done():
			t.Fatal("competing preference edits did not finish before their deadline")
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("preference edit outcomes: %d successes and %d conflicts; want one of each", successes, conflicts)
	}
	return winner
}

func preferenceDenied(t *testing.T, err error) {
	t.Helper()
	var denied *auth.Denial
	if !errors.As(err, &denied) || denied.Status != http.StatusForbidden {
		t.Fatalf("member preference mutation must be forbidden, got %T", err)
	}
}

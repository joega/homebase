package feature_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/households"
	"app/models"
	"app/people"
	"app/tests"
)

func preferencesFixture(t *testing.T) (*laraveltest.Client, models.User) {
	t.Helper()
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.com", "administrator password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: "Our House", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	return client, admin
}

func assertPreferenceFieldError(t *testing.T, err error, field string) {
	t.Helper()
	invalid, ok := errors.AsType[*web.InputError](err)
	if !ok {
		t.Fatalf("expected validation error for %s, got %T", field, err)
	}
	for _, item := range invalid.Fields {
		if item.Field == field {
			return
		}
	}
	t.Fatalf("validation error did not identify %s", field)
}

func TestPeopleReadersAuthenticateAndMutationsRequireAdministrator(t *testing.T) {
	client, admin := preferencesFixture(t)
	adminContext := client.ActingAs(&admin).Context()
	person, err := people.Create(adminContext, "Alex")
	if err != nil {
		t.Fatal(err)
	}
	guest := auth.WithUser[models.User](client.Context(), nil)
	if _, err := people.List(guest, true); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("guest could list people")
	}
	if _, err := people.Find(guest, person.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("guest could read a person")
	}
	member, err := accounts.Create(client.Context(), "Member", "member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	member.PersonID = &person.ID
	memberContext := client.ActingAs(&member).Context()
	listed, err := people.List(memberContext, false)
	if err != nil || len(listed) != 1 || listed[0].ID != person.ID {
		t.Fatal("authenticated member could not list household people")
	}
	if read, err := people.Find(memberContext, person.ID); err != nil || read.Name != "Alex" {
		t.Fatal("authenticated member could not read a person")
	}
	for _, actor := range []*models.User{nil, &member} {
		ctx := auth.WithUser(client.Context(), actor)
		_, createErr := people.Create(ctx, "")
		_, updateErr := people.Update(ctx, person.ID, 0, "")
		archiveErr := people.Archive(ctx, person.ID, 0)
		for _, err := range []error{createErr, updateErr, archiveErr} {
			denied, ok := errors.AsType[*auth.Denial](err)
			if !ok || denied.Status != 403 {
				t.Fatalf("mutation must deny authority before validation, got %T", err)
			}
		}
	}
	client.AssertDatabaseHas("people", db.Values{"id": person.ID, "name": "Alex", "version": 1, "archived_at": nil})
}

func TestPeopleUpdatesAndArchivalPreserveIdentityAndAccountLinks(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	now := time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC)
	client.TravelTo(now)
	person, err := people.Create(ctx, "  Alex  ")
	if err != nil || person.Name != "Alex" || person.Version != 1 {
		t.Fatal("creation did not normalize name or establish a version")
	}
	if _, err := model.Query[models.User]().WhereEq("id", admin.ID).Update(ctx, db.Values{"person_id": person.ID}); err != nil {
		t.Fatal(err)
	}
	client.Travel(time.Hour)
	renamed, err := people.Update(ctx, person.ID, 1, "  Renamed Alex  ")
	if err != nil || renamed.ID != person.ID || renamed.Name != "Renamed Alex" || renamed.Version != 2 || !renamed.CreatedAt.Equal(person.CreatedAt) || !renamed.UpdatedAt.After(person.UpdatedAt) {
		t.Fatal("rename did not retain identity and advance the saved revision")
	}
	if _, err := people.Update(ctx, person.ID, 1, "Stale name"); !errors.Is(err, people.ErrConflict) {
		t.Fatal("stale rename overwrote the current name")
	}
	if err := people.Archive(ctx, person.ID, 1); !errors.Is(err, people.ErrConflict) {
		t.Fatal("stale archive changed the current person")
	}
	if err := people.Archive(ctx, person.ID, 2); err != nil {
		t.Fatal(err)
	}
	archived, err := people.Find(ctx, person.ID)
	if err != nil || archived.ID != person.ID || archived.Name != renamed.Name || archived.Version != 3 || archived.ArchivedAt == nil || !archived.ArchivedAt.Equal(now.Add(time.Hour)) {
		t.Fatal("archive did not preserve the identity with a timestamped new revision")
	}
	active, err := people.List(ctx, false)
	if err != nil || len(active) != 0 {
		t.Fatal("archived person remains available for new active assignments")
	}
	all, err := people.List(ctx, true)
	if err != nil || len(all) != 1 || all[0].ID != person.ID {
		t.Fatal("archived identity is not available to historical references")
	}
	if _, err := people.Update(ctx, person.ID, 3, "Change archived person"); !errors.Is(err, people.ErrConflict) {
		t.Fatal("archived person was editable")
	}
	if err := people.Archive(ctx, person.ID, 3); !errors.Is(err, people.ErrConflict) {
		t.Fatal("already archived person did not report a conflict")
	}
	storedAccount, err := model.Find[models.User](ctx, admin.ID)
	if err != nil || storedAccount.PersonID == nil || *storedAccount.PersonID != person.ID || storedAccount.Role != models.RoleAdmin || storedAccount.Password != admin.Password {
		t.Fatal("person lifecycle changed account identity, credentials, authority or link")
	}
	client.AssertDatabaseCount("people", 1)
}

func TestPeopleValidationUnknownIDsAndDistinctSameNameIdentities(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	for _, name := range []string{"  ", strings.Repeat("界", 81), "invalid\xff"} {
		_, err := people.Create(ctx, name)
		assertPreferenceFieldError(t, err, "name")
	}
	first, err := people.Create(ctx, strings.Repeat("界", 80))
	if err != nil {
		t.Fatal(err)
	}
	second, err := people.Create(ctx, first.Name)
	if err != nil || second.ID == first.ID {
		t.Fatal("names were treated as unique identities")
	}
	_, err = people.Update(ctx, first.ID, 1, " ")
	assertPreferenceFieldError(t, err, "name")
	_, err = people.Update(ctx, first.ID, 0, "Valid name")
	assertPreferenceFieldError(t, err, "version")
	assertPreferenceFieldError(t, people.Archive(ctx, first.ID, 0), "version")
	_, findErr := people.Find(ctx, 999999)
	_, updateErr := people.Update(ctx, 999999, 1, "Unknown")
	for _, err := range []error{findErr, updateErr, people.Archive(ctx, 999999, 1)} {
		if !db.IsNotFound(err) {
			t.Fatalf("unknown identity must return not found, got %T", err)
		}
	}
	client.AssertDatabaseHas("people", db.Values{"id": first.ID, "name": first.Name, "version": 1, "archived_at": nil})
	client.AssertDatabaseCount("people", 2)
}

func TestPeopleCreationRequiresConfiguredHousehold(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.com", "administrator password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := people.Create(client.ActingAs(&admin).Context(), "Alex"); !db.IsNotFound(err) {
		t.Fatalf("creating before setup must return not found, got %T", err)
	}
	client.AssertDatabaseCount("people", 0)
}

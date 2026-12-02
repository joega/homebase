package feature_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/database/migrations"
	"app/households"
	"app/models"
	"app/tests"
)

func TestHouseholdSetupRequiresAccountAuthorityBeforeValidation(t *testing.T) {
	client := tests.New(t)
	member, err := accounts.Create(client.Context(), "Member", "member@example.com", "a member password")
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*models.User{nil, &member} {
		_, err := households.Setup(auth.WithUser(client.Context(), actor), households.SetupInput{})
		denied, ok := errors.AsType[*auth.Denial](err)
		if !ok || denied.Status != 403 {
			t.Fatalf("unauthorized setup must be denied before validation, got %T", err)
		}
	}
	if current, err := households.Current(client.Context()); err != nil || current != nil {
		t.Fatal("unauthorized setup created a household")
	}
	client.AssertDatabaseCount("people", 0)
}

func TestHouseholdSetupPersistsSeparateOptionalPersonAndImmutableAccountContext(t *testing.T) {
	for _, createProfile := range []bool{false, true} {
		t.Run(map[bool]string{false: "without person", true: "with person"}[createProfile], func(t *testing.T) {
			client := tests.New(t)
			admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.com", "administrator password")
			if err != nil {
				t.Fatal(err)
			}
			member, err := accounts.Create(client.Context(), "Member", "member@example.com", "a member password")
			if err != nil {
				t.Fatal(err)
			}
			household, err := households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{
				Name: "  Our House  ", Timezone: " America/New_York ", CreateProfile: createProfile,
			})
			if err != nil {
				t.Fatal(err)
			}
			current, err := households.Current(client.Context())
			if err != nil || current == nil || current.ID != 1 || current.Name != "Our House" || current.Timezone != "America/New_York" || current.Version != 1 || current.CreatedAt.IsZero() || current.UpdatedAt.IsZero() {
				t.Fatal("setup did not persist the normalized singleton household")
			}
			if current.ID != household.ID || admin.PersonID != nil {
				t.Fatal("setup mutated the supplied authentication user or returned a different household")
			}
			stored, err := model.Find[models.User](client.Context(), admin.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Role != models.RoleAdmin {
				t.Fatal("setup changed account authority")
			}
			if createProfile {
				if stored.PersonID == nil {
					t.Fatal("setup did not link the requested person")
				}
				person, err := model.Find[models.Person](client.Context(), *stored.PersonID)
				if err != nil || person.Name != admin.Name || person.HouseholdID != 1 || person.ArchivedAt != nil || person.CreatedAt.IsZero() {
					t.Fatal("setup did not persist the administrator's separate person identity")
				}
				client.AssertDatabaseCount("people", 1)
				// Even linking a member to a person associated with an admin
				// cannot confer authority; the role is the only input to policy.
				member.PersonID = stored.PersonID
				allowed, err := auth.Can(client.ActingAs(&member).Context(), models.ManageHousehold())
				if err != nil || allowed {
					t.Fatal("person selection elevated a member account")
				}
			} else {
				if stored.PersonID != nil {
					t.Fatal("setup linked an unrequested person")
				}
				client.AssertDatabaseCount("people", 0)
			}
			_, err = households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: "Overwrite", Timezone: "UTC", CreateProfile: true})
			if !errors.Is(err, households.ErrAlreadyConfigured) {
				t.Fatalf("repeated setup must conflict, got %T", err)
			}
			client.AssertDatabaseCount("households", 1)
			client.AssertDatabaseHas("households", map[string]any{"id": 1, "name": "Our House", "timezone": "America/New_York"})
		})
	}
}

func TestHouseholdSetupValidatesNamesAndNamedTimezonesWithoutWriting(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.com", "administrator password")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, timezone, field string }{
		{"   ", "UTC", "name"},
		{strings.Repeat("界", 81), "UTC", "name"},
		{"House", "", "timezone"},
		{"House", "Local", "timezone"},
		{"House", "Not/A_Timezone", "timezone"},
	} {
		_, err := households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: test.name, Timezone: test.timezone, CreateProfile: true})
		invalid, ok := errors.AsType[*web.InputError](err)
		if !ok {
			t.Fatalf("invalid setup returned %T, want a field error", err)
		}
		found := false
		for _, field := range invalid.Fields {
			found = found || field.Field == test.field
		}
		if !found {
			t.Fatalf("validation did not identify field %s", test.field)
		}
	}
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("people", 0)
	_, err = households.Setup(client.ActingAs(&admin).Context(), households.SetupInput{Name: strings.Repeat("界", 80), Timezone: "UTC"})
	if err != nil {
		t.Fatal("valid boundary name and UTC were rejected:", err)
	}
}

func TestHouseholdSetupRollsBackHouseholdAndPersonWhenAccountLinkFails(t *testing.T) {
	client := tests.New(t)
	missingAccount := models.User{ID: 999999, Name: "Missing administrator", Role: models.RoleAdmin}
	_, err := households.Setup(client.ActingAs(&missingAccount).Context(), households.SetupInput{
		Name: "Must roll back", Timezone: "UTC", CreateProfile: true,
	})
	if err == nil {
		t.Fatal("setup with a nonexistent account link unexpectedly succeeded")
	}
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("people", 0)
}

func TestHouseholdSchemaEnforcesSingletonAndRoleConstraints(t *testing.T) {
	client := tests.New(t)
	badHousehold := models.Household{ID: 2, Name: "Other house", Timezone: "UTC", Version: 1}
	err := db.Transaction(client.Context(), func(ctx context.Context) error {
		return model.Create(ctx, &badHousehold)
	})
	if err == nil {
		t.Fatal("database accepted a second singleton identity")
	}
	badUser := models.User{Name: "Invalid role", Email: "invalid@example.com", Password: "not a real hash", Role: models.Role("owner")}
	err = db.Transaction(client.Context(), func(ctx context.Context) error {
		return model.Create(ctx, &badUser)
	})
	if err == nil {
		t.Fatal("database accepted an unsupported account role")
	}
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("users", 0)
}

func TestHouseholdIdentityMigrationPreservesM0AccountsAsMembersSQLite(t *testing.T) {
	// An old-schema upgrade needs its own database. PostgreSQL RefreshDatabase
	// shares a package template already migrated to the newest schema; that
	// template cannot stand in for M0. The real PostgreSQL upgrade is exercised
	// against a fresh scratch database in tests/integration/household_test.go.
	client := tests.New(t,
		laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}),
		laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
			options.Migrations = append([]db.Migration(nil), migrations.All[:3]...)
		}),
	)
	password := "preserved migration password"
	hashed, err := hash.Make(client.Context(), password)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Table("users").Insert(client.Context(), db.Values{
		"name": "Existing account", "email": "existing@example.com", "password": hashed,
		"created_at": time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC),
		"updated_at": time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	if err := migrations.All[3].Run(client.Context()); err != nil {
		t.Fatal(err)
	}
	stored, err := model.Query[models.User]().WhereEq("email", "existing@example.com").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Existing account" || stored.Role != models.RoleMember || stored.PersonID != nil || !hash.Check(password, stored.Password) {
		t.Fatal("forward migration changed account identity, credentials, or authority")
	}
	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseCount("households", 0)
	client.AssertDatabaseCount("people", 0)
}

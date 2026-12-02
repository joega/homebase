package feature_test

import (
	"errors"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"

	"app/accounts"
	"app/households"
	"app/models"
	"app/tests"
)

func TestHouseholdUpdatesRequireAdministratorBeforeValidation(t *testing.T) {
	client, _ := preferencesFixture(t)
	member, err := accounts.Create(client.Context(), "Member", "member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*models.User{nil, &member} {
		_, err := households.Update(auth.WithUser(client.Context(), actor), households.UpdateInput{})
		denied, ok := errors.AsType[*auth.Denial](err)
		if !ok || denied.Status != 403 {
			t.Fatalf("household settings must check authority before input, got %T", err)
		}
	}
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Our House", "timezone": "UTC", "version": 1})
}

func TestHouseholdUpdateUsesOptimisticRevisionAndPreservesNewerSettings(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	original, err := households.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.Travel(time.Hour)
	updated, err := households.Update(ctx, households.UpdateInput{Name: " New Home ", Timezone: " America/Chicago ", Version: 1})
	if err != nil || updated.ID != 1 || updated.Name != "New Home" || updated.Timezone != "America/Chicago" || updated.Version != 2 || !updated.CreatedAt.Equal(original.CreatedAt) || !updated.UpdatedAt.After(original.UpdatedAt) {
		t.Fatal("settings update failed to persist a normalized new revision")
	}
	if _, err := households.Update(ctx, households.UpdateInput{Name: "Stale", Timezone: "UTC", Version: 1}); !errors.Is(err, households.ErrConflict) {
		t.Fatalf("stale household update must conflict, got %T", err)
	}
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "New Home", "timezone": "America/Chicago", "version": 2})
	client.AssertDatabaseCount("households", 1)
}

func TestHouseholdUpdateValidatesSettingsAndRevisionWithoutWriting(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	for _, item := range []struct {
		input households.UpdateInput
		field string
	}{
		{households.UpdateInput{Name: " ", Timezone: "UTC", Version: 1}, "name"},
		{households.UpdateInput{Name: "Home", Timezone: "Local", Version: 1}, "timezone"},
		{households.UpdateInput{Name: "Home", Timezone: "Invalid/Zone", Version: 1}, "timezone"},
		{households.UpdateInput{Name: "Home", Timezone: "UTC", Version: 0}, "version"},
	} {
		_, err := households.Update(ctx, item.input)
		assertPreferenceFieldError(t, err, item.field)
	}
	client.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Our House", "timezone": "UTC", "version": 1})
}

func TestHouseholdUpdateBeforeSetupReturnsNotFound(t *testing.T) {
	client := tests.New(t)
	admin, err := accounts.CreateAdministrator(client.Context(), "Administrator", "admin@example.com", "administrator password")
	if err != nil {
		t.Fatal(err)
	}
	_, err = households.Update(client.ActingAs(&admin).Context(), households.UpdateInput{Name: "New Home", Timezone: "UTC", Version: 1})
	if !db.IsNotFound(err) {
		t.Fatalf("unconfigured household update must return not found, got %T", err)
	}
	client.AssertDatabaseCount("households", 0)
}

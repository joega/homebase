//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/accounts"
	"app/bootstrap"
	"app/devices"
	"app/households"
	"app/models"
)

func TestDevicePostgresApprovalAndRevocationRejectCompetingAuthority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := deviceApplications(t, ctx)
	pending, token, err := devices.Register(first.Context(ctx), "Kitchen frame")
	checked(t, "request display approval", err)
	winner := conflictingEdits(t, ctx, devices.ErrConflict,
		func() error {
			return devices.Approve(firstActor, pending.ID, pending.Version, pending.PairingCode, true)
		},
		func() error { return devices.Revoke(secondActor, pending.ID, pending.Version) },
	)
	saved, err := devices.Find(secondActor, pending.ID)
	checked(t, "read device after competing authority changes", err)
	if saved.ID != pending.ID || saved.Version != pending.Version+1 || saved.PreferencesVersion != pending.PreferencesVersion || saved.Layout != pending.Layout {
		t.Fatal("competing authority changes changed identity/preferences or advanced the wrong version")
	}
	if winner == 0 {
		if saved.State != "approved" || saved.ApprovedAt == nil || saved.ApprovedBy == nil || !saved.AllowAttribution || saved.RevokedAt != nil {
			t.Fatal("winning approval was overwritten or partially persisted")
		}
	} else if saved.State != "revoked" || saved.RevokedAt == nil || saved.ApprovedAt != nil || saved.AllowAttribution {
		t.Fatal("winning revocation was overwritten by a stale approval")
	}
	if err := devices.Approve(firstActor, pending.ID, pending.Version, pending.PairingCode, true); !errors.Is(err, devices.ErrConflict) {
		t.Fatalf("stale approval must conflict, got %T", err)
	}
	if err := devices.Revoke(secondActor, pending.ID, pending.Version); !errors.Is(err, devices.ErrConflict) {
		t.Fatalf("stale revocation must conflict, got %T", err)
	}
	if saved.State == "approved" {
		checked(t, "revoke approved device using its saved authority version", devices.Revoke(secondActor, saved.ID, saved.Version))
		saved, err = devices.Find(firstActor, saved.ID)
		checked(t, "read terminal revocation", err)
	}
	if err := devices.Approve(firstActor, saved.ID, saved.Version, saved.PairingCode, true); !errors.Is(err, devices.ErrConflict) {
		t.Fatalf("a revoked credential cannot be approved again, got %T", err)
	}
	resolved, err := devices.Resolve(second.Context(ctx), token)
	checked(t, "resolve revoked credential for status screen", err)
	if resolved == nil || devices.CanRead(devices.WithCurrent(auth.WithUser(second.Context(ctx), (*models.User)(nil)), resolved)) || devices.CanAttribute(devices.WithCurrent(auth.WithUser(second.Context(ctx), (*models.User)(nil)), resolved)) {
		t.Fatal("revoked credential retained household access")
	}
}

func TestDevicePostgresPreferencesRejectCompetingEditsWithoutChangingAuthority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := deviceApplications(t, ctx)
	pending, token, err := devices.Register(first.Context(ctx), "Hall display")
	checked(t, "request device before preference edits", err)
	checked(t, "approve preference fixture", devices.Approve(firstActor, pending.ID, pending.Version, pending.PairingCode, false))
	original, err := devices.Find(secondActor, pending.ID)
	checked(t, "read approved preferences", err)
	inputs := []devices.PreferencesInput{{Layout: "personal", Version: original.PreferencesVersion}, {Layout: "display", Version: original.PreferencesVersion}}
	winner := conflictingEdits(t, ctx, devices.ErrConflict,
		func() error { _, err := devices.SavePreferences(first.Context(ctx), token, inputs[0]); return err },
		func() error { _, err := devices.SavePreferences(second.Context(ctx), token, inputs[1]); return err },
	)
	saved, err := devices.Find(firstActor, original.ID)
	checked(t, "read winning device preference edit", err)
	if saved.Layout != inputs[winner].Layout || saved.PreferencesVersion != original.PreferencesVersion+1 || saved.Version != original.Version || saved.State != "approved" || saved.AllowAttribution {
		t.Fatal("competing layout edits changed authority or persisted a partial/stale preference")
	}
	_, err = devices.SavePreferences(second.Context(ctx), token, devices.PreferencesInput{Layout: "auto", Version: original.PreferencesVersion})
	if !errors.Is(err, devices.ErrConflict) {
		t.Fatalf("stale layout retry must conflict, got %T", err)
	}
	checked(t, "update capability without overwriting preferences", devices.SetAttribution(secondActor, saved.ID, saved.Version, true))
	after, err := devices.Find(firstActor, saved.ID)
	checked(t, "read preferences after capability change", err)
	if after.Layout != saved.Layout || after.PreferencesVersion != saved.PreferencesVersion || after.Version != saved.Version+1 || !after.AllowAttribution {
		t.Fatal("capability change overwrote independent device preferences")
	}
	_, err = devices.SavePreferences(first.Context(ctx), token, devices.PreferencesInput{Layout: "auto", Version: saved.PreferencesVersion})
	checked(t, "save preferences using unchanged preference version after capability change", err)
}

func TestDevicePostgresRevocationSerializesWithPreferenceSave(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, firstActor, secondActor := deviceApplications(t, ctx)
	for range 6 {
		pending, token, err := devices.Register(first.Context(ctx), "Shared frame")
		checked(t, "request revocation-race fixture", err)
		checked(t, "approve revocation-race fixture", devices.Approve(firstActor, pending.ID, pending.Version, pending.PairingCode, false))
		original, err := devices.Find(firstActor, pending.ID)
		checked(t, "read authority before revocation race", err)
		type outcome struct {
			save bool
			err  error
		}
		results := make(chan outcome, 2)
		ready := make(chan struct{}, 2)
		start := make(chan struct{})
		go func() {
			ready <- struct{}{}
			<-start
			_, err := devices.SavePreferences(first.Context(ctx), token, devices.PreferencesInput{Layout: "display", Version: original.PreferencesVersion})
			results <- outcome{save: true, err: err}
		}()
		go func() {
			ready <- struct{}{}
			<-start
			results <- outcome{err: devices.Revoke(secondActor, original.ID, original.Version)}
		}()
		for range 2 {
			<-ready
		}
		close(start)
		savedBeforeRevoke := false
		for range 2 {
			select {
			case result := <-results:
				if result.save {
					if result.err != nil && !errors.Is(result.err, devices.ErrUnavailable) {
						t.Fatalf("racing preference save returned unexpected error (%T)", result.err)
					}
					savedBeforeRevoke = result.err == nil
				} else {
					checked(t, "revoke while preference save competes", result.err)
				}
			case <-ctx.Done():
				t.Fatal("device revocation/preference race did not finish before deadline")
			}
		}
		saved, err := devices.Find(firstActor, original.ID)
		checked(t, "read race result from independent application", err)
		if saved.State != "revoked" || saved.RevokedAt == nil || saved.Version != original.Version+1 {
			t.Fatal("preference write lost device revocation")
		}
		wantLayout, wantVersion := original.Layout, original.PreferencesVersion
		if savedBeforeRevoke {
			wantLayout, wantVersion = "display", original.PreferencesVersion+1
		}
		if saved.Layout != wantLayout || saved.PreferencesVersion != wantVersion {
			t.Fatal("revocation race partially persisted a rejected save or lost a successful save")
		}
		_, err = devices.SavePreferences(second.Context(ctx), token, devices.PreferencesInput{Layout: "personal", Version: saved.PreferencesVersion})
		if !errors.Is(err, devices.ErrUnavailable) {
			t.Fatalf("post-revocation save must be unavailable at the latest version, got %T", err)
		}
		after, err := devices.Find(firstActor, original.ID)
		checked(t, "read rejected post-revocation preference write", err)
		if after.Layout != saved.Layout || after.PreferencesVersion != saved.PreferencesVersion || after.Version != saved.Version {
			t.Fatal("post-revocation write changed persisted preferences or authority")
		}
	}
}

func TestDevicePostgresCredentialSurvivesRestartAndExpires(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, closeFirst := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	admin, err := accounts.CreateAdministrator(first.Context(ctx), "Administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create credential fixture administrator", err)
	actor := auth.WithUser(first.Context(ctx), &admin)
	_, err = households.Setup(actor, households.SetupInput{Name: "Home", Timezone: "UTC"})
	checked(t, "configure credential fixture household", err)
	pending, token, err := devices.Register(first.Context(ctx), "Kitchen frame")
	checked(t, "request persistent credential", err)
	checked(t, "approve persistent credential", devices.Approve(actor, pending.ID, pending.Version, pending.PairingCode, true))
	_, err = devices.SavePreferences(first.Context(ctx), token, devices.PreferencesInput{Layout: "display", Version: pending.PreferencesVersion})
	checked(t, "save durable device layout", err)
	stored, err := devices.Find(actor, pending.ID)
	checked(t, "read persisted credential hash", err)
	if stored.TokenHash == "" || stored.TokenHash == token || strings.Contains(stored.TokenHash, token) {
		t.Fatal("database retained a plaintext device credential")
	}
	encoded, err := json.Marshal(stored)
	checked(t, "serialize device for accidental credential exposure check", err)
	if strings.Contains(string(encoded), token) || strings.Contains(string(encoded), stored.TokenHash) {
		t.Fatal("device serialization exposed its credential or hash")
	}
	closeFirst()
	restarted, _ := application(t, vars)
	resolved, err := devices.Resolve(restarted.Context(ctx), token)
	checked(t, "replay browser credential after application restart", err)
	if resolved == nil || resolved.ID != stored.ID || resolved.Layout != "display" || resolved.PreferencesVersion != stored.PreferencesVersion ||
		!devices.CanRead(devices.WithCurrent(auth.WithUser(restarted.Context(ctx), (*models.User)(nil)), resolved)) || !devices.CanAttribute(devices.WithCurrent(auth.WithUser(restarted.Context(ctx), (*models.User)(nil)), resolved)) {
		t.Fatal("device approval/layout did not survive application restart")
	}
	changed, err := db.Table("devices").WhereEq("id", stored.ID).Update(restarted.Context(ctx), db.Values{"expires_at": time.Now().UTC().Add(-time.Minute)})
	checked(t, "expire isolated device fixture", err)
	if changed != 1 {
		t.Fatal("expiry fixture did not identify exactly one device")
	}
	resolved, err = devices.Resolve(restarted.Context(ctx), token)
	checked(t, "resolve expired device credential", err)
	if resolved != nil {
		t.Fatal("expired device credential still resolves")
	}
	_, err = devices.SavePreferences(restarted.Context(ctx), token, devices.PreferencesInput{Layout: "auto", Version: stored.PreferencesVersion})
	if !errors.Is(err, devices.ErrUnavailable) {
		t.Fatalf("expired credential saved preferences, got %T", err)
	}
	other, otherToken, err := devices.Register(restarted.Context(ctx), "Expired pending frame")
	checked(t, "request pending-expiry fixture", err)
	_, err = db.Table("devices").WhereEq("id", other.ID).Update(restarted.Context(ctx), db.Values{"pending_until": time.Now().UTC().Add(-time.Minute)})
	checked(t, "expire pending approval window", err)
	if err := devices.Approve(auth.WithUser(restarted.Context(ctx), &admin), other.ID, other.Version, other.PairingCode, false); !errors.Is(err, devices.ErrConflict) {
		t.Fatalf("expired pending request must reject approval, got %T", err)
	}
	resolved, err = devices.Resolve(restarted.Context(ctx), otherToken)
	checked(t, "resolve expired pending device for status", err)
	if resolved != nil && devices.CanRead(devices.WithCurrent(auth.WithUser(restarted.Context(ctx), (*models.User)(nil)), resolved)) {
		t.Fatal("expired pending device received household access")
	}
}

func TestDevicePostgresMigrationPreservesM1bHouseholdIdentity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	options.Migrations = append([]db.Migration(nil), options.Migrations[:5]...)
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, err := laravel.New(options)
	checked(t, "build M1b application before device migration", err)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close M1b migration fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	scope := old.Context(ctx)
	stamp := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	checked(t, "insert M1b household fixture", db.Table("households").Insert(scope, db.Values{
		"id": int64(1), "name": "Existing home", "timezone": "America/New_York", "version": int64(7), "created_at": stamp, "updated_at": stamp,
	}))
	personID, err := db.Table("people").InsertGetID(scope, db.Values{
		"household_id": int64(1), "name": "Retained person", "version": int64(4), "archived_at": stamp, "created_at": stamp, "updated_at": stamp,
	})
	checked(t, "insert versioned M1b person fixture", err)
	admin, err := accounts.CreateAdministrator(scope, "Account name", "admin@example.invalid", householdPassword(t))
	checked(t, "create M1b account before forward migration", err)
	_, err = db.Table("users").WhereEq("id", admin.ID).Update(scope, db.Values{"person_id": personID})
	checked(t, "link existing account and person", err)
	before, err := model.Find[models.User](scope, admin.ID)
	checked(t, "read complete account before migration", err)
	closed := old
	old = nil
	checked(t, "close M1b before upgrade", closed.Close())

	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	person, err := model.Find[models.Person](upgraded.Context(ctx), personID)
	checked(t, "read retained person after M1c migration", err)
	if person.ID != personID || person.HouseholdID != 1 || person.Name != "Retained person" || person.Version != 4 ||
		person.ArchivedAt == nil || !person.ArchivedAt.Equal(stamp) || !person.CreatedAt.Equal(stamp) || !person.UpdatedAt.Equal(stamp) {
		t.Fatal("device migration changed existing person identity, history, version or timestamps")
	}
	account, err := model.Find[models.User](upgraded.Context(ctx), admin.ID)
	checked(t, "read retained account after M1c migration", err)
	if account.ID != before.ID || account.Name != before.Name || account.Email != before.Email || account.Password != before.Password || account.Role != before.Role ||
		account.PersonID == nil || *account.PersonID != personID || !account.CreatedAt.Equal(before.CreatedAt) || !account.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("device migration changed account identity, credentials, authority, link or timestamps")
	}
	household, err := model.Find[models.Household](upgraded.Context(ctx), int64(1))
	checked(t, "read retained household after M1c migration", err)
	if household.Name != "Existing home" || household.Timezone != "America/New_York" || household.Version != 7 || !household.CreatedAt.Equal(stamp) || !household.UpdatedAt.Equal(stamp) {
		t.Fatal("device migration changed existing household settings or timestamps")
	}
	householdCount(t, upgraded.Context(ctx), "users", 1)
	householdCount(t, upgraded.Context(ctx), "people", 1)
	householdCount(t, upgraded.Context(ctx), "devices", 0)
	pending, _, err := devices.Register(upgraded.Context(ctx), "First frame")
	checked(t, "register first device after M1b upgrade", err)
	if pending.HouseholdID != household.ID || pending.State != "pending" || pending.AllowAttribution {
		t.Fatal("forward-migrated device did not start pending without capabilities")
	}
}

func deviceApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, context.Context, context.Context) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	first, _ := application(t, vars)
	call(t, ctx, first, "migrate", "--force")
	second, _ := application(t, vars)
	admin, err := accounts.CreateAdministrator(first.Context(ctx), "Administrator", "admin@example.invalid", householdPassword(t))
	checked(t, "create device fixture administrator", err)
	firstActor := auth.WithUser(first.Context(ctx), &admin)
	otherAdmin := admin
	secondActor := auth.WithUser(second.Context(ctx), &otherAdmin)
	_, err = households.Setup(firstActor, households.SetupInput{Name: "Device fixture home", Timezone: "UTC"})
	checked(t, "configure device fixture household", err)
	return first, second, firstActor, secondActor
}

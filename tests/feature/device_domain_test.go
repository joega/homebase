package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/accounts"
	"app/devices"
	"app/models"
	"app/tests"
)

func TestDeviceRegistrationIssuesDistinctPrivatePendingCredentials(t *testing.T) {
	client, _ := preferencesFixture(t)
	for _, name := range []string{"  ", strings.Repeat("界", 81), "bad\xff"} {
		_, token, err := devices.Register(client.Context(), name)
		assertPreferenceFieldError(t, err, "name")
		if token != "" {
			t.Fatal("invalid registration returned a credential")
		}
	}
	first, firstToken, err := devices.Register(client.Context(), "  Kitchen display  ")
	if err != nil {
		t.Fatal(err)
	}
	second, secondToken, err := devices.Register(client.Context(), first.Name)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || firstToken == secondToken || first.TokenHash == second.TokenHash || first.Name != "Kitchen display" {
		t.Fatal("registration did not create normalized, independent browser identities")
	}
	if first.State != "pending" || first.AllowAttribution || first.Version != 1 || first.Layout != "auto" || first.PreferencesVersion != 1 || first.ApprovedAt != nil || first.ApprovedBy != nil || first.RevokedAt != nil {
		t.Fatal("new browser was not pending with neutral default capabilities and preferences")
	}
	if len(firstToken) < 40 || len(first.PairingCode) != 8 || !first.PendingUntil.Equal(first.RequestedAt.Add(24*time.Hour)) || !first.ExpiresAt.Equal(first.RequestedAt.Add(devices.Lifetime)) {
		t.Fatal("registration did not issue a bounded approval request and long random credential")
	}
	stored, err := model.Find[models.Device](client.Context(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	serialized, err := json.Marshal(stored)
	if err != nil || stored.TokenHash == firstToken || strings.Contains(string(serialized), firstToken) || strings.Contains(string(serialized), first.TokenHash) {
		t.Fatal("persistent or serialized browser data exposed credential material")
	}
	resolved, err := devices.Resolve(client.Context(), firstToken)
	if err != nil || resolved == nil || resolved.ID != first.ID || resolved.State != "pending" {
		t.Fatal("issued pending credential could not resolve its own browser")
	}
	for _, token := range []string{"", first.PairingCode, first.TokenHash, "invalid", firstToken + "x", strings.Repeat("a", len(firstToken))} {
		resolved, err := devices.Resolve(client.Context(), token)
		if err != nil || resolved != nil {
			t.Fatal("unissued or malformed credential resolved a browser")
		}
	}
	client.AssertDatabaseCount("devices", 2)
}

func TestDeviceRegistrationRequiresConfiguredHousehold(t *testing.T) {
	client := tests.New(t)
	_, token, err := devices.Register(client.Context(), "Kitchen")
	if !db.IsNotFound(err) || token != "" {
		t.Fatal("unconfigured household issued a browser credential")
	}
	client.AssertDatabaseCount("devices", 0)
}

func TestDeviceAuthorityNeverComesFromPersonAccountOrDeviceSelection(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	device, token, err := devices.Register(client.Context(), "Kitchen")
	if err != nil {
		t.Fatal(err)
	}
	member, err := accounts.Create(client.Context(), "Member", "device-member@example.com", "member test password")
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*models.User{nil, &member} {
		actorContext := devices.WithCurrent(auth.WithUser(client.Context(), actor), &device)
		_, listErr := devices.List(actorContext)
		_, findErr := devices.Find(actorContext, device.ID)
		for _, err := range []error{
			listErr, findErr,
			devices.Approve(actorContext, device.ID, 0, device.PairingCode, true),
			devices.Revoke(actorContext, device.ID, 0),
			devices.SetAttribution(actorContext, device.ID, 0, true),
		} {
			denied, ok := errors.AsType[*auth.Denial](err)
			if !ok || denied.Status != 403 {
				t.Fatalf("device authority checked validation or trusted non-administrator: %T", err)
			}
		}
	}
	if err := devices.Approve(ctx, device.ID, device.Version, "wrong", true); !errors.Is(err, devices.ErrInvalidCode) {
		t.Fatal("administrator approved a browser with the wrong matching code")
	}
	client.AssertDatabaseHas("devices", db.Values{"id": device.ID, "state": "pending", "allow_attribution": false, "version": 1})
	if err := devices.Approve(ctx, device.ID, 1, "  "+strings.ToLower(device.PairingCode)+"  ", true); err != nil {
		t.Fatal(err)
	}
	approved, err := devices.Find(ctx, device.ID)
	if err != nil || approved.ApprovedBy == nil || *approved.ApprovedBy != admin.ID || approved.ApprovedAt == nil || approved.Version != 2 || approved.State != "approved" || !approved.AllowAttribution {
		t.Fatal("approval did not retain who approved the browser and its explicit capabilities")
	}
	if err := devices.Approve(ctx, device.ID, 1, device.PairingCode, false); !errors.Is(err, devices.ErrConflict) {
		t.Fatal("stale approval changed the granted capabilities")
	}
	if err := devices.SetAttribution(ctx, device.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := devices.SetAttribution(ctx, device.ID, 2, true); !errors.Is(err, devices.ErrConflict) {
		t.Fatal("stale capability edit overwrote the current grant")
	}
	current, err := devices.Resolve(client.Context(), token)
	if err != nil || current == nil || current.Version != 3 || current.AllowAttribution || current.PreferencesVersion != 1 || current.Layout != "auto" {
		t.Fatal("authority edits changed independent browser preferences or failed to persist")
	}
	for _, mutation := range []func() error{
		func() error { return devices.Approve(ctx, device.ID, 0, device.PairingCode, true) },
		func() error { return devices.Revoke(ctx, device.ID, 0) },
		func() error { return devices.SetAttribution(ctx, device.ID, 0, false) },
	} {
		assertPreferenceFieldError(t, mutation(), "version")
	}
	if _, err := devices.Find(ctx, 999999); !db.IsNotFound(err) {
		t.Fatal("unknown device read did not return not found")
	}
	for _, err := range []error{
		devices.Approve(ctx, 999999, 1, "anything", false),
		devices.Revoke(ctx, 999999, 1),
		devices.SetAttribution(ctx, 999999, 1, false),
	} {
		if !db.IsNotFound(err) {
			t.Fatal("unknown device mutation did not return not found")
		}
	}
}

func TestDevicePreferencesAreCredentialBoundVersionedAndSeparateFromAuthority(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	first, firstToken, err := devices.Register(client.Context(), "Kitchen")
	if err != nil {
		t.Fatal(err)
	}
	second, secondToken, err := devices.Register(client.Context(), "Bedroom")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices.SavePreferences(ctx, firstToken, devices.PreferencesInput{Layout: "display", Version: 1}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal("pending browser saved preferences")
	}
	for _, device := range []models.Device{first, second} {
		if err := devices.Approve(ctx, device.ID, 1, device.PairingCode, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []devices.PreferencesInput{{Layout: "invalid", Version: 1}, {Layout: "display", Version: 0}} {
		_, err := devices.SavePreferences(ctx, firstToken, input)
		field := "layout"
		if input.Version == 0 {
			field = "version"
		}
		assertPreferenceFieldError(t, err, field)
	}
	// Administrator authority does not replace possession of this credential.
	if _, err := devices.SavePreferences(ctx, "", devices.PreferencesInput{Layout: "display", Version: 1}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal("an account alone could save browser preferences")
	}
	firstSaved, err := devices.SavePreferences(client.Context(), firstToken, devices.PreferencesInput{Layout: "display", Version: 1})
	if err != nil || firstSaved.ID != first.ID || firstSaved.Layout != "display" || firstSaved.PreferencesVersion != 2 || firstSaved.Version != 2 || firstSaved.AllowAttribution {
		t.Fatal("browser preferences were not isolated from administrator capabilities")
	}
	if _, err := devices.SavePreferences(client.Context(), firstToken, devices.PreferencesInput{Layout: "personal", Version: 1}); !errors.Is(err, devices.ErrConflict) {
		t.Fatal("stale browser preferences silently overwrote a saved preference")
	}
	secondSaved, err := devices.SavePreferences(client.Context(), secondToken, devices.PreferencesInput{Layout: "personal", Version: 1})
	if err != nil || secondSaved.ID != second.ID || secondSaved.Layout != "personal" || secondSaved.PreferencesVersion != 2 {
		t.Fatal("second browser did not own independent preferences")
	}
	client.AssertDatabaseHas("devices", db.Values{"id": first.ID, "layout": "display", "preferences_version": 2, "version": 2, "allow_attribution": false})
	if err := devices.SetAttribution(ctx, first.ID, firstSaved.Version, true); err != nil {
		t.Fatal("preference change incorrectly conflicted with administrator authority version")
	}
	firstSaved, err = devices.SavePreferences(client.Context(), firstToken, devices.PreferencesInput{Layout: "auto", Version: 2})
	if err != nil || firstSaved.Version != 3 || !firstSaved.AllowAttribution || firstSaved.PreferencesVersion != 3 {
		t.Fatal("administrator authority change incorrectly conflicted with preference version")
	}
	client.AssertDatabaseHas("devices", db.Values{"id": second.ID, "layout": "personal", "preferences_version": 2, "version": 2, "allow_attribution": false})
}

func TestDeviceRevocationExpiryAndAccessAreCheckedWithoutBecomingAnAccount(t *testing.T) {
	client, admin := preferencesFixture(t)
	ctx := client.ActingAs(&admin).Context()
	guest := auth.WithUser[models.User](client.Context(), nil)
	device, token, err := devices.Register(client.Context(), "Hallway")
	if err != nil {
		t.Fatal(err)
	}
	assertDeviceAccess := func(ctx context.Context, read, attribute bool) {
		t.Helper()
		if devices.CanRead(ctx) != read || devices.CanAttribute(ctx) != attribute {
			t.Fatal("browser capability check returned unexpected access")
		}
		if (devices.RequireRead(ctx) == nil) != read || (devices.RequireAttribution(ctx) == nil) != attribute {
			t.Fatal("browser capability enforcement disagreed with its access checks")
		}
	}
	assertDeviceAccess(guest, false, false)
	assertDeviceAccess(devices.WithCurrent(guest, &device), false, false)
	if err := devices.Approve(ctx, device.ID, 1, device.PairingCode, false); err != nil {
		t.Fatal(err)
	}
	resolved, err := devices.Resolve(client.Context(), token)
	if err != nil || resolved == nil {
		t.Fatal("approved credential did not resolve")
	}
	deviceCtx := devices.WithCurrent(guest, resolved)
	assertDeviceAccess(deviceCtx, true, false)
	if models.CurrentUser(deviceCtx) != nil {
		t.Fatal("approved device became an account")
	}
	if err := devices.SetAttribution(ctx, device.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	resolved, _ = devices.Resolve(client.Context(), token)
	assertDeviceAccess(devices.WithCurrent(guest, resolved), true, true)
	if err := devices.Revoke(ctx, device.ID, 2); !errors.Is(err, devices.ErrConflict) {
		t.Fatal("stale administrator revoked a changed device")
	}
	if err := devices.Revoke(ctx, device.ID, 3); err != nil {
		t.Fatal(err)
	}
	resolved, err = devices.Resolve(client.Context(), token)
	if err != nil || resolved == nil || resolved.State != "revoked" || resolved.RevokedAt == nil || resolved.Version != 4 {
		t.Fatal("revocation did not preserve an honest terminal credential status")
	}
	assertDeviceAccess(devices.WithCurrent(guest, resolved), false, false)
	assertDeviceAccess(devices.WithCurrent(ctx, resolved), true, true)
	if _, err := devices.SavePreferences(client.Context(), token, devices.PreferencesInput{Layout: "display", Version: 1}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal("revoked browser saved preferences")
	}
	for _, err := range []error{devices.Approve(ctx, device.ID, 4, device.PairingCode, true), devices.Revoke(ctx, device.ID, 4), devices.SetAttribution(ctx, device.ID, 4, true)} {
		if !errors.Is(err, devices.ErrConflict) {
			t.Fatal("revoked credential was revived or mutated")
		}
	}
	pending, pendingToken, err := devices.Register(client.Context(), "Old request")
	if err != nil {
		t.Fatal(err)
	}
	client.TravelTo(pending.PendingUntil)
	if err := devices.Approve(ctx, pending.ID, pending.Version, pending.PairingCode, true); !errors.Is(err, devices.ErrConflict) {
		t.Fatal("expired pending request was approved at its expiry boundary")
	}
	if pendingStatus, err := devices.Resolve(client.Context(), pendingToken); err != nil || pendingStatus == nil || pendingStatus.State != "pending" {
		t.Fatal("overdue pending credential could not display its status")
	}
	if err := devices.Revoke(ctx, pending.ID, pending.Version); err != nil {
		t.Fatal("administrator could not dismiss an overdue pending request")
	}
	approved, approvedToken, err := devices.Register(client.Context(), "Aged display")
	if err != nil {
		t.Fatal(err)
	}
	if err := devices.Approve(ctx, approved.ID, 1, approved.PairingCode, true); err != nil {
		t.Fatal(err)
	}
	approvedPointer, _ := devices.Resolve(client.Context(), approvedToken)
	client.TravelTo(approved.ExpiresAt)
	assertDeviceAccess(devices.WithCurrent(guest, approvedPointer), false, false)
	if expired, err := devices.Resolve(client.Context(), approvedToken); err != nil || expired != nil {
		t.Fatal("credential resolved at its absolute expiry boundary")
	}
	if _, err := devices.SavePreferences(client.Context(), approvedToken, devices.PreferencesInput{Layout: "display", Version: 1}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal("expired approved credential saved preferences")
	}
}

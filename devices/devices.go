// Package devices owns durable browser credentials, administrator approval,
// revocation and per-browser presentation preferences.
package devices

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/models"
)

const CookieName = "homebase_device"
const Lifetime = 180 * 24 * time.Hour

var ErrConflict = errors.New("the device was changed by another request")
var ErrUnavailable = errors.New("the browser credential is not approved or has expired")
var ErrInvalidCode = errors.New("the matching code does not match this browser request")

type PreferencesInput struct {
	Layout  string
	Version int64
}

// Register issues a pending credential. Only its hash reaches persistent
// storage; possession of its matching code alone never authorizes a browser.
func Register(ctx context.Context, name string) (models.Device, string, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 {
		return models.Device{}, "", &web.InputError{Fields: validation.Errors{{Field: "name", Messages: []string{"Use a device name between 1 and 80 characters."}}}}
	}
	if _, err := model.Find[models.Household](ctx, int64(1)); err != nil {
		return models.Device{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	code := strings.ToUpper(hex.EncodeToString(randomBytes(4)))
	now := date.Now(ctx).UTC()
	device := models.Device{
		HouseholdID: 1, Name: name, TokenHash: tokenHash(token), PairingCode: code,
		State: "pending", Version: 1, Layout: "auto", PreferencesVersion: 1,
		RequestedAt: now, PendingUntil: now.Add(24 * time.Hour), ExpiresAt: now.Add(Lifetime),
	}
	if err := model.Create(ctx, &device); err != nil {
		return models.Device{}, "", err
	}
	return device, token, nil
}

func randomBytes(size int) []byte {
	bytes := make([]byte, size)
	// crypto/rand.Read terminates the process rather than returning an error if
	// the operating system's randomness fails on the pinned Go toolchain.
	_, _ = rand.Read(bytes)
	return bytes
}

// Resolve loads current status on every request. Pending and revoked records
// remain resolvable for an honest status screen until the credential expires.
func Resolve(ctx context.Context, token string) (*models.Device, error) {
	if !validToken(token) {
		return nil, nil
	}
	device, err := model.Query[models.Device]().WhereEq("household_id", int64(1)).
		WhereEq("token_hash", tokenHash(token)).WhereGt("expires_at", date.Now(ctx).UTC()).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &device, nil
}

func List(ctx context.Context) ([]models.Device, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return nil, err
	}
	return model.Query[models.Device]().WhereEq("household_id", int64(1)).OrderByDesc("id").Get(ctx)
}

func Find(ctx context.Context, id int64) (models.Device, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return models.Device{}, err
	}
	return find(ctx, id)
}

func Approve(ctx context.Context, id, version int64, code string, allowAttribution bool) error {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return err
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	device, err := find(ctx, id)
	if err != nil {
		return err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if subtle.ConstantTimeCompare([]byte(code), []byte(device.PairingCode)) != 1 {
		return ErrInvalidCode
	}
	now := date.Now(ctx).UTC()
	changed, err := model.Query[models.Device]().WhereEq("household_id", int64(1)).WhereEq("id", id).
		WhereEq("version", version).WhereEq("state", "pending").WhereGt("pending_until", now).WhereGt("expires_at", now).
		Update(ctx, db.Values{
			"state": "approved", "allow_attribution": allowAttribution, "version": db.Raw("version + 1"),
			"approved_by": models.CurrentUser(ctx).ID, "approved_at": now,
		})
	return authorityOutcome(ctx, id, changed, err)
}

func Revoke(ctx context.Context, id, version int64) error {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return err
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	changed, err := model.Query[models.Device]().WhereEq("household_id", int64(1)).WhereEq("id", id).
		WhereEq("version", version).WhereIn("state", []string{"pending", "approved"}).
		Update(ctx, db.Values{"state": "revoked", "version": db.Raw("version + 1"), "revoked_at": date.Now(ctx).UTC()})
	return authorityOutcome(ctx, id, changed, err)
}

func SetAttribution(ctx context.Context, id, version int64, allow bool) error {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return err
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	changed, err := model.Query[models.Device]().WhereEq("household_id", int64(1)).WhereEq("id", id).
		WhereEq("version", version).WhereEq("state", "approved").WhereGt("expires_at", date.Now(ctx).UTC()).
		Update(ctx, db.Values{"allow_attribution": allow, "version": db.Raw("version + 1")})
	return authorityOutcome(ctx, id, changed, err)
}

// SavePreferences always binds to the supplied browser credential rather than
// a form's ID. Its conditional update locks the same row as revocation, so a
// preference write cannot succeed after revocation has committed.
func SavePreferences(ctx context.Context, token string, input PreferencesInput) (models.Device, error) {
	if !validToken(token) {
		return models.Device{}, ErrUnavailable
	}
	device, err := Resolve(ctx, token)
	if err != nil {
		return models.Device{}, err
	}
	if !active(ctx, device) {
		return models.Device{}, ErrUnavailable
	}
	var fields validation.Errors
	if input.Layout != "auto" && input.Layout != "personal" && input.Layout != "display" {
		fields = append(fields, validation.FieldError{Field: "layout", Messages: []string{"Choose automatic, personal or shared display layout."}})
	}
	if input.Version < 1 {
		fields = append(fields, versionError())
	}
	if len(fields) != 0 {
		return models.Device{}, &web.InputError{Fields: fields}
	}
	var saved models.Device
	err = db.Transaction(ctx, func(ctx context.Context) error {
		changed, err := model.Query[models.Device]().WhereEq("household_id", int64(1)).WhereEq("id", device.ID).
			WhereEq("token_hash", tokenHash(token)).WhereEq("state", "approved").WhereGt("expires_at", date.Now(ctx).UTC()).
			WhereEq("preferences_version", input.Version).
			Update(ctx, db.Values{"layout": input.Layout, "preferences_version": db.Raw("preferences_version + 1")})
		if err != nil {
			return err
		}
		saved, err = find(ctx, device.ID)
		if err != nil {
			return err
		}
		if changed != 1 {
			if !active(ctx, &saved) {
				return ErrUnavailable
			}
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return models.Device{}, err
	}
	return saved, nil
}

func find(ctx context.Context, id int64) (models.Device, error) {
	return model.Query[models.Device]().WhereEq("household_id", int64(1)).Find(ctx, id)
}

func authorityOutcome(ctx context.Context, id, changed int64, err error) error {
	if err != nil {
		return err
	}
	if changed == 1 {
		return nil
	}
	if _, err := find(ctx, id); err != nil {
		return err
	}
	return ErrConflict
}

func validToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(decoded) == 32 && base64.RawURLEncoding.EncodeToString(decoded) == token
}

func tokenHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func versionError() validation.FieldError {
	return validation.FieldError{Field: "version", Messages: []string{"Use a valid device version."}}
}

func validateVersion(version int64) error {
	if version < 1 {
		return &web.InputError{Fields: validation.Errors{versionError()}}
	}
	return nil
}

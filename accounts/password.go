package accounts

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"

	"app/models"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

var ErrPasswordEmail = errors.New("enter the existing account's plain email address")
var ErrPasswordLength = errors.New("password must contain at least 12 characters and at most 72 bytes")
var ErrPasswordAccount = errors.New("no account matches that email address")
var ErrPasswordReset = errors.New("account password could not be reset")

// ResetPasswordLocally is privileged local recovery, never a web or avatar
// capability. Changing the stored hash invalidates existing account sessions
// through the framework's password fingerprint check on their next request.
func ResetPasswordLocally(ctx context.Context, email, password string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	address, e := mail.ParseAddress(email)
	if e != nil || len(email) > 254 || address.Name != "" || address.Address != email {
		return ErrPasswordEmail
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > hash.MaxBytes {
		return ErrPasswordLength
	}
	hashed, e := hash.Make(ctx, password)
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrPasswordReset
	}
	e = db.Transaction(ctx, func(ctx context.Context) error {
		user, e := model.Query[models.User]().WhereEq("email", email).LockForUpdate().First(ctx)
		if db.IsNotFound(e) {
			return ErrPasswordAccount
		}
		if e != nil {
			return e
		}
		n, e := model.Query[models.User]().WhereEq("id", user.ID).Update(ctx, db.Values{"password": hashed, "remember_token": nil})
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrPasswordReset
		}
		return nil
	})
	if e == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(e, ErrPasswordAccount) {
		return ErrPasswordAccount
	}
	return ErrPasswordReset
}

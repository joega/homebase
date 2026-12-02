// Package accounts provides local household account provisioning.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"app/models"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

// Create validates and creates an account. An existing email is never updated.
// The password is used exactly as supplied and is never included in errors.
func Create(ctx context.Context, name, email, password string) (models.User, error) {
	return create(ctx, name, email, password, models.RoleMember)
}

// CreateAdministrator is explicit local provisioning. Public account creation
// must use Create, which always creates a member.
func CreateAdministrator(ctx context.Context, name, email, password string) (models.User, error) {
	return create(ctx, name, email, password, models.RoleAdmin)
}

func create(ctx context.Context, name, email, password string, role models.Role) (models.User, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 {
		return models.User{}, errors.New("name must contain between 1 and 80 characters")
	}

	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || len(email) > 254 || address.Name != "" || address.Address != email {
		return models.User{}, errors.New("email must be a plain email address")
	}

	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > hash.MaxBytes {
		return models.User{}, errors.New("password must contain at least 12 characters and at most 72 bytes")
	}
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return models.User{}, fmt.Errorf("hash password: %w", err)
	}

	user := models.User{Name: name, Email: email, Password: hashed, Role: role}
	// A failed unique constraint must not abort a caller's enclosing transaction.
	err = db.Transaction(ctx, func(ctx context.Context) error {
		return model.Create(ctx, &user)
	})
	if err != nil {
		return models.User{}, fmt.Errorf("create account: %w", err)
	}
	return user, nil
}

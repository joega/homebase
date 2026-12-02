package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
)

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	Role            Role       `json:"role" db:",default"`
	PersonID        *int64     `json:"person_id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

// ManageHousehold checks account authority, independently of person selection.
func ManageHousehold() auth.Ability[User] {
	return func(user *User) error {
		return auth.Allow(user.Role == RoleAdmin)
	}
}

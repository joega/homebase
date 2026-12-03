package accounts

import (
	"context"
	"errors"

	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var ErrAuthPasswordUpdate = errors.New("account password could not be updated")

// AuthUsers prevents a login's automatic bcrypt upgrade from restoring a
// password that privileged local recovery replaced while login was hashing.
type AuthUsers struct {
	auth.ModelUsers[models.User]
}

func (AuthUsers) UpdatePassword(ctx context.Context, user *models.User, hashed string) error {
	if user == nil || user.ID <= 0 {
		return auth.ErrUnauthenticated
	}
	n, err := model.Query[models.User]().WhereEq("id", user.ID).WhereEq("password", user.Password).
		Update(ctx, db.Values{"password": hashed})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrAuthPasswordUpdate
	}
	if n != 1 {
		return auth.ErrUnauthenticated
	}
	user.Password = hashed
	return nil
}

package commands

import (
	"context"
	"errors"

	"app/accounts"
	"go.laravel.com/console"
)

type ResetUserPassword struct{}

func (*ResetUserPassword) Name() string { return "homebase:user-password" }
func (*ResetUserPassword) Description() string {
	return "Reset an existing local account password using hidden prompts"
}
func (*ResetUserPassword) Run(ctx context.Context, c *console.Console) error {
	email, e := c.Ask(ctx, "Account email", console.Required())
	if e != nil {
		return e
	}
	password, e := passwordPrompt(ctx, c, "New password")
	if e != nil {
		return e
	}
	confirmation, e := passwordPrompt(ctx, c, "Confirm new password")
	if e != nil {
		return e
	}
	if password != confirmation {
		return errors.New("password confirmation does not match")
	}
	if e = accounts.ResetPasswordLocally(ctx, email, password); e != nil {
		return e
	}
	c.Success("Password updated. Sign in with your new password.")
	return nil
}

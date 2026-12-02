package commands

import (
	"context"

	"app/accounts"

	"go.laravel.com/console"
)

// CreateUser provisions an account locally without exposing a signup endpoint.
type CreateUser struct{}

func (CreateUser) Name() string { return "homebase:user" }

func (CreateUser) Description() string { return "Create a local household account" }

func (CreateUser) Run(ctx context.Context, c *console.Console) error {
	name, err := c.Ask(ctx, "Name", console.Required())
	if err != nil {
		return err
	}
	email, err := c.Ask(ctx, "Email", console.Required())
	if err != nil {
		return err
	}
	password, err := c.Secret(ctx, "Password", console.Required())
	if err != nil {
		return err
	}
	if _, err = accounts.Create(ctx, name, email, password); err != nil {
		return err
	}
	c.Success("Account created.")
	return nil
}

package commands

import (
	"context"
	"flag"

	"app/accounts"

	"go.laravel.com/console"
)

// CreateUser provisions an account locally without exposing a signup endpoint.
type CreateUser struct {
	admin bool
}

func (*CreateUser) Name() string { return "homebase:user" }

func (*CreateUser) Description() string { return "Create a local household account" }

func (command *CreateUser) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&command.admin, "admin", false, "Explicitly create an administrator account")
}

func (command *CreateUser) Run(ctx context.Context, c *console.Console) error {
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
	create := accounts.Create
	if command.admin {
		create = accounts.CreateAdministrator
	}
	if _, err = create(ctx, name, email, password); err != nil {
		return err
	}
	c.Success("Account created.")
	return nil
}

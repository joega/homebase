package commands

import (
	"context"
	"flag"
	"strconv"

	"app/accounts"
	"go.laravel.com/console"
)

// CreateUserLink is explicit local maintenance, never an HTTP capability.
type CreateUserLink struct{ account, person, expectedPerson string }

func (*CreateUserLink) Name() string { return "homebase:user-link" }
func (*CreateUserLink) Description() string {
	return "Explicitly link or unlink a local account and household person without changing account authority"
}
func (command *CreateUserLink) Flags(flags *flag.FlagSet) {
	// Parse known values in Run so malformed input cannot escape in flag's
	// integer conversion diagnostics. The sentinel still requires every flag.
	flags.StringVar(&command.account, "account", "-1", "Explicit existing account ID")
	flags.StringVar(&command.person, "person", "-1", "Explicit active household person ID; zero unlinks")
	flags.StringVar(&command.expectedPerson, "expected-person", "-1", "Required current person ID; zero means unlinked")
}
func (command *CreateUserLink) Run(ctx context.Context, out *console.Console) error {
	values := [3]int64{}
	for i, raw := range []string{command.account, command.person, command.expectedPerson} {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || strconv.FormatInt(value, 10) != raw {
			return accounts.ErrLinkIntent
		}
		values[i] = value
	}
	if e := accounts.LinkPersonLocally(ctx, values[0], values[1], values[2]); e != nil {
		return e
	}
	out.Success("Account-person mapping saved. Account authority is unchanged.")
	return nil
}

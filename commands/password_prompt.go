package commands

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.laravel.com/console"
	"golang.org/x/term"
)

var errPasswordPrompt = errors.New("password input requires an interactive terminal")

// The pinned console.Secret trims whitespace. Passwords must retain exactly
// what was entered, so use the existing terminal library without that transform.
func passwordPrompt(ctx context.Context, c *console.Console, question string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// Laravel's scripted console input supplies answers without a terminal.
	if input, ok := c.Input.(interface{ Answer(string) (string, error) }); ok {
		value, e := input.Answer(question)
		if e != nil {
			return "", errPasswordPrompt
		}
		return value, nil
	}
	input, ok := c.Input.(*os.File)
	if !ok || !term.IsTerminal(int(input.Fd())) {
		return "", errPasswordPrompt
	}
	fd := int(input.Fd())
	state, e := term.GetState(fd)
	if e != nil {
		return "", errPasswordPrompt
	}
	defer term.Restore(fd, state)
	fmt.Fprint(c.Stderr(), question+" ")
	defer fmt.Fprintln(c.Stderr())
	type result struct {
		value []byte
		err   error
	}
	read := make(chan result, 1)
	go func() {
		value, e := term.ReadPassword(fd)
		read <- result{value, e}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case answer := <-read:
		if answer.err != nil {
			return "", errPasswordPrompt
		}
		return string(answer.value), nil
	}
}

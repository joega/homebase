package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	restore, e := hidePasswordInput(fd)
	if e != nil {
		return "", errPasswordPrompt
	}
	defer restore()
	fmt.Fprint(c.Stderr(), question+" ")
	defer fmt.Fprintln(c.Stderr())
	type result struct {
		value []byte
		err   error
	}
	read := make(chan result, 1)
	go func() {
		value, e := readPasswordLine(input)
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

// The goroutine only reads. Terminal changes happen synchronously before the
// prompt, and cancellation restores them without a late reader changing them.
func readPasswordLine(input *os.File) ([]byte, error) {
	var value []byte
	var next [1]byte
	for {
		n, err := input.Read(next[:])
		if n > 0 {
			if next[0] == '\n' || next[0] == '\r' {
				return value, nil
			}
			value = append(value, next[0])
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.EOF
		}
	}
}

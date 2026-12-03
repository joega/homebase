//go:build !linux

package commands

import "errors"

// Interactive server maintenance is supported on Linux. Refuse secret input
// elsewhere rather than use an unverified terminal implementation.
func hidePasswordInput(int) (func(), error) {
	return nil, errors.New("interactive hidden password input is supported on Linux only")
}

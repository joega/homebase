//go:build !linux

package commands

// Interactive server maintenance is supported on Linux. Refuse secret input
// elsewhere rather than use an unverified terminal implementation.
func hidePasswordInput(int) (func(), error) {
	return nil, errPasswordPrompt
}

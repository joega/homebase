//go:build linux

package commands

import "golang.org/x/sys/unix"

func hidePasswordInput(fd int) (func(), error) {
	original, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, errPasswordPrompt
	}
	hidden := *original
	hidden.Lflag &^= unix.ECHO
	hidden.Lflag |= unix.ICANON | unix.ISIG
	hidden.Iflag |= unix.ICRNL
	if err = unix.IoctlSetTermios(fd, unix.TCSETS, &hidden); err != nil {
		return nil, errPasswordPrompt
	}
	return func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, original) }, nil
}

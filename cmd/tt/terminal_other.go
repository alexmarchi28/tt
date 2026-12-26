//go:build !(linux || darwin || dragonfly || freebsd || netbsd || openbsd || windows)

package main

import "errors"

// openTTY fails, tt is still mostly usable via tcell.
func openTTY() (terminal, error) {
	return nil, errors.New("the terminal can't be opened on this system")
}

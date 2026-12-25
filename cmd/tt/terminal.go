package main

import (
	"io"
	"os"
)

// terminal is the terminal tt runs in, for what the screen can't do.
type terminal interface {
	io.WriteCloser

	// supportsGraphics tells whether the terminal supports the graphics
	// protocol of kitty. It asks the terminal, so it must be called before a
	// screen starts reading, or the reply would be taken for keys.
	supportsGraphics() bool
	// cellSize returns the size of a cell in pixels, if known.
	cellSize() (width, height int, ok bool)
}

// ttyPath is the terminal of the process.
const ttyPath = "/dev/tty"

// tty is the terminal of the process.
type tty struct{ *os.File }

// openTTY opens the terminal of the process. It fails on windows.
func openTTY() (terminal, error) {
	f, err := os.OpenFile(ttyPath, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}

	return tty{f}, nil
}

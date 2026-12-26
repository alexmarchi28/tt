package main

import (
	"io"
	"time"
)

// cursorShaper sets the shape of the terminal cursor while typing.
type cursorShaper interface {
	typing()  // Uses the cursor shape of typing.
	restore() // Restores the cursor shape.
}

// typingCursor returns the cursor shown on tty while typing: a caret gliding
// between the characters if d asks for it and tty can show it, or else a bar
// if tty can change the shape of its cursor.
func typingCursor(tty terminal, d displaySettings, now func() time.Time) cursorShaper {
	if d.smoothCursor {
		if c, ok := newCaret(tty, d.glide, now); ok {
			return c
		}
	}

	if !tty.shapesCursor() {
		return keptCursor{}
	}

	return ttyCursor{tty}
}

// ttyCursor shows a bar cursor while typing by writing escape sequences to
// the terminal.
type ttyCursor struct{ tty io.Writer }

func (c ttyCursor) typing() { _, _ = io.WriteString(c.tty, "\033[5 q") }

// restore assumes the original cursor shape was a block (the one true cursor
// shape), there doesn't appear to be a good way to save/restore the shape if
// the user has changed it from the otcs.
func (c ttyCursor) restore() { _, _ = io.WriteString(c.tty, "\033[2 q") }

// keptCursor leaves the cursor shape as it is.
type keptCursor struct{}

func (keptCursor) typing()  {}
func (keptCursor) restore() {}

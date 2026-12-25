package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math"
	"time"

	"github.com/gdamore/tcell"
)

const (
	// defaultGlide is how long the caret takes to reach another character
	// unless configured, see -glide.
	defaultGlide = 90 * time.Millisecond
	maxGlide     = time.Second

	// caretInterval is the interval between the frames of a glide, short
	// enough for a 120 Hz display.
	caretInterval = 8 * time.Millisecond

	caretImage = 7711 // Identifies the image of the caret in the terminal.
	imageChunk = 4096 // Most bytes of image data an escape sequence can have.
)

// caret is a bar gliding between the characters, which the cursor of a
// terminal can't do since it moves by whole cells. It is a thin image placed
// over the text with the graphics protocol of kitty:
// https://sw.kovidgoyal.net/kitty/graphics-protocol/
//
// It writes to the terminal behind the back of the screen, so it must be used
// by the goroutine drawing the screen, once the screen is shown.
type caret struct {
	tty   terminal
	glide time.Duration // How long it takes to reach another character.
	now   func() time.Time

	color        tcell.Color
	cellW, cellH int // Size of a cell in pixels.

	created  bool    // Whether the terminal has the image.
	row      int     // Row of cells the caret is on.
	from, to float64 // Ends of the glide, in pixels from the left of the screen.
	start    time.Time
	drawn    int // Pixel the caret was last drawn at, -1 for none.
}

// newCaret returns a caret drawn on tty which glides for the given time, or
// false if tty can't show it. It must be called before a screen starts reading
// from the terminal.
func newCaret(tty terminal, glide time.Duration, now func() time.Time) (*caret, bool) {
	if _, _, ok := tty.cellSize(); !ok || !tty.supportsGraphics() {
		return nil, false
	}

	return &caret{tty: tty, glide: glide, now: now}, true
}

// loadRememberedGlide returns the duration given last to -glide, or the default
// one if there is none or it isn't valid.
func loadRememberedGlide(st configStore) time.Duration {
	cfg, err := st.Config()
	if err != nil || !validGlide(time.Duration(cfg.Glide)*time.Millisecond) {
		return defaultGlide
	}

	return time.Duration(cfg.Glide) * time.Millisecond
}

func validGlide(d time.Duration) bool {
	return d >= time.Millisecond && d <= maxGlide
}

// typing does nothing, the caret appears once shown.
func (c *caret) typing() {}

// restore removes the caret from the terminal.
func (c *caret) restore() {
	if c.created {
		c.printf("\033_Ga=d,d=I,i=%d,q=2\033\\", caretImage)
		c.created = false
	}
}

// show moves the caret to the left edge of a cell, gliding there from
// wherever it is now. It jumps to another line, or if it wasn't shown yet.
func (c *caret) show(x, y int, color tcell.Color) {
	if w, h, ok := c.tty.cellSize(); ok && (w != c.cellW || h != c.cellH) {
		c.restore()
		c.cellW, c.cellH = w, h
	}
	if color != c.color {
		c.restore()
		c.color = color
	}

	to := float64(x*c.cellW - c.width()/2)
	if to < 0 {
		to = 0
	}

	switch {
	case !c.created:
		c.create()
		c.from, c.to, c.row, c.drawn = to, to, y, -1
	case y != c.row:
		c.from, c.to, c.row, c.drawn = to, to, y, -1
	case to != c.to:
		now := c.now()
		c.from, _ = c.position(now)
		c.to, c.start = to, now
	}
}

// jump makes the caret appear where it is shown next, rather than glide there.
func (c *caret) jump() { c.row = -1 }

// draw draws the caret where it is now, and tells whether it is still
// gliding.
func (c *caret) draw() (gliding bool) {
	if !c.created {
		return false
	}

	x, gliding := c.position(c.now())
	if px := int(math.Round(x)); px != c.drawn {
		c.drawn = px

		//An image placed again with the same placement moves. The cursor is
		//put back where the screen left it.
		c.printf("\0337\033[%d;%dH\033_Ga=p,i=%d,p=1,X=%d,z=1,C=1,q=2\033\\\0338",
			c.row+1, px/c.cellW+1, caretImage, px%c.cellW)
	}

	return gliding
}

// position returns where the caret is at the given time, in pixels, and
// whether it is still gliding.
func (c *caret) position(now time.Time) (x float64, gliding bool) {
	elapsed := now.Sub(c.start)
	if c.from == c.to || elapsed >= c.glide {
		return c.to, false
	}

	left := 1 - float64(elapsed)/float64(c.glide)
	return c.to - (c.to-c.from)*left*left, true //Slows down on arrival.
}

// width returns the width of the caret in pixels.
func (c *caret) width() int {
	if w := c.cellW / 8; w > 2 {
		return w
	}

	return 2
}

// create sends the image of the caret to the terminal, without showing it.
func (c *caret) create() {
	r, g, b := c.color.RGB()
	pixels := bytes.Repeat([]byte{byte(r), byte(g), byte(b)}, c.width()*c.cellH)
	data := base64.StdEncoding.EncodeToString(pixels)

	keys := fmt.Sprintf("a=t,f=24,s=%d,v=%d,i=%d,", c.width(), c.cellH, caretImage)
	for len(data) > imageChunk {
		c.printf("\033_G%sq=2,m=1;%s\033\\", keys, data[:imageChunk])
		keys, data = "", data[imageChunk:]
	}
	c.printf("\033_G%sq=2,m=0;%s\033\\", keys, data)

	c.created = true
}

func (c *caret) printf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(c.tty, format, args...)
}

package main

import (
	"encoding/base64"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell"
)

// caretAt is a place the caret was drawn at: its row of cells and its pixel
// from the left.
type caretAt struct{ row, px int }

var caretPlacement = regexp.MustCompile(`\x1b7\x1b\[(\d+);(\d+)H\x1b_Ga=p,i=7711,p=1,X=(\d+),z=1,C=1,q=2\x1b\\\x1b8`)

// caretPixels returns where the caret was drawn on tty, with cells of the
// given width.
func caretPixels(tty *ttyBuffer, cellW int) []caretAt {
	var all []caretAt
	for _, m := range caretPlacement.FindAllStringSubmatch(tty.String(), -1) {
		row, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])
		offset, _ := strconv.Atoi(m[3])
		all = append(all, caretAt{row - 1, (col-1)*cellW + offset})
	}

	return all
}

func newTestCaret(t *testing.T) (*caret, *ttyBuffer, *fakeClock) {
	t.Helper()

	tty, clock := &ttyBuffer{cellW: 16, cellH: 32}, newFakeClock()
	c, ok := newCaret(tty, clock.now)
	if !ok {
		t.Fatal("no caret on a terminal supporting graphics")
	}

	return c, tty, clock
}

func TestCaretNeedsGraphics(t *testing.T) {
	t.Parallel()

	if _, ok := newCaret(&ttyBuffer{}, newFakeClock().now); ok {
		t.Error("caret on a terminal without graphics")
	}
}

func TestCaretGlides(t *testing.T) {
	t.Parallel()

	c, tty, clock := newTestCaret(t)
	show := func(x, y int, wantGliding bool) {
		t.Helper()

		c.show(x, y, tcell.ColorRed)
		if gliding := c.draw(); gliding != wantGliding {
			t.Errorf("caret shown at (%d, %d): gliding = %t, want %t", x, y, gliding, wantGliding)
		}
	}

	show(2, 1, false) // Appears at once.
	show(3, 1, true)
	clock.advance(caretGlide / 2)
	c.draw()
	show(4, 1, true) // Goes on from where it is.
	clock.advance(caretGlide / 2)
	c.draw()
	clock.advance(caretGlide / 2)
	if c.draw() {
		t.Error("still gliding after the time of a glide")
	}
	show(0, 2, false) // Jumps to another line, staying on the screen.
	c.jump()
	show(2, 2, false) // Jumps when told to.

	want := []caretAt{{1, 31}, {1, 43}, {1, 58}, {1, 63}, {2, 0}, {2, 31}}
	if got := caretPixels(tty, 16); !reflect.DeepEqual(got, want) {
		t.Errorf("caret at %v, want %v", got, want)
	}
}

func TestCaretImage(t *testing.T) {
	t.Parallel()

	c, tty, _ := newTestCaret(t)
	tty.cellW, tty.cellH = 80, 160 // Too large for a single escape sequence.
	c.show(0, 0, tcell.NewHexColor(0x102030))

	var data strings.Builder
	chunks := regexp.MustCompile(`\x1b_G([^;]*);([^\x1b]*)\x1b\\`).FindAllStringSubmatch(tty.String(), -1)
	for i, m := range chunks {
		if len(m[2]) > 4096 {
			t.Errorf("chunk %d has %d bytes, want at most 4096", i, len(m[2]))
		}
		if last := strings.HasSuffix(m[1], "m=0"); last != (i == len(chunks)-1) {
			t.Errorf("chunk %d of %d has the keys %s", i, len(chunks), m[1])
		}
		data.WriteString(m[2])
	}
	if len(chunks) < 2 || chunks[0][1] != "a=t,f=24,s=10,v=160,i=7711,q=2,m=1" {
		t.Fatalf("image sent as %d chunks, the first with the keys %q", len(chunks), chunks[0][1])
	}

	pixels, err := base64.StdEncoding.DecodeString(data.String())
	if err != nil || string(pixels) != strings.Repeat("\x10\x20\x30", 10*160) {
		t.Errorf("image of %d bytes, %v, want 10x160 pixels of the colour", len(pixels), err)
	}
}

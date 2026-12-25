package main

import (
	"sort"
	"time"
)

// scrollFade is how long the lines scrolled in and out of the text shown take
// to fade.
const scrollFade = 180 * time.Millisecond

// lineWindow is the part of the lines of a text which is shown, scrolling to
// follow the cursor.
type lineWindow struct {
	starts     []int     // Position in the text of the start of each line.
	end        int       // Length of the text.
	height     int       // Number of lines shown.
	top        int       // First line shown.
	scrolledAt time.Time // When the lines last scrolled down, zero if they didn't since scrolling up.
}

// newLineWindow shows height lines of text, among which the one of the cursor.
func newLineWindow(text []rune, height, cursor int) lineWindow {
	w := lineWindow{starts: []int{0}, end: len(text), height: height}
	for i, r := range text {
		if r == '\n' {
			w.starts = append(w.starts, i+1)
		}
	}
	w.top = w.topFor(cursor)

	return w
}

// topFor returns the first line to show for the cursor to be on the screen,
// along with the line following it. The lines shown stay the same as long as
// possible.
func (w *lineWindow) topFor(cursor int) int {
	line := sort.SearchInts(w.starts, cursor+1) - 1

	top := w.top
	if last := top + w.height - 1; line >= last {
		top += line - last + 1
	}

	if top > line {
		top = line
	}

	return clamp(top, 0, len(w.starts)-w.height)
}

// follow scrolls the lines after the cursor moved.
func (w *lineWindow) follow(cursor int, now time.Time) {
	top := w.topFor(cursor)
	if top > w.top {
		w.scrolledAt = now
	} else if top < w.top {
		w.scrolledAt = time.Time{} //Lines only fade upwards.
	}

	w.top = top
}

// fadeLeft returns the part of the fade of the last scroll which is still to
// be shown, from 1 when it starts to 0 once it is over.
func (w *lineWindow) fadeLeft(now time.Time) float64 {
	if w.scrolledAt.IsZero() {
		return 0
	}

	elapsed := now.Sub(w.scrolledAt)
	if elapsed >= scrollFade {
		return 0
	}

	return 1 - float64(elapsed)/float64(scrollFade)
}

// shown returns the positions in the text of the start and of the end of the
// lines shown.
func (w *lineWindow) shown() (start, end int) { return w.span(w.top, w.height) }

// above returns the positions of the start and of the end of the line above
// those shown, which must have been scrolled.
func (w *lineWindow) above() (start, end int) { return w.span(w.top-1, 1) }

// span returns the positions of the start and of the end of n lines, without
// the last line break.
func (w *lineWindow) span(first, n int) (start, end int) {
	if n > 0 && first+n < len(w.starts) {
		return w.starts[first], w.starts[first+n] - 1
	}

	return w.starts[first], w.end
}

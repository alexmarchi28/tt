package main

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

// frame is what the screen shows at a moment of a test, see view.draw.
type frame struct {
	text  []rune // The lines shown.
	typed []rune // What was typed at each position of text, see typing.State.
	idx   int    // Position of the cursor in text.
	top   int    // Number of lines scrolled out above text.

	//While scrolling, the line scrolled out fades out above text and the last
	//line of text fades in.
	scroll     float64 // Part of the fade left, from 1 to 0 when not scrolling.
	above      []rune  // The line scrolled out.
	aboveTyped []rune  // What was typed at each position of above.

	x, y   int // Position of the text on the screen.
	nc, nr int // Size of the text.

	pace        int // Position of the pacer in text, -1 for none.
	attribution string
	timed       bool          // Whether the time left is shown.
	timeLeft    time.Duration // Time left before the time limit.
	stats       *testResult   // Live statistics, nil before the test starts.

	status   string   // Status message, empty for none.
	help     []string // Lines of the help of the keys.
	showHelp bool
}

// viewOptions say how the text of tests is shown.
type viewOptions struct {
	bold             bool // Embolden typed text.
	highlightCurrent bool // Highlight the current word.
	highlightNext    bool // Highlight the next word.
	blind            bool // Show mistakes like correctly typed characters.
	showWpm          bool
	showAccuracy     bool
}

// view draws the frames of tests on the screen, in the colours of a theme.
type view struct {
	scr   tcell.Screen
	opts  viewOptions
	caret *caret // Shown rather than the cursor of the terminal, nil for none.
	top   int    // Lines scrolled out in the last frame.

	defaultStyle        tcell.Style
	correctStyle        tcell.Style
	currentWordStyle    tcell.Style
	nextWordStyle       tcell.Style
	incorrectStyle      tcell.Style
	incorrectSpaceStyle tcell.Style
	caretColor          tcell.Color
	fadeColor           tcell.Color
}

func newView(scr tcell.Screen, th theme, opts viewOptions) *view {
	v := &view{scr: scr, opts: opts}
	v.setTheme(th)

	return v
}

// setTheme draws the next frames in the colours of th.
func (v *view) setTheme(th theme) {
	def := tcell.StyleDefault.Foreground(th.fgcol).Background(th.bgcol)

	correctStyle := def.Foreground(th.hicol)
	if v.opts.bold {
		correctStyle = correctStyle.Bold(true)
	}

	currentWordStyle := def.Foreground(th.hicol2)
	nextWordStyle := def.Foreground(th.hicol3)
	if !v.opts.highlightNext {
		currentWordStyle = nextWordStyle
		nextWordStyle = def
	}
	if !v.opts.highlightCurrent {
		currentWordStyle = def
	}

	v.defaultStyle = def
	v.correctStyle = correctStyle
	v.currentWordStyle = currentWordStyle
	v.nextWordStyle = nextWordStyle
	v.incorrectStyle = def.Foreground(th.errcol)
	v.incorrectSpaceStyle = def.Background(th.errcol)
	v.caretColor = th.hicol3 //Stands out more than hicol2 in most themes.
	v.fadeColor = th.fadecol
}

// clear clears the screen with the background of the theme.
func (v *view) clear() {
	v.removeCaret()
	v.scr.SetStyle(v.defaultStyle)
	v.scr.Clear()
}

// sync redraws the whole terminal.
func (v *view) sync() {
	v.removeCaret() //Clearing the terminal may delete its image.
	v.scr.Sync()
}

// removeCaret removes the caret until the next frame.
func (v *view) removeCaret() {
	if v.caret != nil {
		v.caret.restore()
	}
}

func (v *view) draw(f frame) {
	sw, sh := v.scr.Size()
	if v.fadeColor == tcell.ColorDefault {
		f.scroll = 0
	}

	v.clearHelpArea(f.help, sw, sh)
	v.clearText(f)
	if f.scroll > 0 {
		v.drawLineAbove(f)
	}
	cx, cy := v.drawText(f)
	if v.caret == nil {
		v.scr.ShowCursor(cx, cy)
	} else {
		v.scr.HideCursor()
	}

	aw, ah := calcStringDimensions(f.attribution)
	drawString(v.scr, f.x+f.nc-aw, f.y+f.nr+1, f.attribution, v.defaultStyle)

	if f.timed {
		drawString(v.scr, f.x+f.nc/2, f.y+f.nr+ah+1, "      ", v.defaultStyle)
		drawString(v.scr, f.x+f.nc/2, f.y+f.nr+ah+1, strconv.Itoa(int(f.timeLeft/time.Second)+1), v.defaultStyle)
	}

	if f.stats != nil {
		v.drawLiveStats(f.x+f.nc/2-4, f.y-2, *f.stats)
	}

	v.drawStatus(f.status, sw, sh)

	if f.showHelp {
		v.drawHelp(f.help, sw, sh)
	}

	//Potentially inefficient, but seems to be good enough
	v.scr.Show()

	if cx < 0 || cx >= sw || cy < 0 || cy >= sh {
		v.removeCaret()
	} else if v.caret != nil {
		if f.top != v.top { //The cursor is on another line, although not on the screen.
			v.caret.jump()
		}
		v.caret.show(cx, cy, v.caretColor)
	}
	v.top = f.top
}

// clearText erases the text and the line above it, whose lines change when
// scrolling.
func (v *view) clearText(f frame) {
	for y := f.y - 1; y < f.y+f.nr; y++ {
		for x := f.x; x < f.x+f.nc; x++ {
			v.scr.SetContent(x, y, ' ', nil, v.defaultStyle)
		}
	}
}

// drawLineAbove draws the line fading out above the text.
func (v *view) drawLineAbove(f frame) {
	x := f.x
	for i, r := range f.above {
		x += drawRune(v.scr, x, f.y-1, r, v.fade(v.typedStyle(r, f.aboveTyped[i]), 1-f.scroll))
	}
}

// typedStyle returns the style of r once typed was typed in its place.
func (v *view) typedStyle(r, typed rune) tcell.Style {
	switch {
	case v.opts.blind || r == typed:
		return v.correctStyle
	case r == ' ' || r == '\t':
		return v.incorrectSpaceStyle
	default:
		return v.incorrectStyle
	}
}

// fade returns style with its colours faded into the background, from 0 for
// not at all to 1.
func (v *view) fade(style tcell.Style, amount float64) tcell.Style {
	fg, bg, _ := style.Decompose()
	return style.Foreground(mixColors(fg, v.fadeColor, amount)).Background(mixColors(bg, v.fadeColor, amount))
}

// mixColors returns the colour between two others, from 0 for a to 1 for b.
// The colours of the terminal, which are unknown, are left as they are.
func mixColors(a, b tcell.Color, amount float64) tcell.Color {
	if a == tcell.ColorDefault || b == tcell.ColorDefault {
		return a
	}

	mix := func(a, b int32) int32 { return a + int32(math.Round(float64(b-a)*amount)) }
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()

	return tcell.NewRGBColor(mix(ar, br), mix(ag, bg), mix(ab, bb))
}

// drawText draws the text of the test, styling each character according to
// what was typed. The character at the pacer is reversed. It returns the
// cell of the cursor, (-1, -1) past the end of the text.
func (v *view) drawText(f frame) (cursorX, cursorY int) {
	cursorX, cursorY = -1, -1
	cx, cy := f.x, f.y
	wordPositions := typing.WordPositions(f.text, f.idx)

	for i, r := range f.text {
		if r == '\n' {
			cy++
			cx = f.x
			continue
		}

		if i == f.idx {
			cursorX, cursorY = cx, cy
		}

		var style tcell.Style
		switch {
		case i >= f.idx && wordPositions[i] == 0:
			style = v.currentWordStyle
		case i >= f.idx && wordPositions[i] == 1:
			style = v.nextWordStyle
		case i >= f.idx:
			style = v.defaultStyle
		default:
			style = v.typedStyle(r, f.typed[i])
		}

		if f.scroll > 0 && cy == f.y+f.nr-1 {
			style = v.fade(style, f.scroll)
		}

		if i == f.pace {
			style = style.Reverse(true)
		}

		cx += drawRune(v.scr, cx, cy, r, style)
	}

	return cursorX, cursorY
}

// drawLiveStats draws the enabled live statistics above the text.
func (v *view) drawLiveStats(x, y int, r testResult) {
	if r.duration <= 1e7 { //Avoid flashing large numbers on test start.
		return
	}

	wpmY := y
	if v.opts.showAccuracy {
		drawString(v.scr, x, y, formatLiveAccuracy(r.accuracy()), v.defaultStyle)
		wpmY--
	}

	if v.opts.showWpm {
		drawString(v.scr, x, wpmY, fmt.Sprintf("WPM: %-10d\n", r.wpm()), v.defaultStyle)
	}
}

func formatLiveAccuracy(accuracy float64) string {
	if accuracy == 100 {
		return fmt.Sprintf("Accuracy: %.0f%%\n", accuracy)
	}

	return fmt.Sprintf("Accuracy: %.2f%%\n", accuracy)
}

// drawStatus draws the status message, if any, centered on the second line
// of the screen.
func (v *view) drawStatus(msg string, sw, sh int) {
	statusY := 0
	if sh > 1 {
		statusY = 1
	}
	for i := 0; i < sw; i++ {
		v.scr.SetContent(i, statusY, ' ', nil, v.defaultStyle)
	}

	if msg != "" {
		msgW, _ := calcStringDimensions(msg)
		msgX := (sw - msgW) / 2
		if msgX < 0 {
			msgX = 0
		}
		drawString(v.scr, msgX, statusY, msg, v.currentWordStyle.Bold(true))
	}
}

// helpDimensions returns the size of the help.
func helpDimensions(help []string) (width, height int) {
	height = len(help)
	for _, line := range help {
		if len([]rune(line)) > width {
			width = len([]rune(line))
		}
	}

	return
}

// clearHelpArea erases the help, which is drawn over the rest of the frame.
func (v *view) clearHelpArea(help []string, sw, sh int) {
	width, height := helpDimensions(help)
	if width > sw {
		width = sw
	}
	if height > sh {
		height = sh
	}

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			v.scr.SetContent(x, y, ' ', nil, v.defaultStyle)
		}
	}
}

func (v *view) drawHelp(help []string, sw, sh int) {
	for y, line := range help {
		if y >= sh {
			return
		}

		style := v.defaultStyle
		if y == 0 {
			style = v.currentWordStyle.Bold(true)
		}

		for x, r := range line {
			if x >= sw {
				break
			}
			v.scr.SetContent(x, y, r, nil, style)
		}
	}
}

// cursorShaper sets the shape of the terminal cursor while typing.
type cursorShaper interface {
	typing()  // Uses the cursor shape of typing.
	restore() // Restores the cursor shape.
}

// typingCursor returns the cursor shown on tty while typing: a caret gliding
// between the characters if d asks for it and tty can show it, or else a bar.
func typingCursor(tty terminal, d displaySettings, now func() time.Time) cursorShaper {
	if d.smoothCursor {
		if c, ok := newCaret(tty, d.glide, now); ok {
			return c
		}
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

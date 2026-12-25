package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

// defaultViewOptions are the view options of tt without flags, typed text
// being emboldened so that tests can tell it apart.
var defaultViewOptions = viewOptions{bold: true, highlightCurrent: true, highlightNext: true}

func newTestView(t *testing.T, opts viewOptions) (*view, tcell.SimulationScreen) {
	t.Helper()

	sim := newSimScreen(t)
	sim.SetSize(40, 12)

	return newView(sim, testTheme, opts), sim
}

// typedFrame returns the frame of text drawn at (x, y) after typing typed,
// without skipping words.
func typedFrame(text, typed string, x, y int) frame {
	state := typing.NewState(text)
	for _, r := range typed {
		state.Type(r, false, 0)
	}

	nc, nr := calcStringDimensions(text)
	return frame{text: state.Text(), typed: state.Typed(), idx: state.Cursor(), x: x, y: y, nc: nc, nr: nr, pace: -1}
}

func TestViewDrawsTheText(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)

	f := typedFrame("ab cd ef", "xb ", 2, 3)
	f.attribution = "- me"
	v.draw(f)

	if line := screenLine(sim, 3); line != "  ab cd ef" {
		t.Errorf("text line = %q", line)
	}
	if line := screenLine(sim, 5); line != "      - me" {
		t.Errorf("attribution line = %q, want it aligned with the end of the text", line)
	}

	want := []cellWant{
		{testErrCol, testBg, false}, // Mistyped.
		{testHi, testBg, true},      // Typed.
		{testHi, testBg, true},
		{testHi2, testBg, false}, // Current word.
		{testHi2, testBg, false},
		{testFg, testBg, false},
		{testHi3, testBg, false}, // Next word.
	}
	for i, w := range want {
		if fg, bg, bold := cellColors(sim, 2+i, 3); (cellWant{fg, bg, bold}) != w {
			t.Errorf("char %d: got (%v, %v, bold %t), want %+v", i, fg, bg, bold, w)
		}
	}
	if x, y, visible := sim.GetCursor(); x != 5 || y != 3 || !visible {
		t.Errorf("cursor at (%d, %d, visible %t), want (5, 3)", x, y, visible)
	}
}

// Wide characters take two cells, the cursor and the following characters
// being placed accordingly.
func TestViewDrawsWideCharacters(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)

	v.draw(typedFrame("日本 ab", "日本 ", 0, 0))

	if line := screenLine(sim, 0); line != "日本 ab" {
		t.Errorf("text line = %q", line)
	}
	if fg, _, _ := cellColors(sim, 5, 0); fg != testHi2 {
		t.Errorf("a drawn in %v, want the current word at cell 5", fg)
	}
	if x, _, _ := sim.GetCursor(); x != 5 {
		t.Errorf("cursor at cell %d, want 5", x)
	}
}

func TestViewBlind(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, viewOptions{blind: true})

	v.draw(typedFrame("ab", "x", 0, 0))

	if fg, _, _ := cellColors(sim, 0, 0); fg != testHi {
		t.Errorf("mistake drawn in %v, want the colour of typed text", fg)
	}
}

func TestViewDrawsThePacer(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)

	f := typedFrame("abcdef", "a", 0, 0)
	f.pace = 3
	v.draw(f)

	if got := reversedCells(sim, 0, 0, 6); len(got) != 1 || got[0] != 3 {
		t.Errorf("reversed characters %v, want the pacer at 3", got)
	}
}

func TestViewDrawsTheTimerAndLiveStats(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, viewOptions{showWpm: true, showAccuracy: true})

	f := typedFrame("ab cd ef", "ax", 10, 5)
	f.timed, f.timeLeft = true, 9*time.Second+500*time.Millisecond
	f.stats = &testResult{duration: time.Second, correctChars: 1, correctKeys: 1, wrongKeys: 1}
	v.draw(f)

	screen := simulationScreenText(sim)
	for _, want := range []string{"10", "WPM: 12 ", "Accuracy: 50.00%"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen doesn't show %q:\n%s", want, screen)
		}
	}

	//Live statistics are only shown when requested.
	v, sim = newTestView(t, defaultViewOptions)
	v.draw(f)
	if screen := simulationScreenText(sim); strings.Contains(screen, "WPM") || strings.Contains(screen, "Accuracy") {
		t.Errorf("live statistics shown without being requested:\n%s", screen)
	}
}

func TestViewDrawsTheStatusAndHelp(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)

	f := typedFrame("ab", "", 19, 8)
	f.status = "Theme: nord"
	f.help = newKeymap("linux").help()
	v.draw(f)

	if line := screenLine(sim, 1); line != strings.Repeat(" ", 14)+"Theme: nord" {
		t.Errorf("status line = %q, want the status centered", line)
	}

	//The help is drawn over the rest.
	f.showHelp = true
	v.draw(f)
	if line := screenLine(sim, 7); line != "C-n - next theme" {
		t.Errorf("help line = %q", line)
	}

	//The help is erased once hidden.
	f.showHelp = false
	v.draw(f)
	if strings.Contains(simulationScreenText(sim), "next theme") {
		t.Errorf("help still shown:\n%s", simulationScreenText(sim))
	}
}

func TestViewSetTheme(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)

	v.setTheme(theme{tcell.ColorAqua, tcell.ColorNavy, tcell.ColorLime, tcell.ColorPurple, tcell.ColorOlive, tcell.ColorMaroon, tcell.ColorNavy})
	v.draw(typedFrame("ab", "x", 0, 0))

	if fg, bg, _ := cellColors(sim, 0, 0); fg != tcell.ColorMaroon || bg != tcell.ColorNavy {
		t.Errorf("mistake drawn in (%v, %v), want the colours of the new theme", fg, bg)
	}
}

// With a caret the cursor of the terminal is hidden, and the caret follows the
// text, its colour and the size of the cells.
func TestViewDrawsTheCaret(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)
	tty := &ttyBuffer{cellW: 16, cellH: 32}
	clock := newFakeClock()
	v.caret, _ = newCaret(tty, defaultGlide, clock.now)

	// draw draws a frame and returns the images created and removed for it.
	draw := func(f frame) (created, removed int) {
		before := len(tty.String())
		v.draw(f)
		v.caret.draw()
		got := tty.String()[before:]

		return strings.Count(got, "\033_Ga=t,"), strings.Count(got, "\033_Ga=d,")
	}

	if created, removed := draw(typedFrame("ab cd", "a", 2, 3)); created != 1 || removed != 0 {
		t.Errorf("first frame: %d images created and %d removed, want 1 and 0", created, removed)
	}
	if _, _, visible := sim.GetCursor(); visible {
		t.Error("the cursor of the terminal is visible along with the caret")
	}
	if got, want := caretPixels(tty, 16), []caretAt{{3, 3*16 - 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("caret at %v, want %v", got, want)
	}

	if created, removed := draw(typedFrame("ab cd", "ab", 2, 3)); created != 0 || removed != 0 {
		t.Errorf("next frame: %d images created and %d removed, want the same image", created, removed)
	}

	th := testTheme
	th.hicol3 = tcell.ColorNavy
	v.setTheme(th)
	if created, removed := draw(typedFrame("ab cd", "ab", 2, 3)); created != 1 || removed != 1 {
		t.Errorf("another theme: %d images created and %d removed, want it replaced", created, removed)
	}

	tty.cellW = 20
	if created, removed := draw(typedFrame("ab cd", "ab", 2, 3)); created != 1 || removed != 1 {
		t.Errorf("another font size: %d images created and %d removed, want it replaced", created, removed)
	}

	v.sync()
	if created, _ := draw(typedFrame("ab cd", "ab", 2, 3)); created != 1 {
		t.Errorf("after a sync: %d images created, want 1", created)
	}

	if created, removed := draw(typedFrame("ab cd", "ab", 2, 50)); created != 0 || removed != 1 {
		t.Errorf("out of the screen: %d images created and %d removed, want it removed", created, removed)
	}
}

func TestTTYCursor(t *testing.T) {
	t.Parallel()

	var tty bytes.Buffer
	c := ttyCursor{&tty}

	c.typing()
	c.restore()

	if got, want := tty.String(), "\033[5 q\033[2 q"; got != want {
		t.Errorf("the terminal got %q, want a bar cursor then a block cursor", got)
	}
}

// While scrolling the line above fades out and the last one fades in, the
// others being drawn as usual. Nothing is left of the previous lines.
func TestViewFadesTheLinesScrolled(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)
	th := testTheme
	th.fgcol, th.hicol, th.bgcol = tcell.NewHexColor(0xc8c8c8), tcell.NewHexColor(0x646464), tcell.ColorDefault
	th.fadecol = tcell.NewHexColor(0x000000)
	v.setTheme(th)

	before := typedFrame("a longer line \nab \ncd \nef", "", 2, 5)
	v.draw(before)

	f := typedFrame("ab \ncd \nef \ngh", "ab ", 2, 5)
	f.nc = before.nc //The width of the whole text.
	f.above, f.aboveTyped, f.scroll, f.top = []rune("yz "), []rune("yz "), 0.75, 1
	v.draw(f)

	for y, want := range map[int]string{4: "  yz", 5: "  ab", 6: "  cd", 7: "  ef", 8: "  gh"} {
		if got := screenLine(sim, y); got != want {
			t.Errorf("line %d = %q, want %q", y, got, want)
		}
	}
	for y, want := range map[int]tcell.Color{
		4: tcell.NewHexColor(0x4b4b4b), // A quarter faded.
		5: th.hicol,
		8: tcell.NewHexColor(0x323232), // Three quarters faded.
	} {
		if fg, bg, _ := cellColors(sim, 2, y); fg != want || bg != tcell.ColorDefault {
			t.Errorf("line %d drawn in (%x, %v), want %x on a transparent background", y, fg.Hex(), bg, want.Hex())
		}
	}

	f.scroll = 0
	v.draw(f)
	if got := screenLine(sim, 4); got != "" {
		t.Errorf("line above = %q once scrolled, want it erased", got)
	}
	if fg, _, _ := cellColors(sim, 2, 8); fg != th.fgcol {
		t.Errorf("last line drawn in %x once scrolled, want %x", fg.Hex(), th.fgcol.Hex())
	}
}

// Without a colour to fade into the lines scroll at once.
func TestViewDoesNotFadeIntoAnUnknownColor(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)
	v.setTheme(terminalTheme)

	f := typedFrame("ab", "", 2, 5)
	f.above, f.aboveTyped, f.scroll = []rune("yz"), []rune("yz"), 0.5
	v.draw(f)

	if got := screenLine(sim, 4); got != "" {
		t.Errorf("line above = %q, want none", got)
	}
}

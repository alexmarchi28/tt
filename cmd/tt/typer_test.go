package main

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/textgen"
	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

// readScreen gives fn access to the cells last shown on the screen. The
// simulation screen hands out its internal buffer, so reads are serialised
// with the typer drawing from another goroutine using the screen's own lock.
func readScreen(sim tcell.SimulationScreen, fn func(cells []tcell.SimCell, width, height int)) {
	cells, width, height := sim.GetContents()

	if l, ok := sim.(sync.Locker); ok {
		l.Lock()
		defer l.Unlock()
	}

	fn(cells, width, height)
}

func simulationScreenText(sim tcell.SimulationScreen) string {
	var b strings.Builder

	readScreen(sim, func(cells []tcell.SimCell, width, height int) {
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				cell := cells[y*width+x]
				if len(cell.Runes) == 0 {
					b.WriteRune(' ')
				} else {
					b.WriteRune(cell.Runes[0])
					x += cellWidth(cell.Runes[0]) - 1 //A wide character spans the following cells.
				}
			}
			b.WriteRune('\n')
		}
	})

	return b.String()
}

// poll tells whether cond becomes true within testWait. It is the only wait
// of the tests not tied to an event: the simulation screen tells nobody when
// it changes.
func poll(cond func() bool) bool {
	deadline := time.Now().Add(testWait)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}

	return true
}

func waitForScreenText(t *testing.T, sim tcell.SimulationScreen, needle string, want bool) {
	t.Helper()

	if poll(func() bool { return strings.Contains(simulationScreenText(sim), needle) == want }) {
		return
	}

	t.Fatalf("screen contains %q = %t, want %t\n%s", needle, !want, want, simulationScreenText(sim))
}

func TestQuestionMarkTogglesKeyboardHelp(t *testing.T) {
	t.Parallel()

	typer, sim := newTestTyper(t)
	done := make(chan outcome, 1)
	go func() {
		o, _ := typer.start("alpha beta", -1, false, "")
		done <- o
	}()

	sim.InjectKey(tcell.KeyRune, '?', tcell.ModNone)
	waitForScreenText(t, sim, "Help", true)
	waitForScreenText(t, sim, "C-n - next theme", true)

	sim.InjectKey(tcell.KeyRune, '?', tcell.ModNone)
	waitForScreenText(t, sim, "Help", false)

	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	select {
	case o := <-done:
		if o != outcomeRestart {
			t.Fatalf("outcome = %d, want %d", o, outcomeRestart)
		}
	case <-time.After(time.Second):
		t.Fatal("typer did not exit after escape")
	}
}

var (
	testFg     = tcell.ColorWhite
	testBg     = tcell.ColorBlack
	testHi     = tcell.ColorGreen
	testHi2    = tcell.ColorBlue
	testHi3    = tcell.ColorYellow
	testErrCol = tcell.ColorRed

	testTheme = theme{testFg, testBg, testHi, testHi2, testHi3, testErrCol, testBg}
)

// newTestTyper returns a typer with the given options on a simulation screen,
// drawing with the default view options.
func newTestTyper(t *testing.T, opts ...typerOption) (*typer, tcell.SimulationScreen) {
	t.Helper()

	return newTestTyperWithView(t, defaultViewOptions, opts...)
}

// newTestTyperWithView returns a typer with the given options on a
// simulation screen, drawing with the given view options. It uses the keys of
// linux, whatever the system running the tests.
func newTestTyperWithView(t *testing.T, vo viewOptions, opts ...typerOption) (*typer, tcell.SimulationScreen) {
	t.Helper()

	sim := newSimScreen(t)
	ty := newTyper(sim, newView(sim, testTheme, vo), append([]typerOption{withKeymap(newKeymap("linux"))}, opts...)...)

	return ty, sim
}

// typed is what the typer returns for a test.
type typed struct {
	outcome outcome
	testResult
}

// startTyper runs a test in the background; the outcome is delivered on the
// returned channel once the typer returns.
func startTyper(ty *typer, segments []textgen.Segment, timeout time.Duration) <-chan typed {
	done := make(chan typed, 1)
	go func() {
		o, res := ty.Start(segments, timeout)
		done <- typed{o, res}
	}()

	return done
}

// keys builds a sequence of key events. Strings are typed rune by rune,
// tcell.Keys are pressed without modifiers and tcell.Events are sent as is.
func keys(items ...interface{}) []tcell.Event {
	var events []tcell.Event

	for _, item := range items {
		switch v := item.(type) {
		case string:
			for _, r := range v {
				events = append(events, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
			}
		case tcell.Key:
			events = append(events, tcell.NewEventKey(v, 0, tcell.ModNone))
		case tcell.Event:
			events = append(events, v)
		default:
			panic(fmt.Sprintf("unsupported key %T", item))
		}
	}

	return events
}

func sendKeys(t *testing.T, sim tcell.SimulationScreen, items ...interface{}) {
	t.Helper()

	for _, ev := range keys(items...) {
		if !poll(func() bool { return sim.PostEvent(ev) == nil }) {
			t.Fatal("event queue is full")
		}
	}
}

func waitOutcome(t *testing.T, done <-chan typed) typed {
	t.Helper()

	select {
	case o := <-done:
		return o
	case <-time.After(testWait):
		t.Fatal("typer did not return")
	}

	return typed{}
}

// typeText runs a single segment test with the given keys and returns its
// outcome.
func typeText(t *testing.T, ty *typer, sim tcell.SimulationScreen, text string, items ...interface{}) typed {
	t.Helper()

	done := startTyper(ty, []textgen.Segment{{Text: text}}, -1)
	sendKeys(t, sim, items...)
	return waitOutcome(t, done)
}

func assertOutcome(t *testing.T, got typed, o outcome, correctChars, correctKeys, wrongKeys int, mistakes []typing.Mistake) {
	t.Helper()

	if got.outcome != o {
		t.Errorf("outcome = %d, want %d", got.outcome, o)
	}
	if got.correctChars != correctChars {
		t.Errorf("correct characters = %d, want %d", got.correctChars, correctChars)
	}
	if got.correctKeys != correctKeys {
		t.Errorf("correct keystrokes = %d, want %d", got.correctKeys, correctKeys)
	}
	if got.wrongKeys != wrongKeys {
		t.Errorf("wrong keystrokes = %d, want %d", got.wrongKeys, wrongKeys)
	}
	if !reflect.DeepEqual(got.mistakes, mistakes) {
		t.Errorf("mistakes = %v, want %v", got.mistakes, mistakes)
	}
}

func TestTyperCorrectText(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "alpha beta", "alpha beta")

	// With word skipping enabled spaces are not counted as keystrokes.
	assertOutcome(t, got, outcomeComplete, 10, 9, 0, nil)
	if got.duration <= 0 {
		t.Errorf("duration = %v, want > 0", got.duration)
	}
}

func TestTyperTypo(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "alpha beta", "alpxa beta")
	assertOutcome(t, got, outcomeComplete, 9, 8, 1, []typing.Mistake{{Word: "alpha", Typed: "alpxa"}})
}

func TestTyperBackspace(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "alpha beta", "alpx", tcell.KeyBackspace2, "ha beta")
	assertOutcome(t, got, outcomeComplete, 10, 9, 1, nil)

	got = typeText(t, ty, sim, "ab", tcell.KeyBackspace2, "ab")
	assertOutcome(t, got, outcomeComplete, 2, 2, 0, nil)
}

func TestTyperBackspaceAcrossLineBreak(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "ab \ncd", "ab ", tcell.KeyBackspace2, " cd")
	assertOutcome(t, got, outcomeComplete, 5, 4, 0, nil)
}

func TestTyperDisableBackspace(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t, withRules(typingRules{noBackspace: true}))

	got := typeText(t, ty, sim, "ab cd", "x", tcell.KeyBackspace2, "b c", tcell.KeyCtrlW, "d")
	assertOutcome(t, got, outcomeComplete, 4, 3, 1, []typing.Mistake{{Word: "ab", Typed: "xb"}})
}

func TestTyperDeleteWord(t *testing.T) {
	t.Parallel()

	deleteWordKeys := map[string]tcell.Event{
		"C-w":           tcell.NewEventKey(tcell.KeyCtrlW, 0, tcell.ModCtrl),
		"C-backspace":   tcell.NewEventKey(tcell.KeyBackspace, 0, tcell.ModNone),
		"C-backspace2":  tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModCtrl),
		"Alt-backspace": tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModAlt),
	}

	for name, deleteWord := range deleteWordKeys {
		t.Run(name, func(t *testing.T) {
			ty, sim := newTestTyper(t)

			// Inside a word the word itself is deleted.
			got := typeText(t, ty, sim, "alpha beta", "alpha bx", deleteWord, "beta")
			assertOutcome(t, got, outcomeComplete, 10, 10, 1, nil)

			// At the start of a word the previous one is deleted.
			got = typeText(t, ty, sim, "alpha beta", "alpxa ", deleteWord, "alpha beta")
			assertOutcome(t, got, outcomeComplete, 10, 13, 1, nil)

			// Nothing to delete at the start of the text.
			got = typeText(t, ty, sim, "ab", deleteWord, "ab")
			assertOutcome(t, got, outcomeComplete, 2, 2, 0, nil)
		})
	}
}

func TestTyperSpaceSkipsWord(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "alpha beta gamma", "al beta gamma")
	assertOutcome(t, got, outcomeComplete, 13, 11, 0, []typing.Mistake{{Word: "alpha", Typed: "al___"}})
}

func TestTyperSpaceAtWordStartIsIgnored(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "alpha beta", "alpha  beta")
	assertOutcome(t, got, outcomeComplete, 10, 9, 0, nil)
}

func TestTyperNoSkip(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t, withRules(typingRules{noSkip: true}))

	got := typeText(t, ty, sim, "ab cd", "a  cd")
	assertOutcome(t, got, outcomeComplete, 4, 4, 1, []typing.Mistake{{Word: "ab", Typed: "a "}})
}

func TestTyperSkipsLineBreaks(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "ab\ncd", "abcd")
	assertOutcome(t, got, outcomeComplete, 4, 4, 0, nil)

	got = typeText(t, ty, sim, "ab \ncd", "ab cd")
	assertOutcome(t, got, outcomeComplete, 5, 4, 0, nil)
}

func TestTyperQuestionMarkInText(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "why? because", "why? because")
	assertOutcome(t, got, outcomeComplete, 12, 11, 0, nil)
}

func TestTyperControlKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ev   tcell.Event
		want outcome
	}{
		{"escape", tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone), outcomeRestart},
		{"ctrl-c", tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl), outcomeQuit},
		{"right", tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone), outcomeNext},
		{"left", tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone), outcomePrevious},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ty, sim := newTestTyper(t)

			got := typeText(t, ty, sim, "alpha beta", "al", tc.ev)
			if got.outcome != tc.want {
				t.Errorf("outcome = %d, want %d", got.outcome, tc.want)
			}
		})
	}
}

// resizeScreen changes the size of the screen and notifies the typer.
func resizeScreen(t *testing.T, sim tcell.SimulationScreen, width, height int) {
	t.Helper()

	sim.SetSize(width, height)
	sendKeys(t, sim, tcell.NewEventResize(width, height))
}

// wrapAtScreenWidth wraps the text at the width of the screen.
func wrapAtScreenWidth(text string, sw int) string {
	return reflow(text, sw)
}

func TestTyperResizeKeepsProgress(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withWrap(wrapAtScreenWidth), withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "alpha beta gamma delta"}}, -1)
	x, y := textOrigin(t, sim, "alpha beta gamma delta")

	sendKeys(t, sim, "alpha bx")
	waitForColors(t, sim, x, y, map[int]cellWant{7: {testErrCol, testBg, false}})
	clock.advance(30 * time.Second)

	resizeScreen(t, sim, 12, 25)
	waitForScreenText(t, sim, "beta gamma", false)
	waitForScreenText(t, sim, "gamma delta", true)

	clock.advance(30 * time.Second)
	sendKeys(t, sim, "ta gamma delta")

	got := waitOutcome(t, done)
	assertOutcome(t, got, outcomeComplete, 21, 18, 1, []typing.Mistake{{Word: "beta", Typed: "bxta"}})
	if got.duration != time.Minute || len(got.keystrokes) != 22 {
		t.Errorf("duration %v, %d keystrokes, want 1m and 22", got.duration, len(got.keystrokes))
	}
}

func TestTyperResizeWithoutWrap(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	done := startTyper(ty, []textgen.Segment{{Text: "alpha beta"}}, -1)
	sendKeys(t, sim, "alpha")
	resizeScreen(t, sim, 40, 10)
	waitForScreenText(t, sim, "alpha beta", true)
	sendKeys(t, sim, " beta")

	assertOutcome(t, waitOutcome(t, done), outcomeComplete, 10, 9, 0, nil)
}

func TestTyperWrapsEachSegmentAtTheCurrentWidth(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t, withWrap(wrapAtScreenWidth))

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}, {Text: "alpha beta gamma delta"}}, -1)
	waitForScreenText(t, sim, "ab", true)
	resizeScreen(t, sim, 12, 25)
	sendKeys(t, sim, "ab")
	waitForScreenText(t, sim, "gamma delta", true)
	waitForScreenText(t, sim, "beta gamma", false)
	sendKeys(t, sim, "alpha beta gamma delta")

	assertOutcome(t, waitOutcome(t, done), outcomeComplete, 24, 21, 0, nil)
}

func TestTyperMultipleSegments(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd"}, {Text: "ef"}}, -1)
	sendKeys(t, sim, "ab cx", "ef")
	got := waitOutcome(t, done)

	if got.outcome != outcomeComplete || got.correctChars != 6 || !reflect.DeepEqual(got.mistakes, []typing.Mistake{{Word: "cd", Typed: "cx"}}) {
		t.Errorf("got %+v, want outcome %d, 6 correct characters and mistakes [{cd cx}]", got, outcomeComplete)
	}

	done = startTyper(ty, []textgen.Segment{{Text: "ab"}, {Text: "cd"}}, -1)
	sendKeys(t, sim, "ab", "c", tcell.KeyEscape)
	if got := waitOutcome(t, done); got.outcome != outcomeRestart {
		t.Errorf("outcome = %d, want %d", got.outcome, outcomeRestart)
	}
}

func TestTyperTimeout(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "alpha beta"}}, 10*time.Second)
	x, y := textOrigin(t, sim, "alpha beta")

	sendKeys(t, sim, "alx")
	waitForColors(t, sim, x, y, map[int]cellWant{2: {testErrCol, testBg, false}})
	clock.advance(10 * time.Second)

	got := waitOutcome(t, done)
	assertOutcome(t, got, outcomeComplete, 2, 2, 1, []typing.Mistake{{Word: "alp", Typed: "alx"}})
	if got.duration != 10*time.Second {
		t.Errorf("duration = %v, want the time limit", got.duration)
	}
}

func TestTyperTimeoutIgnoresLateKeys(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "abcd"}}, 10*time.Second)
	x, y := textOrigin(t, sim, "abcd")

	sendKeys(t, sim, "a")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})

	// Keys pressed after the time limit, before the screen is next updated,
	// come too late to count.
	clock.advance(11 * time.Second)
	sendKeys(t, sim, "bcd")

	got := waitOutcome(t, done)
	assertOutcome(t, got, outcomeComplete, 1, 1, 0, nil)
	if got.duration != 10*time.Second {
		t.Errorf("duration = %v, want the time limit", got.duration)
	}
}

func TestTyperTimeoutSpansSegments(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withFakeClock(clock))

	// The time spent on the first segment is subtracted from the time
	// available for the second one.
	done := startTyper(ty, []textgen.Segment{{Text: "ab"}, {Text: "cd ef"}}, 10*time.Second)
	x, y := textOrigin(t, sim, "ab")

	sendKeys(t, sim, "a")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})
	clock.advance(7 * time.Second)
	sendKeys(t, sim, "b")

	// Later segments start right away, not at their first key press.
	x, y = textOrigin(t, sim, "cd ef")
	clock.advance(time.Second)
	sendKeys(t, sim, "c")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})
	clock.advance(2 * time.Second)

	got := waitOutcome(t, done)
	if got.outcome != outcomeComplete || got.correctChars != 3 || got.duration != 10*time.Second {
		t.Errorf("got %+v, want the test to end after 10s with 3 characters", got)
	}
}

func TestTyperTimerStartsOnFirstKey(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	var frames frameCounter
	ty, sim := newTestTyper(t, withFakeClock(clock), frames.option())

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}}, 2*time.Second)
	textOrigin(t, sim, "ab")

	// Time passing before the first key doesn't count.
	clock.advance(5 * time.Second)
	frames.waitFreshFrame(t, sim)
	sendKeys(t, sim, "ab")

	got := waitOutcome(t, done)
	assertOutcome(t, got, outcomeComplete, 2, 2, 0, nil)
	if got.duration != 0 {
		t.Errorf("duration = %v, want 0 as the clock didn't move while typing", got.duration)
	}
}

// textOrigin returns the screen position of the first character of text.
func textOrigin(t *testing.T, sim tcell.SimulationScreen, text string) (int, int) {
	t.Helper()

	var x, y int
	waitFor(t, sim, func() bool {
		for row, line := range strings.Split(simulationScreenText(sim), "\n") {
			if i := strings.Index(line, text); i != -1 {
				x, y = len([]rune(line[:i])), row
				return true
			}
		}
		return false
	})

	return x, y
}

func waitFor(t *testing.T, sim tcell.SimulationScreen, cond func() bool) {
	t.Helper()

	if !poll(cond) {
		t.Fatalf("condition not met, screen:\n%s", simulationScreenText(sim))
	}
}

func cellColors(sim tcell.SimulationScreen, x, y int) (fg, bg tcell.Color, bold bool) {
	readScreen(sim, func(cells []tcell.SimCell, width, _ int) {
		var attr tcell.AttrMask
		fg, bg, attr = cells[y*width+x].Style.Decompose()
		bold = attr&tcell.AttrBold != 0
	})

	return
}

type cellWant struct {
	fg, bg tcell.Color
	bold   bool
}

// waitForColors waits until the characters of the text drawn at (x, y) have
// the wanted colours, keyed by their offset.
func waitForColors(t *testing.T, sim tcell.SimulationScreen, x, y int, want map[int]cellWant) {
	t.Helper()

	var diff []string
	met := poll(func() bool {
		diff = nil
		for i := 0; i < 20; i++ {
			w, ok := want[i]
			if !ok {
				continue
			}

			fg, bg, bold := cellColors(sim, x+i, y)
			if fg != w.fg || bg != w.bg || bold != w.bold {
				diff = append(diff, fmt.Sprintf("char %d: got (%v, %v, bold %t), want (%v, %v, bold %t)", i, fg, bg, bold, w.fg, w.bg, w.bold))
			}
		}

		return len(diff) == 0
	})
	if !met {
		t.Fatal(strings.Join(diff, "\n"))
	}
}

func TestTyperColors(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t, withRules(typingRules{noSkip: true}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd ef"}}, -1)
	x, y := textOrigin(t, sim, "ab cd ef")

	def := cellWant{testFg, testBg, false}
	current := cellWant{testHi2, testBg, false}
	next := cellWant{testHi3, testBg, false}
	correct := cellWant{testHi, testBg, true}
	incorrect := cellWant{testErrCol, testBg, false}
	incorrectSpace := cellWant{testFg, testErrCol, false}

	waitForColors(t, sim, x, y, map[int]cellWant{
		0: current, 1: current, 2: def, 3: next, 4: next, 5: def, 6: def, 7: def,
	})

	sendKeys(t, sim, "x")
	waitForColors(t, sim, x, y, map[int]cellWant{
		0: incorrect, 1: current, 2: def, 3: next, 4: next, 5: def, 6: def, 7: def,
	})
	if cx, cy, visible := sim.GetCursor(); cx != x+1 || cy != y || !visible {
		t.Errorf("cursor at (%d, %d, visible %t), want (%d, %d, true)", cx, cy, visible, x+1, y)
	}

	sendKeys(t, sim, "bx")
	waitForColors(t, sim, x, y, map[int]cellWant{
		0: incorrect, 1: correct, 2: incorrectSpace, 3: current, 4: current, 5: def, 6: next, 7: next,
	})

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperHighlightModes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                            string
		highlightCurrent, highlightNext bool
		current, next                   tcell.Color
	}{
		{"both", true, true, testHi2, testHi3},
		{"highlight1", true, false, testHi3, testFg},
		{"highlight2", false, true, testFg, testHi3},
		{"nohighlight", false, false, testFg, testFg},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ty, sim := newTestTyperWithView(t, viewOptions{bold: true, highlightCurrent: tc.highlightCurrent, highlightNext: tc.highlightNext})

			done := startTyper(ty, []textgen.Segment{{Text: "ab cd ef"}}, -1)
			x, y := textOrigin(t, sim, "ab cd ef")

			waitForColors(t, sim, x, y, map[int]cellWant{
				0: {tc.current, testBg, false},
				3: {tc.next, testBg, false},
				6: {testFg, testBg, false},
			})

			sendKeys(t, sim, tcell.KeyEscape)
			waitOutcome(t, done)
		})
	}
}

func TestTyperSetThemeWhileTyping(t *testing.T) {
	t.Parallel()

	var ty *typer
	ty, sim := newTestTyper(t, withThemeCycler(func(direction int) (string, error) {
		ty.view.setTheme(theme{tcell.ColorAqua, tcell.ColorNavy, tcell.ColorLime, tcell.ColorPurple, tcell.ColorOlive, tcell.ColorMaroon, tcell.ColorNavy})
		return "custom", nil
	}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd"}}, -1)
	x, y := textOrigin(t, sim, "ab cd")

	sendKeys(t, sim, "x", tcell.KeyCtrlN)
	waitForColors(t, sim, x, y, map[int]cellWant{
		0: {tcell.ColorMaroon, tcell.ColorNavy, false},
		1: {tcell.ColorPurple, tcell.ColorNavy, false},
		3: {tcell.ColorOlive, tcell.ColorNavy, false},
	})

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperCycleTheme(t *testing.T) {
	t.Parallel()

	directions := make(chan int, 10)
	ty, sim := newTestTyper(t, withThemeCycler(func(direction int) (string, error) {
		directions <- direction
		if direction > 0 {
			return "nord", nil
		}
		return "", fmt.Errorf("no valid themes available")
	}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}}, -1)

	sendKeys(t, sim, tcell.KeyCtrlN)
	waitForScreenText(t, sim, "Theme: nord", true)

	sendKeys(t, sim, tcell.KeyCtrlP)
	waitForScreenText(t, sim, "no valid themes available", true)

	sendKeys(t, sim, "ab")
	assertOutcome(t, waitOutcome(t, done), outcomeComplete, 2, 2, 0, nil)

	close(directions)
	var got []int
	for d := range directions {
		got = append(got, d)
	}
	if !reflect.DeepEqual(got, []int{1, -1}) {
		t.Errorf("CycleTheme called with %v, want [1 -1]", got)
	}
}

func TestTyperShowsAttribution(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	done := startTyper(ty, []textgen.Segment{{Text: "some quote text", Attribution: "- Someone"}}, -1)
	waitForScreenText(t, sim, "- Someone", true)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperShowsLiveStats(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyperWithView(t, viewOptions{bold: true, highlightCurrent: true, highlightNext: true, showWpm: true, showAccuracy: true}, withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd ef"}}, -1)
	x, y := textOrigin(t, sim, "ab cd ef")
	if strings.Contains(simulationScreenText(sim), "WPM:") {
		t.Error("WPM shown before the test started")
	}

	// One correct character in a second is 60 cpm, 12 wpm.
	sendKeys(t, sim, "ax")
	waitForColors(t, sim, x, y, map[int]cellWant{1: {testErrCol, testBg, false}})
	clock.advance(time.Second)
	waitForScreenText(t, sim, "Accuracy: 50.00%", true)
	waitForScreenText(t, sim, "WPM: 12 ", true)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)

	done = startTyper(ty, []textgen.Segment{{Text: "ab cd ef"}}, -1)
	sendKeys(t, sim, "ab")
	waitForColors(t, sim, x, y, map[int]cellWant{1: {testHi, testBg, true}})
	clock.advance(time.Second)
	waitForScreenText(t, sim, "Accuracy: 100%", true)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperCountsKeystrokesOfAllSegments(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}, {Text: "cd"}}, -1)
	sendKeys(t, sim, "xb", "cd")

	assertOutcome(t, waitOutcome(t, done), outcomeComplete, 3, 3, 1, []typing.Mistake{{Word: "ab", Typed: "xb"}})
}

func TestCalcAccuracy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		correct, errors int
		want            float64
	}{
		{10, 0, 100},
		{3, 1, 75},
		{0, 4, 0},
		{0, 0, 0},
	}

	for _, tc := range tests {
		if got := calcAccuracy(tc.correct, tc.errors); got != tc.want {
			t.Errorf("calcAccuracy(%d, %d) = %v, want %v", tc.correct, tc.errors, got, tc.want)
		}
	}
}

func TestTyperLiveAccuracyWithoutKeystrokes(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyperWithView(t, viewOptions{bold: true, highlightCurrent: true, highlightNext: true, showAccuracy: true})

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd"}}, -1)
	sendKeys(t, sim, " ")
	waitForScreenText(t, sim, "Accuracy: 0.00%", true)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperSpaceAtLineStartIsIgnored(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	got := typeText(t, ty, sim, "ab \ncd", "ab  cd")
	assertOutcome(t, got, outcomeComplete, 5, 4, 0, nil)

	got = typeText(t, ty, sim, "ab\ncd", "ab cd")
	assertOutcome(t, got, outcomeComplete, 4, 4, 0, nil)
}

func TestTyperTypingQuestionMarkDoesNotToggleHelp(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	done := startTyper(ty, []textgen.Segment{{Text: "why? because"}}, -1)
	x, y := textOrigin(t, sim, "why? because")

	sendKeys(t, sim, "why?")
	waitForColors(t, sim, x, y, map[int]cellWant{3: {testHi, testBg, true}})
	if strings.Contains(simulationScreenText(sim), "C-n - next theme") {
		t.Error("typing a '?' that is part of the text toggled the help")
	}

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTestResultStats(t *testing.T) {
	t.Parallel()

	tests := []struct {
		r        testResult
		cpm, wpm int
		accuracy float64
	}{
		{testResult{duration: time.Minute, correctChars: 250, correctKeys: 250}, 250, 50, 100},
		{testResult{duration: 30 * time.Second, correctChars: 251, correctKeys: 3, wrongKeys: 1}, 502, 100, 75},
		{testResult{duration: 90 * time.Second, correctChars: 14}, 9, 1, 0},
	}

	for _, tc := range tests {
		if cpm, wpm, accuracy := tc.r.cpm(), tc.r.wpm(), tc.r.accuracy(); cpm != tc.cpm || wpm != tc.wpm || accuracy != tc.accuracy {
			t.Errorf("%+v: cpm %d, wpm %d, accuracy %v, want %d, %d, %v", tc.r, cpm, wpm, accuracy, tc.cpm, tc.wpm, tc.accuracy)
		}
	}
}

func TestTyperCursorShape(t *testing.T) {
	t.Parallel()

	var tty bytes.Buffer
	ty, sim := newTestTyper(t, withCursor(ttyCursor{&tty}))

	typeText(t, ty, sim, "ab", "ab")

	// The cursor has the shape of typing while typing only.
	if want := "\033[5 q\033[2 q"; tty.String() != want {
		t.Errorf("the terminal got %q, want %q", tty.String(), want)
	}
}

// The caret glides to the next character without any other key or tick.
func TestTyperGlidesTheCaret(t *testing.T) {
	t.Parallel()

	tty := &ttyBuffer{cellW: 16, cellH: 32}
	clock := newFakeClock()
	c, _ := newCaret(tty, defaultGlide, clock.now)
	glides := make(chan struct{}, 1)
	ty, sim := newTestTyper(t, withClock(clock.now), withTick(time.Hour), withCursor(c), withFrameHook(func(f frame) {
		if f.idx == 1 {
			glides <- struct{}{}
		}
	}))
	ty.view.caret = c

	done := startTyper(ty, []textgen.Segment{{Text: "abc"}}, -1)
	x, y := textOrigin(t, sim, "abc")

	waitForCaret := func(want caretAt) {
		t.Helper()

		last := func() (at caretAt) {
			if all := caretPixels(tty, 16); len(all) > 0 {
				at = all[len(all)-1]
			}
			return at
		}
		if !poll(func() bool { return last() == want }) {
			t.Fatalf("caret at %v, want %v", last(), want)
		}
	}

	waitForCaret(caretAt{y, x*16 - 1})
	sendKeys(t, sim, "a")
	<-glides
	clock.advance(defaultGlide / 2)
	waitForCaret(caretAt{y, x*16 - 1 + 12}) //It slows down on arrival.
	clock.advance(defaultGlide / 2)
	waitForCaret(caretAt{y, x*16 - 1 + 16})

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
	if !strings.HasSuffix(tty.String(), "\033_Ga=d,d=I,i=7711,q=2\033\\") {
		t.Error("the caret is left on the screen once the test ends")
	}
}

func TestTyperTab(t *testing.T) {
	t.Parallel()

	for _, skip := range []bool{true, false} {
		ty, sim := newTestTyper(t, withRules(typingRules{noSkip: !skip}))

		got := typeText(t, ty, sim, "if x {\n\treturn\n}", "if x {", tcell.KeyTab, "return}")
		if got.outcome != outcomeComplete || got.mistakes != nil || got.wrongKeys != 0 {
			t.Errorf("with SkipWord %t got %+v, want a completed test without mistakes", skip, got)
		}
	}
}

func TestTyperDrawsTabs(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t, withRules(typingRules{noSkip: true}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab\n\tcd"}}, -1)
	x, y := textOrigin(t, sim, "ab")

	// A tab takes tabWidth cells, the text is centered accordingly.
	if line := screenLine(sim, y+1); line != strings.Repeat(" ", x+tabWidth)+"cd" {
		t.Errorf("indented line = %q, want cd after a %d cells tab", line, tabWidth)
	}

	sendKeys(t, sim, "ab")
	waitFor(t, sim, func() bool {
		cx, cy, _ := sim.GetCursor()
		return cx == x && cy == y+1
	})

	// A wrongly typed tab is highlighted like a wrong space.
	sendKeys(t, sim, " ")
	want := map[int]cellWant{}
	for i := 0; i < tabWidth; i++ {
		want[i] = cellWant{testFg, testErrCol, false}
	}
	waitForColors(t, sim, x, y+1, want)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperBlind(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyperWithView(t, viewOptions{bold: true, highlightCurrent: true, highlightNext: true, blind: true}, withRules(typingRules{noSkip: true}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd ef"}}, -1)
	x, y := textOrigin(t, sim, "ab cd ef")

	// Mistakes look like correctly typed characters.
	correct := cellWant{testHi, testBg, true}
	sendKeys(t, sim, "xbx")
	waitForColors(t, sim, x, y, map[int]cellWant{
		0: correct, 1: correct, 2: correct,
		3: {testHi2, testBg, false},
	})

	// But they still count.
	sendKeys(t, sim, "cd ef")
	got := waitOutcome(t, done)
	assertOutcome(t, got, outcomeComplete, 6, 6, 2, []typing.Mistake{{Word: "ab", Typed: "xb"}})
}

// fakeClock is a clock which only moves when told to.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)}
}

// withFakeClock makes a typer use clock and update the screen often.
func withFakeClock(clock *fakeClock) typerOption {
	return func(t *typer) {
		withClock(clock.now)(t)
		withTick(10 * time.Millisecond)(t)
	}
}

func TestTyperMeasuresTimeWithItsClock(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "abcde"}}, -1)
	x, y := textOrigin(t, sim, "abcde")

	// The time starts with the first key.
	sendKeys(t, sim, "a")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})
	clock.advance(time.Minute)
	sendKeys(t, sim, "bcde")

	got := waitOutcome(t, done)
	if got.duration != time.Minute || got.cpm() != 5 || got.wpm() != 1 {
		t.Errorf("duration %v, cpm %d, wpm %d, want 1m, 5 and 1", got.duration, got.cpm(), got.wpm())
	}
}

// reversedCells returns the offsets of the reversed characters of the text
// drawn at (x, y).
func reversedCells(sim tcell.SimulationScreen, x, y, n int) []int {
	var reversed []int

	readScreen(sim, func(cells []tcell.SimCell, width, _ int) {
		for i := 0; i < n; i++ {
			if _, _, attr := cells[y*width+x+i].Style.Decompose(); attr&tcell.AttrReverse != 0 {
				reversed = append(reversed, i)
			}
		}
	})

	return reversed
}

func waitForReversed(t *testing.T, sim tcell.SimulationScreen, x, y, n int, want []int) {
	t.Helper()

	waitFor(t, sim, func() bool { return reflect.DeepEqual(reversedCells(sim, x, y, n), want) })
}

func TestTyperPacer(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	var frames frameCounter
	ty, sim := newTestTyper(t, withPace(60), withFakeClock(clock), frames.option())

	done := startTyper(ty, []textgen.Segment{{Text: "abcdefghij"}}, -1)
	x, y := textOrigin(t, sim, "abcdefghij")

	// The pacer starts with the test.
	clock.advance(time.Second)
	frames.waitFreshFrame(t, sim)
	waitForReversed(t, sim, x, y, 10, nil)

	sendKeys(t, sim, "a")
	waitForReversed(t, sim, x, y, 10, []int{0})

	// 60 wpm is 5 characters per second.
	clock.advance(time.Second)
	waitForReversed(t, sim, x, y, 10, []int{5})

	clock.advance(400 * time.Millisecond)
	waitForReversed(t, sim, x, y, 10, []int{7})

	clock.advance(time.Second)
	waitForReversed(t, sim, x, y, 10, nil)

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperWithoutPacer(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	var frames frameCounter
	ty, sim := newTestTyper(t, withFakeClock(clock), frames.option())

	done := startTyper(ty, []textgen.Segment{{Text: "abcdefghij"}}, -1)
	x, y := textOrigin(t, sim, "abcdefghij")

	sendKeys(t, sim, "a")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})
	clock.advance(time.Second)
	frames.waitFreshFrame(t, sim)

	if got := reversedCells(sim, x, y, 10); got != nil {
		t.Errorf("reversed characters %v without a pacer", got)
	}

	sendKeys(t, sim, tcell.KeyEscape)
	waitOutcome(t, done)
}

func TestTyperRefreshInterval(t *testing.T) {
	t.Parallel()

	if ty, _ := newTestTyper(t); ty.refreshInterval() != 500*time.Millisecond {
		t.Errorf("without a pacer the screen is updated every %v, want 500ms", ty.refreshInterval())
	}

	if ty, _ := newTestTyper(t, withPace(60)); ty.refreshInterval() != paceTick {
		t.Errorf("with a pacer the screen is updated every %v, want %v", ty.refreshInterval(), paceTick)
	}

	if ty, _ := newTestTyper(t, withPace(60), withTick(10*time.Millisecond)); ty.refreshInterval() != 10*time.Millisecond {
		t.Errorf("refreshInterval() = %v, want the shorter configured interval", ty.refreshInterval())
	}
}

func TestTyperRecordsKeystrokes(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	ty, sim := newTestTyper(t, withFakeClock(clock))

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}, {Text: "c"}}, -1)
	x, y := textOrigin(t, sim, "ab")

	sendKeys(t, sim, "a")
	waitForColors(t, sim, x, y, map[int]cellWant{0: {testHi, testBg, true}})
	clock.advance(250 * time.Millisecond)
	sendKeys(t, sim, "b", "x")

	// Segments are separated by a break, times are relative to the start of the test.
	want := []typing.Keystroke{{Expected: 'a', Typed: 'a', At: 0}, {Expected: 'b', Typed: 'b', At: 250 * time.Millisecond}, {}, {Expected: 'c', Typed: 'x', At: 250 * time.Millisecond}}
	if got := waitOutcome(t, done).keystrokes; !reflect.DeepEqual(got, want) {
		t.Errorf("keystrokes = %v, want %v", got, want)
	}
}

func TestTyperEmptyText(t *testing.T) {
	t.Parallel()

	ty, sim := newTestTyper(t)

	// The timer never starts, the test lasts no time at all.
	got := typeText(t, ty, sim, "", "a")
	if got.outcome != outcomeComplete || got.duration != 0 || got.cpm() != 0 || got.wpm() != 0 {
		t.Errorf("got %+v (cpm %d), want a completed test without duration nor speed", got, got.cpm())
	}
}

func TestTestResultWithoutDuration(t *testing.T) {
	t.Parallel()

	if got := (testResult{correctChars: 10}).cpm(); got != 0 {
		t.Errorf("cpm() without duration = %d, want 0", got)
	}
}

// postCountingScreen counts the events posted to it.
type postCountingScreen struct {
	tcell.SimulationScreen
	posts atomic.Int32
}

func (s *postCountingScreen) PostEvent(ev tcell.Event) error {
	s.posts.Add(1)
	return s.SimulationScreen.PostEvent(ev)
}

func (s *postCountingScreen) PostEventWait(ev tcell.Event) {
	panic("the ticker must not block on a full event queue")
}

// fakeTicker delivers the ticks sent by a test, and remembers being stopped.
type fakeTicker struct {
	ticks   chan time.Time
	stopped atomic.Bool
}

func newFakeTicker() *fakeTicker { return &fakeTicker{ticks: make(chan time.Time)} }

func (f *fakeTicker) option() typerOption {
	return withTicker(func(time.Duration) (<-chan time.Time, func()) {
		return f.ticks, func() { f.stopped.Store(true) }
	})
}

// The screen updates stop with the test, rather than reaching the next
// screen.
func TestTyperStopsTickingWithTheTest(t *testing.T) {
	t.Parallel()

	scr := &postCountingScreen{SimulationScreen: newSimScreen(t)}
	ticker := newFakeTicker()
	ty := newTyper(scr, newView(scr, testTheme, defaultViewOptions), withKeymap(newKeymap("linux")), ticker.option())

	done := make(chan struct{})
	go func() {
		ty.Start([]textgen.Segment{{Text: "ab"}}, -1)
		close(done)
	}()

	// The ticks are received while the test runs, each posting an update.
	ticker.ticks <- time.Time{}
	ticker.ticks <- time.Time{}
	waitFor(t, scr.SimulationScreen, func() bool { return scr.posts.Load() >= 2 })

	sendKeys(t, scr.SimulationScreen, "ab")
	<-done

	if !ticker.stopped.Load() {
		t.Error("the ticker was not stopped with the test")
	}
	select {
	case ticker.ticks <- time.Time{}:
		t.Error("a tick was received after the test ended")
	default:
	}
}

// frameCounter counts the frames drawn by a typer.
type frameCounter struct {
	n atomic.Int64
}

func (c *frameCounter) option() typerOption {
	return withFrameHook(func(frame) { c.n.Add(1) })
}

// waitFreshFrame waits until a frame computed after the call is drawn. The
// frame being drawn during the call may predate it, the following one can't.
func (c *frameCounter) waitFreshFrame(t *testing.T, sim tcell.SimulationScreen) {
	t.Helper()

	n := c.n.Load()
	waitFor(t, sim, func() bool { return c.n.Load() >= n+2 })
}

// The frame hook observes each frame drawn.
func TestTyperFrameHook(t *testing.T) {
	t.Parallel()

	frames := make(chan frame, 100)
	ty, sim := newTestTyper(t, withFrameHook(func(f frame) {
		select {
		case frames <- f:
		default:
		}
	}))

	done := startTyper(ty, []textgen.Segment{{Text: "ab"}}, -1)
	sendKeys(t, sim, "a")

	deadline := time.After(testWait)
	for idx := 0; idx != 1; {
		select {
		case f := <-frames:
			idx = f.idx
		case <-deadline:
			t.Fatal("no frame drawn with the key typed")
		}
	}

	sendKeys(t, sim, "b")
	waitOutcome(t, done)
}

// The lines fade to the end without any other key or tick.
func TestTyperScrolls(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	wrap := func(text string, _ int) string { return reflow(text, 2) }
	ty, sim := newTestTyper(t, withClock(clock.now), withTick(time.Hour), withWrap(wrap), withScroll(3, true))

	done := startTyper(ty, []textgen.Segment{{Text: "ab cd ef gh"}}, -1)
	waitForScreenText(t, sim, "ef", true)
	waitForScreenText(t, sim, "gh", false)

	sendKeys(t, sim, "ab cd ")
	waitForScreenText(t, sim, "gh", true)
	waitForScreenText(t, sim, "ab", true)

	clock.advance(scrollFade)
	waitForScreenText(t, sim, "ab", false)

	sendKeys(t, sim, "ef gh")
	assertOutcome(t, waitOutcome(t, done), outcomeComplete, 11, 8, 0, nil)
}

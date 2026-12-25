package main

import (
	"testing"
	"time"
)

// A session is typed and laid out without a screen.
func TestSessionFrame(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	s := newSession("abcdefghij", "- me", 10*time.Second, 20, 10, sessionDeps{now: clock.now, pace: 60})

	f := s.frame()
	if f.x != 5 || f.y != 4 || f.nc != 10 || f.nr != 1 {
		t.Errorf("text at (%d, %d) of size %dx%d, want it centered at (5, 4)", f.x, f.y, f.nc, f.nr)
	}
	if f.pace != -1 || f.stats != nil || f.timed || f.attribution != "- me" {
		t.Errorf("frame before the first key = %+v, want no pacer, statistics nor timer", f)
	}

	s.typeRune('a')
	clock.advance(time.Second)

	// 60 wpm is 5 characters per second.
	f = s.frame()
	if f.idx != 1 || f.pace != 5 || !f.timed || f.timeLeft != 9*time.Second {
		t.Errorf("frame after a second = idx %d, pace %d, timed %t, time left %v", f.idx, f.pace, f.timed, f.timeLeft)
	}
	if f.stats == nil || f.stats.correctChars != 1 || f.stats.duration != time.Second {
		t.Errorf("live statistics = %+v, want a character in a second", f.stats)
	}
}

func TestSessionResize(t *testing.T) {
	t.Parallel()

	s := newSession("alpha beta", "", -1, 40, 10, sessionDeps{now: newFakeClock().now, wrap: wrapAtScreenWidth})
	s.typeRune('a')

	s.resize(6, 10)

	if f := s.frame(); string(f.text) != "alpha \nbeta" || f.idx != 1 || f.x != 0 || f.nr != 2 {
		t.Errorf("frame after resizing = %q at %d, x %d, %d rows", string(f.text), f.idx, f.x, f.nr)
	}
}

func TestSessionRules(t *testing.T) {
	t.Parallel()

	s := newSession("ab cd", "", -1, 40, 10, sessionDeps{now: newFakeClock().now, rules: typingRules{noSkip: true, noBackspace: true}})

	s.typeRune('a')
	s.typeRune(' ')
	s.correct(false)

	if s.state.Cursor() != 2 || s.state.WrongKeys() != 1 {
		t.Errorf("cursor at %d with %d wrong keys, want the space typed and kept", s.state.Cursor(), s.state.WrongKeys())
	}
}

// newScrollingSession returns a session of the lines "a ", "b " and so on
// until "f", showing three of them at once.
func newScrollingSession(clock *fakeClock, sh int) *session {
	wrap := func(text string, _ int) string { return reflow(text, 1) }
	deps := sessionDeps{now: clock.now, wrap: wrap, maxLines: 3, smoothScroll: true}

	return newSession("a b c d e f", "", -1, 20, sh, deps)
}

// The next line is always shown along with the one being typed.
func TestSessionScrolls(t *testing.T) {
	t.Parallel()

	s := newScrollingSession(newFakeClock(), 11)

	want := func(step, text string, idx int) {
		t.Helper()

		f := s.frame()
		if string(f.text) != text || f.idx != idx || len(f.typed) != len(f.text) {
			t.Errorf("%s: frame = %q at %d, want %q at %d", step, string(f.text), f.idx, text, idx)
		}
		if f.y != 4 || f.nr != 3 {
			t.Errorf("%s: %d lines at %d, want 3 lines at 4", step, f.nr, f.y)
		}
	}
	typeAll := func(text string) {
		for _, r := range text {
			s.typeRune(r)
		}
	}

	want("start", "a \nb \nc ", 0)
	typeAll("a ")
	want("second line", "a \nb \nc ", 3)
	typeAll("b ")
	want("third line", "b \nc \nd ", 3)

	//Going back to a line still shown doesn't scroll.
	s.correct(false)
	want("back to the second line", "b \nc \nd ", 1)
	s.correct(true)
	s.correct(true)
	want("back to the first line", "a \nb \nc ", 0)

	typeAll("a b c d ")
	want("fifth line", "d \ne \nf", 3)
	typeAll("e ")
	want("last line", "d \ne \nf", 6)
	typeAll("f")
	want("end", "d \ne \nf", 7)
	if !s.state.Done() {
		t.Error("the text isn't complete")
	}
}

func TestSessionFadesTheLinesScrolled(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	s := newScrollingSession(clock, 11)

	for _, r := range "x " {
		s.typeRune(r)
	}
	if f := s.frame(); f.scroll != 0 {
		t.Errorf("scroll = %v before scrolling, want 0", f.scroll)
	}

	for _, r := range "b " {
		s.typeRune(r)
	}
	if f := s.frame(); f.scroll != 1 || string(f.above) != "a " || string(f.aboveTyped) != "x " {
		t.Errorf("scroll = %v with %q typed %q above, want 1 with the first line", f.scroll, string(f.above), string(f.aboveTyped))
	}

	clock.advance(scrollFade / 2)
	if f := s.frame(); f.scroll != 0.5 {
		t.Errorf("scroll = %v halfway, want 0.5", f.scroll)
	}
	clock.advance(scrollFade / 2)
	if f := s.frame(); f.scroll != 0 || f.above != nil {
		t.Errorf("scroll = %v with %q above, want it over", f.scroll, string(f.above))
	}
}

// The line being typed stays on the screen when it is resized, however small.
func TestSessionScrollsWhenResized(t *testing.T) {
	t.Parallel()

	s := newScrollingSession(newFakeClock(), 11)
	for _, r := range "a b c " {
		s.typeRune(r)
	}

	for _, tc := range []struct {
		sh   int
		text string
	}{
		{11, "c \nd \ne "},
		{2, "d \ne "},
		{1, "d "},
		{0, "d "},
	} {
		s.resize(20, tc.sh)
		if f := s.frame(); string(f.text) != tc.text || f.text[f.idx] != 'd' || f.scroll != 0 {
			t.Errorf("%d rows: frame = %q at %d, scroll %v, want %q at d", tc.sh, string(f.text), f.idx, f.scroll, tc.text)
		}
	}
}

// The pacer goes through the whole text, not only the lines shown.
func TestSessionScrollsThePacer(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	s := newScrollingSession(clock, 11)
	s.pace = 60 // 5 characters per second.
	for _, r := range "a b c " {
		s.typeRune(r)
	}

	if f := s.frame(); f.pace != -1 {
		t.Errorf("pacer at %d, want it above the lines shown", f.pace)
	}
	clock.advance(time.Second)
	if f := s.frame(); f.pace != 1 { //The space of "c ", the first line shown.
		t.Errorf("pacer at %d, want 1", f.pace)
	}
}

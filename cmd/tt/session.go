package main

import (
	"sort"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
)

// typingRules say how the keys typed are handled.
type typingRules struct {
	noSkip      bool // Space is typed like any character, rather than skipping the current word.
	noBackspace bool // Typed characters can't be deleted.
}

// scrollFade is how long the lines scrolled in and out of the text shown take
// to fade.
const scrollFade = 180 * time.Millisecond

// sessionDeps are what a session is typed with.
type sessionDeps struct {
	rules typingRules
	now   func() time.Time
	wrap  func(text string, screenWidth int) string // Lays out the text on the screen, nil to show it as is.
	pace  int                                       // Speed in WPM of a pacer going through the text, 0 for none.

	maxLines     int  // Most lines of the text shown at once, scrolling through the others. 0 for no limit.
	smoothScroll bool // Whether the lines fade when scrolling, see scrollFade.
}

// session is the typing of a single segment of a test, laid out on a screen
// of a given size.
type session struct {
	sessionDeps
	state       *typing.State
	attribution string
	timeLimit   time.Duration // -1 for no time limit.
	startTime   time.Time     // Zero until the timer starts.

	sw, sh int // Size of the screen.
	x, y   int // Position of the text.
	nc, nr int // Size of the text shown.

	lines      []int     // Position in the text of the start of each line.
	top        int       // First line shown.
	scrolledAt time.Time // When the text was last scrolled by typing, zero if it wasn't.
}

func newSession(text, attribution string, timeLimit time.Duration, sw, sh int, deps sessionDeps) *session {
	s := &session{
		sessionDeps: deps,
		attribution: attribution,
		timeLimit:   timeLimit,
		sw:          sw,
		sh:          sh,
	}

	s.state = typing.NewState(s.layout(text))
	s.place()

	return s
}

// layout lays out text on the screen.
func (s *session) layout(text string) string {
	if s.wrap == nil {
		return text
	}

	return s.wrap(text, s.sw)
}

// place places the lines shown, among which the one being typed, at the center
// of the screen.
func (s *session) place() {
	text := s.state.Text()

	s.lines = []int{0}
	for i, r := range text {
		if r == '\n' {
			s.lines = append(s.lines, i+1)
		}
	}

	s.nc, s.nr = calcStringDimensions(string(text))
	if s.maxLines > 0 {
		s.nr = clamp(s.nr, 1, clamp(s.sh, 1, s.maxLines))
	}
	s.x = (s.sw - s.nc) / 2
	s.y = (s.sh - s.nr) / 2

	s.top, s.scrolledAt = 0, time.Time{}
	s.top = s.nextTop()
}

// nextTop returns the first line to show for the cursor to be on the screen,
// along with the line following it. The lines shown stay the same as long as
// possible.
func (s *session) nextTop() int {
	line := sort.SearchInts(s.lines, s.state.Cursor()+1) - 1

	top := s.top
	if last := top + s.nr - 1; line >= last {
		top += line - last + 1
	}

	if top > line {
		top = line
	}

	return clamp(top, 0, len(s.lines)-s.nr)
}

// scroll scrolls the text after the cursor moved.
func (s *session) scroll() {
	top := s.nextTop()
	if top > s.top {
		s.scrolledAt = s.now()
	} else if top < s.top {
		s.scrolledAt = time.Time{} //Lines only fade upwards.
	}

	s.top = top
}

// scrollLeft returns the part of the last scroll which is still to be shown,
// from 1 when it starts to 0 once it is over.
func (s *session) scrollLeft() float64 {
	if !s.smoothScroll || s.scrolledAt.IsZero() {
		return 0
	}

	elapsed := s.now().Sub(s.scrolledAt)
	if elapsed >= scrollFade {
		return 0
	}

	return 1 - float64(elapsed)/float64(scrollFade)
}

// lineRange returns the positions of the start and of the end of n lines of
// the text, without the last line break.
func (s *session) lineRange(first, n int) (start, end int) {
	if n > 0 && first+n < len(s.lines) {
		return s.lines[first], s.lines[first+n] - 1
	}

	return s.lines[first], len(s.state.Text())
}

// resize lays out the text again for a screen of the given size, keeping
// what was typed.
func (s *session) resize(sw, sh int) {
	s.sw, s.sh = sw, sh
	s.state.Relayout(s.layout(string(s.state.Text())))
	s.place()
}

func (s *session) startTimer() {
	if s.startTime.IsZero() {
		s.startTime = s.now()
	}
}

func (s *session) started() bool {
	return !s.startTime.IsZero()
}

// elapsed returns the time since the timer started, 0 before it does.
func (s *session) elapsed() time.Duration {
	if !s.started() {
		return 0
	}

	return s.now().Sub(s.startTime)
}

// timeUp reports whether the time limit is reached.
func (s *session) timeUp() bool {
	return s.timeLimit != -1 && s.timeLimit <= s.elapsed()
}

// duration returns the time spent typing, which ends at the time limit.
func (s *session) duration() time.Duration {
	if s.timeUp() {
		return s.timeLimit
	}

	return s.elapsed()
}

func (s *session) result() testResult {
	return testResult{
		duration:     s.duration(),
		correctChars: s.state.CorrectChars(),
		correctKeys:  s.state.CorrectKeys(),
		wrongKeys:    s.state.WrongKeys(),
		mistakes:     s.state.Mistakes(),
		keystrokes:   s.state.Keystrokes(),
	}
}

// typeRune types a character and reports whether the text is complete.
func (s *session) typeRune(r rune) bool {
	if !s.state.Done() {
		s.startTimer()
		s.state.Type(r, !s.rules.noSkip, s.elapsed())
		s.scroll()
	}

	return s.state.Done()
}

// correct deletes the previous character, or word, unless backspace is
// disabled.
func (s *session) correct(word bool) {
	if s.rules.noBackspace {
		return
	}

	s.startTimer()
	if word {
		s.state.DeleteWord()
	} else {
		s.state.Backspace()
	}
	s.scroll()
}

// frame returns what the screen shows of the session.
func (s *session) frame() frame {
	text, typed := s.state.Text(), s.state.Typed()
	start, end := s.lineRange(s.top, s.nr)

	f := frame{
		text:        text[start:end],
		typed:       typed[start:end],
		idx:         s.state.Cursor() - start,
		top:         s.top,
		x:           s.x,
		y:           s.y,
		nc:          s.nc,
		nr:          s.nr,
		pace:        -1,
		attribution: s.attribution,
	}

	if left := s.scrollLeft(); left > 0 {
		start, end := s.lineRange(s.top-1, 1)
		f.scroll, f.above, f.aboveTyped = left, text[start:end], typed[start:end]
	}

	if s.started() {
		if s.pace > 0 {
			if pace := typing.PaceIndex(text, s.elapsed(), s.pace); pace >= start {
				f.pace = pace - start
			}
		}
		if s.timeLimit != -1 {
			f.timed, f.timeLeft = true, s.timeLimit-s.elapsed()
		}

		//Only what the live statistics need, see view.drawLiveStats.
		f.stats = &testResult{
			duration:     s.duration(),
			correctChars: s.state.CorrectChars(),
			correctKeys:  s.state.CorrectKeys(),
			wrongKeys:    s.state.WrongKeys(),
		}
	}

	return f
}

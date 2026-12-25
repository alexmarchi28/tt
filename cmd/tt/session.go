package main

import (
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
)

// typingRules say how the keys typed are handled.
type typingRules struct {
	noSkip      bool // Space is typed like any character, rather than skipping the current word.
	noBackspace bool // Typed characters can't be deleted.
}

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

	lines lineWindow // The lines of the text shown.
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

	s.nc, s.nr = calcStringDimensions(string(text))
	if s.maxLines > 0 {
		s.nr = clamp(s.nr, 1, clamp(s.sh, 1, s.maxLines))
	}
	s.x = (s.sw - s.nc) / 2
	s.y = (s.sh - s.nr) / 2

	s.lines = newLineWindow(text, s.nr, s.state.Cursor())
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

// result returns the measures of the typing so far.
func (s *session) result() testResult {
	r := s.liveStats()
	r.mistakes = s.state.Mistakes()
	r.keystrokes = s.state.Keystrokes()

	return r
}

// liveStats returns the part of the result shown while typing, without the
// mistakes and the keystrokes.
func (s *session) liveStats() testResult {
	return testResult{
		duration:     s.duration(),
		correctChars: s.state.CorrectChars(),
		correctKeys:  s.state.CorrectKeys(),
		wrongKeys:    s.state.WrongKeys(),
	}
}

// typeRune types a character and reports whether the text is complete.
func (s *session) typeRune(r rune) bool {
	if !s.state.Done() {
		s.startTimer()
		s.state.Type(r, !s.rules.noSkip, s.elapsed())
		s.lines.follow(s.state.Cursor(), s.now())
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
	s.lines.follow(s.state.Cursor(), s.now())
}

// frame returns what the screen shows of the session.
func (s *session) frame() frame {
	text, typed := s.state.Text(), s.state.Typed()
	start, end := s.lines.shown()

	f := frame{
		text:        text[start:end],
		typed:       typed[start:end],
		idx:         s.state.Cursor() - start,
		top:         s.lines.top,
		x:           s.x,
		y:           s.y,
		nc:          s.nc,
		nr:          s.nr,
		pace:        -1,
		attribution: s.attribution,
	}

	if s.smoothScroll {
		if left := s.lines.fadeLeft(s.now()); left > 0 {
			start, end := s.lines.above()
			f.scroll, f.above, f.aboveTyped = left, text[start:end], typed[start:end]
		}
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

		stats := s.liveStats()
		f.stats = &stats
	}

	return f
}

package main

import (
	"time"

	"github.com/alexmarchi28/tt/internal/stats"
	"github.com/alexmarchi28/tt/internal/typing"
)

// testResult measures the typing of a test.
type testResult struct {
	duration     time.Duration
	correctChars int // Correctly typed characters, used for the speed.
	correctKeys  int // Correct keystrokes, used for the accuracy.
	wrongKeys    int // Wrong keystrokes, used for the accuracy.
	mistakes     []typing.Mistake
	keystrokes   []typing.Keystroke // Timed from the start of the test, segments being separated by a break.
}

// add adds the typing of another segment of the test, whose keystrokes are
// timed from its own start.
func (r *testResult) add(segment testResult) {
	for _, k := range segment.keystrokes {
		if k.Typed != 0 {
			k.At += r.duration
		}
		r.keystrokes = append(r.keystrokes, k)
	}

	r.duration += segment.duration
	r.correctChars += segment.correctChars
	r.correctKeys += segment.correctKeys
	r.wrongKeys += segment.wrongKeys
	r.mistakes = append(r.mistakes, segment.mistakes...)
}

func (r testResult) cpm() int {
	return r.perMinute(r.correctChars)
}

// perMinute returns how many characters are typed per minute, chars having been
// typed during the test.
func (r testResult) perMinute(chars int) int {
	if r.duration <= 0 {
		return 0
	}

	return int(float64(chars) / (float64(r.duration) / 60e9))
}

func (r testResult) wpm() int {
	return r.cpm() / 5
}

// rawWpm returns the speed counting every character typed, including the wrong
// ones and those deleted afterwards.
func (r testResult) rawWpm() int {
	return r.perMinute(stats.Chars(r.keystrokes)) / 5
}

func (r testResult) accuracy() float64 {
	return calcAccuracy(r.correctKeys, r.wrongKeys)
}

// calcAccuracy returns the percentage of correct keystrokes, or 0 when
// nothing has been typed yet.
func calcAccuracy(correct, errors int) float64 {
	if correct+errors == 0 {
		return 0
	}

	return float64(correct) / float64(errors+correct) * 100
}

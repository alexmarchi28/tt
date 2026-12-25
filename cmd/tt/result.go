package main

import (
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
)

// testResult measures the typing of a test.
type testResult struct {
	duration     time.Duration
	correctChars int // Correctly typed characters, used for the speed.
	correctKeys  int // Correct keystrokes, used for the accuracy.
	wrongKeys    int // Wrong keystrokes, used for the accuracy.
	mistakes     []typing.Mistake
	keystrokes   []typing.Keystroke // Segments are separated by a break.
}

// add adds the typing of another segment of the test.
func (r *testResult) add(segment testResult) {
	r.duration += segment.duration
	r.correctChars += segment.correctChars
	r.correctKeys += segment.correctKeys
	r.wrongKeys += segment.wrongKeys
	r.mistakes = append(r.mistakes, segment.mistakes...)
	r.keystrokes = append(r.keystrokes, segment.keystrokes...)
}

func (r testResult) cpm() int {
	if r.duration <= 0 {
		return 0
	}

	return int(float64(r.correctChars) / (float64(r.duration) / 60e9))
}

func (r testResult) wpm() int {
	return r.cpm() / 5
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

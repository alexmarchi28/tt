package stats

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
)

// typedAt returns the keystrokes of a character typed at each of the given
// times, in milliseconds.
func typedAt(ms ...int) []typing.Keystroke {
	strokes := make([]typing.Keystroke, len(ms))
	for i, at := range ms {
		strokes[i] = typing.Keystroke{Expected: 'a', Typed: 'a', At: time.Duration(at) * time.Millisecond}
	}

	return strokes
}

// typedEvery returns the keystrokes of a character typed at regular intervals
// for the given duration.
func typedEvery(interval, duration time.Duration) []typing.Keystroke {
	var strokes []typing.Keystroke
	for at := time.Duration(0); at < duration; at += interval {
		strokes = append(strokes, typing.Keystroke{Expected: 'a', Typed: 'a', At: at})
	}

	return strokes
}

// Wrong characters and the spaces skipping words are typed, corrections are not.
func TestChars(t *testing.T) {
	t.Parallel()

	strokes := []typing.Keystroke{{Expected: 'a', Typed: 'a'}, {Expected: 'b', Typed: 'x'}, {}, {Typed: ' '}}
	if got := Chars(strokes); got != 3 {
		t.Errorf("Chars() = %d, want 3", got)
	}
}

func TestSpeeds(t *testing.T) {
	t.Parallel()

	// A character per second is 12 wpm. The last key ends the test.
	strokes := append(typedAt(0, 999, 1000, 3000), typing.Keystroke{})
	want := []float64{24, 12, 12}

	got := speeds(strokes, 3*time.Second, 3)
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("speeds() = %v, want %v", got, want)
		}
	}
}

func TestConsistency(t *testing.T) {
	t.Parallel()

	even, ok := Consistency(typedEvery(200*time.Millisecond, 10*time.Second), 10*time.Second)
	if !ok || math.Abs(even-100) > 1e-9 {
		t.Errorf("consistency at a constant speed = %v, %t, want 100", even, ok)
	}

	// 3 and 1 characters every other second: a coefficient of variation of 0.5.
	uneven, ok := Consistency(typedAt(0, 100, 200, 1000, 2000, 2100, 2200, 3000, 4000, 4100, 4200, 5000), 6*time.Second)
	if want := 100 * (1 - math.Tanh(0.5+0.125/3+0.03125/5)); !ok || math.Abs(uneven-want) > 1e-9 {
		t.Errorf("consistency at an uneven speed = %v, %t, want %v", uneven, ok, want)
	}

	if _, ok := Consistency(typedAt(0, 100), 4*time.Second); ok {
		t.Error("consistency of a short test, want none")
	}
	if _, ok := Consistency(nil, 10*time.Second); ok {
		t.Error("consistency without anything typed, want none")
	}
}

func TestSpeedChart(t *testing.T) {
	t.Parallel()

	// 60 wpm for 4 seconds, then 30 wpm: 10 and 5 characters every 2 seconds.
	strokes := typedEvery(200*time.Millisecond, 4*time.Second)
	for _, k := range typedEvery(400*time.Millisecond, 2*time.Second) {
		k.At += 4 * time.Second
		strokes = append(strokes, k)
	}

	full, low := strings.Repeat("█", 40), strings.Repeat("▁", 20)
	want := []string{
		"Speed (raw wpm)",
		"60 │" + full,
		"   │" + full,
		"   │" + full,
		"   │" + full,
		"   │" + full,
		"30 │" + full + low,
		"   └" + strings.Repeat("─", 60),
		"    0s" + strings.Repeat(" ", 56) + "6s",
	}

	if got := SpeedChart(strokes, 6*time.Second); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The chart is never wider than speedWidth, however long the test is.
func TestSpeedChartWidth(t *testing.T) {
	t.Parallel()

	for _, d := range []time.Duration{5 * time.Second, 30 * time.Second, 47 * time.Second, 2 * time.Minute, time.Hour} {
		lines := SpeedChart(typedEvery(200*time.Millisecond, d), d)
		if len(lines) != speedRows+3 {
			t.Fatalf("%v: %d lines, want %d", d, len(lines), speedRows+3)
		}

		if width := strings.Count(lines[speedRows+1], "─"); width <= speedWidth/2 || width > speedWidth {
			t.Errorf("%v: chart %d cells wide, want more than %d and at most %d", d, width, speedWidth/2, speedWidth)
		}
	}
}

func TestSpeedChartOfShortTests(t *testing.T) {
	t.Parallel()

	if got := SpeedChart(typedAt(0, 100), 4*time.Second); got != nil {
		t.Errorf("chart of a short test:\n%s", strings.Join(got, "\n"))
	}
	if got := SpeedChart(nil, 10*time.Second); got != nil {
		t.Errorf("chart without anything typed:\n%s", strings.Join(got, "\n"))
	}
}

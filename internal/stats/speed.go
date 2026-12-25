package stats

import (
	"math"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
)

const (
	speedRows     = 6               // Height of the speed chart.
	speedWidth    = 60              // Largest width of the columns of the speed chart.
	speedInterval = 2 * time.Second // Shortest time shown by a column of the speed chart.

	// minSpeedDuration is the length of the shortest tests whose speed over
	// time is meaningful.
	minSpeedDuration = 5 * time.Second
)

// Chars returns the number of characters typed, including the wrong ones and
// those deleted afterwards.
func Chars(strokes []typing.Keystroke) int {
	n := 0
	for _, k := range strokes {
		if k.Typed != 0 {
			n++
		}
	}

	return n
}

// speeds returns the speed in WPM, counting every character typed, during each
// of the n equal intervals of a test of the given duration.
func speeds(strokes []typing.Keystroke, duration time.Duration, n int) []float64 {
	wpm := make([]float64, n)
	charWpm := 1 / 5.0 / (duration.Minutes() / float64(n)) //Speed of a character per interval.

	for _, k := range strokes {
		if k.Typed != 0 {
			i := int(float64(k.At) / float64(duration) * float64(n))
			wpm[clamp(i, 0, n-1)] += charWpm //The last key is typed at the very end.
		}
	}

	return wpm
}

// Consistency returns how even the speed of a test was from one second to the
// next, as a percentage, and false if the test was too short to tell. It is
// the measure used by Monkeytype: 100 for a constant speed, decreasing with
// the coefficient of variation of the speed.
func Consistency(strokes []typing.Keystroke, duration time.Duration) (float64, bool) {
	if duration < minSpeedDuration {
		return 0, false
	}

	wpm := speeds(strokes, duration, int(math.Round(duration.Seconds())))

	var mean, variance float64
	for _, v := range wpm {
		mean += v / float64(len(wpm))
	}
	if mean == 0 {
		return 0, false
	}
	for _, v := range wpm {
		variance += (v - mean) * (v - mean) / float64(len(wpm))
	}

	cv := math.Sqrt(variance) / mean
	return 100 * (1 - math.Tanh(cv+math.Pow(cv, 3)/3+math.Pow(cv, 5)/5)), true
}

// SpeedChart draws the speed over the time of a test, counting every character
// typed. It returns no lines if the test was too short.
func SpeedChart(strokes []typing.Keystroke, duration time.Duration) []string {
	if duration < minSpeedDuration || Chars(strokes) == 0 {
		return nil
	}

	n := clamp(int(duration/speedInterval), 1, speedWidth)
	columns := speedWidth / n //Cells taken by each value.

	var values []float64
	for _, v := range speeds(strokes, duration, n) {
		for i := 0; i < columns; i++ {
			values = append(values, v)
		}
	}

	return append([]string{"Speed (raw wpm)"}, columnChart(values, speedRows, "0s", formatTypingTime(duration))...)
}

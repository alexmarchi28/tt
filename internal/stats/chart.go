package stats

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
)

// chartRows is the height of the progress chart.
const chartRows = 8

// chartBlocks draw the top of a column, by eighths of a row.
var chartBlocks = []rune(" ▁▂▃▄▅▆▇█")

type dayAverage struct {
	date  time.Time
	wpm   float64 // Average WPM of the day.
	count int     // Number of tests, 0 if there were none.
}

// dailyAverages returns the average WPM of each of the n days up to now,
// oldest first. Days are those of the time zone of now.
func dailyAverages(results []history.Result, n int, now time.Time) []dayAverage {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := make([]dayAverage, n)
	index := map[string]int{}

	for i := range days {
		days[i].date = today.AddDate(0, 0, i-n+1)
		index[days[i].date.Format("2006-01-02")] = i
	}

	for _, r := range results {
		if i, ok := index[time.Unix(r.Timestamp, 0).In(now.Location()).Format("2006-01-02")]; ok {
			days[i].wpm += float64(r.Wpm)
			days[i].count++
		}
	}

	for i := range days {
		if days[i].count > 0 {
			days[i].wpm /= float64(days[i].count)
		}
	}

	return days
}

func daysWithTests(days []dayAverage) int {
	n := 0
	for _, d := range days {
		if d.count > 0 {
			n++
		}
	}

	return n
}

// progressChart draws a column for each day with tests, from the first to the
// last day.
func progressChart(days []dayAverage) []string {
	values := make([]float64, len(days))
	for i, d := range days {
		values[i] = math.NaN()
		if d.count > 0 {
			values[i] = d.wpm
		}
	}

	return columnChart(values, chartRows, days[0].date.Format("01-02"), days[len(days)-1].date.Format("01-02"))
}

// columnChart draws a column for each value, NaN ones being left out, above an
// axis with the labels of the first and last ones. The scale goes from the ten
// below the lowest value to the ten above the highest one so that small
// differences remain visible.
func columnChart(values []float64, rows int, first, last string) []string {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range values {
		if !math.IsNaN(v) {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}

	lo, hi = math.Floor(lo/10)*10, math.Ceil(hi/10)*10
	if hi == lo {
		hi += 10
	}

	//Height of each column in eighths of a row, all of them being visible.
	heights := make([]int, len(values))
	for i, v := range values {
		if !math.IsNaN(v) {
			heights[i] = int(math.Round((v - lo) / (hi - lo) * float64(rows) * 8))
			if heights[i] < 1 {
				heights[i] = 1
			}
		}
	}

	hiLabel, loLabel := fmt.Sprintf("%.0f", hi), fmt.Sprintf("%.0f", lo)
	width := len(hiLabel)

	var lines []string
	for row := rows - 1; row >= 0; row-- {
		label := ""
		switch row {
		case rows - 1:
			label = hiLabel
		case 0:
			label = loLabel
		}

		cols := make([]rune, len(values))
		for i, h := range heights {
			cols[i] = chartBlocks[clamp(h-row*8, 0, 8)]
		}

		lines = append(lines, strings.TrimRight(fmt.Sprintf("%*s │%s", width, label, string(cols)), " "))
	}

	return append(lines,
		strings.Repeat(" ", width)+" └"+strings.Repeat("─", len(values)),
		strings.Repeat(" ", width+2)+first+fmt.Sprintf("%*s", len(values)-len(first), last))
}

// clamp returns v limited to [lo, hi].
func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}

	return v
}

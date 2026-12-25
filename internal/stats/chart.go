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

const (
	maxChartColumns = 60 // Largest number of columns of the progress chart.
	minChartWidth   = 12 // Its smallest width, leaving room for the dates below it.
)

type dayAverage struct {
	date  time.Time // The day, or the first one of several.
	wpm   float64   // Average WPM of the day.
	count int       // Number of tests, 0 if there were none.
}

// progressSpan returns the number of columns of the progress chart of the results
// chosen by f, and the days each of them stands for: the last progressDays
// days, or the period chosen from its first result on.
func progressSpan(results []history.Result, f Filter, now time.Time) (n, step int) {
	if f.Since.IsZero() {
		return progressDays, 1
	}

	first := now
	for _, r := range results {
		if t := time.Unix(r.Timestamp, 0).In(now.Location()); t.Before(first) {
			first = t
		}
	}

	//Rounded as days may last 23 or 25 hours.
	days := int(math.Round(startOfDay(now).Sub(startOfDay(first)).Hours()/24)) + 1
	step = (days + maxChartColumns - 1) / maxChartColumns

	return (days + step - 1) / step, step
}

// dailyAverages returns the average WPM of each of the n groups of step days up
// to now, oldest first. Days are those of the time zone of now.
func dailyAverages(results []history.Result, n, step int, now time.Time) []dayAverage {
	today := startOfDay(now)
	days := make([]dayAverage, n)
	index := map[string]int{}

	for i := 0; i < n*step; i++ {
		date := today.AddDate(0, 0, i-n*step+1)
		index[date.Format(dateLayout)] = i / step
		if i%step == 0 {
			days[i/step].date = date
		}
	}

	for _, r := range results {
		if i, ok := index[time.Unix(r.Timestamp, 0).In(now.Location()).Format(dateLayout)]; ok {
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

// progressChart draws a column, width cells wide, for each day with tests, from
// the first to the last day.
func progressChart(days []dayAverage, width int) []string {
	var values []float64
	for _, d := range days {
		v := math.NaN()
		if d.count > 0 {
			v = d.wpm
		}
		for i := 0; i < width; i++ {
			values = append(values, v)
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

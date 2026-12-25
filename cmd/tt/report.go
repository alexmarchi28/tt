package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/alexmarchi28/tt/internal/stats"
	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

type result struct {
	Wpm       int              `json:"wpm"`
	Cpm       int              `json:"cpm"`
	Accuracy  float64          `json:"accuracy"`
	Timestamp int64            `json:"timestamp"`
	Mistakes  []typing.Mistake `json:"mistakes"`
}

// personalBest tells whether a test beat the best WPM previously achieved on
// the same kind of test.
type personalBest struct {
	beaten   bool
	previous int
}

// report describes a completed test, see formatReport.
type report struct {
	summary     string
	chart       []string // The speed over time, none for short tests.
	attribution string   // Who wrote the text, if known.
}

const (
	reportLabelWidth    = 13 // Width of the labels of the summary.
	reportMistakesWidth = 50 // Width at which the mistakes are wrapped.
)

// formatReport describes the outcome of a completed test.
func formatReport(res testResult, attribution string, best personalBest) report {
	var b strings.Builder
	line := func(label, format string, args ...interface{}) {
		fmt.Fprintf(&b, "%-*s%s\n", reportLabelWidth, label+":", fmt.Sprintf(format, args...))
	}

	if best.beaten {
		fmt.Fprintf(&b, "New personal best! (previous best: %d wpm)\n\n", best.previous)
	}

	line("WPM", "%d", res.wpm())
	line("Raw WPM", "%d", res.rawWpm())
	line("CPM", "%d", res.cpm())
	line("Accuracy", "%.2f%%", res.accuracy())
	if consistency, ok := stats.Consistency(res.keystrokes, res.duration); ok {
		line("Consistency", "%.0f%%", consistency)
	}

	if len(res.mistakes) > 0 {
		words := make([]string, len(res.mistakes))
		for i, m := range res.mistakes {
			words[i] = m.Word
		}

		wrapped := wordWrap(strings.Join(words, ", "), reportMistakesWidth)
		line("Mistakes", "%s", strings.ReplaceAll(wrapped, "\n", "\n"+strings.Repeat(" ", reportLabelWidth)))
	}

	return report{
		summary:     strings.TrimSuffix(b.String(), "\n"),
		chart:       stats.SpeedChart(res.keystrokes, res.duration),
		attribution: attribution,
	}
}

// layout returns the text showing the report and the help of its keys on a
// screen of the given size. The chart, and then the help, are left out if they
// don't fit.
func (r report) layout(help string, sw, sh int) string {
	chart := strings.Join(r.chart, "\n")
	for _, optional := range []*string{&chart, &help} {
		if width, _ := calcStringDimensions(*optional); width > sw {
			*optional = ""
		}
	}

	text := r.join(chart, help)
	for _, shorter := range []string{r.join("", help), r.join("", "")} {
		if _, height := calcStringDimensions(text); height > sh {
			text = shorter
		}
	}

	return text
}

// join returns the text of the report with the given chart and help, unless
// they are empty.
func (r report) join(chart, help string) string {
	attribution := ""
	if r.attribution != "" {
		attribution = "Attribution: " + r.attribution
	}

	text := r.summary
	for _, section := range []string{chart, attribution, help} {
		if section != "" {
			text += "\n\n" + section
		}
	}

	return text
}

// reporter shows the report of a completed test.
type reporter interface {
	// show shows r until the user chooses what to do: outcomeNext to move on,
	// outcomeRestart to type the same test again or outcomeQuit.
	show(r report) outcome
}

// noReporter shows no report (-noreport).
type noReporter struct{}

func (noReporter) show(report) outcome { return outcomeNext }

// reportGrace is how long the characters typed are ignored once a report is
// shown: those of a test whose time is up while typing are not meant for it.
const reportGrace = time.Second

// screenReporter shows the report on the screen of view, in the colours of
// its current theme.
type screenReporter struct {
	view *view
	keys keymap // See newReportKeymap.
	now  func() time.Time
}

func (sr screenReporter) show(r report) outcome {
	scr, style := sr.view.scr, sr.view.defaultStyle
	draw := func() {
		sw, sh := scr.Size()
		scr.SetStyle(style)
		scr.Clear()
		drawStringAtCenter(scr, r.layout(sr.keys.summary(), sw, sh), style)
		scr.HideCursor()
		scr.Show()
	}
	draw()
	shown := sr.now()

	for {
		switch ev := scr.PollEvent().(type) {
		case *tcell.EventResize:
			scr.Sync()
			draw()
		case *tcell.EventKey:
			if ev.Key() == tcell.KeyRune && sr.now().Sub(shown) < reportGrace {
				continue
			}

			switch sr.keys.action(ev) {
			case actionNext:
				return outcomeNext
			case actionRestart:
				return outcomeRestart
			case actionQuit:
				return outcomeQuit
			}
		}
	}
}

// resultWriters print the results of the completed tests in each output
// format, requested by the flag of its name.
var resultWriters = map[string]func(w io.Writer, results []result) error{
	"csv":  writeResultsCSV,
	"json": writeResultsJSON,
}

// writeResults prints the results of the completed tests in the requested
// format, if any.
func writeResults(w io.Writer, results []result, format string) error {
	if format == "" {
		return nil
	}

	return resultWriters[format](w, results)
}

func writeResultsJSON(w io.Writer, results []result) error {
	out := make([]result, len(results)) //Not null in JSON, and not changing the results given.
	for i, r := range results {
		r.Mistakes = nonNil(r.Mistakes)
		out[i] = r
	}

	b, err := json.Marshal(out)
	if err != nil {
		return err
	}

	_, err = w.Write(b)
	return err
}

func writeResultsCSV(w io.Writer, results []result) error {
	var rows [][]string
	for _, r := range results {
		rows = append(rows, []string{
			"test",
			strconv.Itoa(r.Wpm),
			strconv.Itoa(r.Cpm),
			strconv.FormatFloat(r.Accuracy, 'f', 2, 64),
			strconv.FormatInt(r.Timestamp, 10),
		})
		for _, m := range r.Mistakes {
			rows = append(rows, []string{"mistake", m.Word, m.Typed})
		}
	}

	return csv.NewWriter(w).WriteAll(rows)
}

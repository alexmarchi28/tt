package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

var testResults = []result{
	{Wpm: 60, Cpm: 300, Accuracy: 97.5, Timestamp: 1000},
	{Wpm: 50, Cpm: 250, Accuracy: 100, Timestamp: 2000, Mistakes: []typing.Mistake{{Word: "alpha", Typed: "alpah"}, {Word: "beta", Typed: "bet_"}}},
}

func TestWriteResults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		results []result
		format  string
		want    string
	}{
		{"nothing requested", testResults, "", ""},
		{
			"json", testResults, "json",
			`[{"wpm":60,"cpm":300,"accuracy":97.5,"timestamp":1000,"mistakes":[]},` +
				`{"wpm":50,"cpm":250,"accuracy":100,"timestamp":2000,"mistakes":[{"word":"alpha","typed":"alpah"},{"word":"beta","typed":"bet_"}]}]`,
		},
		{
			"csv", testResults, "csv",
			"test,60,300,97.50,1000\n" +
				"test,50,250,100.00,2000\n" +
				"mistake,alpha,alpah\n" +
				"mistake,beta,bet_\n",
		},
		{"csv without results", nil, "csv", ""},
		{"json without results", nil, "json", "[]"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := writeResults(&b, tc.results, tc.format); err != nil {
				t.Fatal(err)
			}

			if b.String() != tc.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tc.want)
			}
		})
	}
}

// Every output format can be requested with the flag of its name.
func TestResultWritersHaveFlags(t *testing.T) {
	t.Parallel()

	for format := range resultWriters {
		if s := resolveFlags([]string{"-" + format}); s.output.format != format {
			t.Errorf("tt -%s: output format %q, want %q", format, s.output.format, format)
		}
	}
	if s := resolveFlags(nil); s.output.format != "" {
		t.Errorf("output format %q by default, want none", s.output.format)
	}
}

// failingWriter fails every write.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteResultsReportsWriteErrors(t *testing.T) {
	t.Parallel()

	for format := range resultWriters {
		if err := writeResults(failingWriter{}, testResults, format); err == nil {
			t.Errorf("%s: no error on a failed write", format)
		}
	}
}

func TestWriteResultsEscapesCSV(t *testing.T) {
	t.Parallel()

	results := []result{{Wpm: 40, Cpm: 200, Accuracy: 90, Timestamp: 3000, Mistakes: []typing.Mistake{
		{Word: "world,", Typed: "worl,"},
		{Word: `"quoted"`, Typed: `"quoted_`},
	}}}

	var b bytes.Buffer
	if err := writeResults(&b, results, "csv"); err != nil {
		t.Fatal(err)
	}

	want := "test,40,200,90.00,3000\n" +
		"mistake,\"world,\",\"worl,\"\n" +
		"mistake,\"\"\"quoted\"\"\",\"\"\"quoted_\"\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestFormatReport(t *testing.T) {
	t.Parallel()

	res := testResult{
		duration:     time.Minute,
		correctChars: 300,
		correctKeys:  39,
		wrongKeys:    1,
		mistakes:     []typing.Mistake{{Word: "alpha", Typed: "alpah"}, {Word: "beta", Typed: "bet_"}},
	}

	tests := []struct {
		name        string
		res         testResult
		attribution string
		best        personalBest
		want        string
	}{
		{"plain", testResult{duration: time.Minute, correctChars: 250, correctKeys: 10}, "", personalBest{}, "" +
			"WPM:         50\n" +
			"Raw WPM:     0\n" +
			"CPM:         250\n" +
			"Accuracy:    100.00%"},
		{"mistakes and attribution", res, "Someone", personalBest{}, "" +
			"WPM:         60\n" +
			"Raw WPM:     0\n" +
			"CPM:         300\n" +
			"Accuracy:    97.50%\n" +
			"Mistakes:    alpha, beta\n" +
			"\n" +
			"Attribution: Someone"},
		{"personal best", res, "", personalBest{beaten: true, previous: 55}, "" +
			"New personal best! (previous best: 55 wpm)\n" +
			"\n" +
			"WPM:         60\n" +
			"Raw WPM:     0\n" +
			"CPM:         300\n" +
			"Accuracy:    97.50%\n" +
			"Mistakes:    alpha, beta"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatReport(tc.res, tc.attribution, tc.best).layout("", 80, 24); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// longResult returns the result of a test typed at 60 wpm for the given
// duration, every tenth character being wrong and corrected.
func longResult(duration time.Duration) testResult {
	r := testResult{duration: duration}
	for at := time.Duration(0); at < duration; at += 200 * time.Millisecond {
		k := typing.Keystroke{Expected: 'a', Typed: 'a', At: at}
		if len(r.keystrokes)%10 == 9 {
			k.Typed = 'x'
			r.wrongKeys++
		} else {
			r.correctKeys++
			r.correctChars++
		}
		r.keystrokes = append(r.keystrokes, k)
	}

	return r
}

func TestFormatReportOfLongTests(t *testing.T) {
	t.Parallel()

	r := formatReport(longResult(20*time.Second), "", personalBest{})

	want := "WPM:         54\nRaw WPM:     60\nCPM:         270\nAccuracy:    90.00%\nConsistency: 100%"
	if r.summary != want {
		t.Errorf("summary\n%s\nwant\n%s", r.summary, want)
	}
	if len(r.chart) == 0 {
		t.Error("no chart of the speed")
	}
}

func TestFormatReportWrapsMistakes(t *testing.T) {
	t.Parallel()

	res := testResult{duration: time.Second}
	for i := 0; i < 20; i++ {
		res.mistakes = append(res.mistakes, typing.Mistake{Word: "mistake"})
	}

	lines := strings.Split(formatReport(res, "", personalBest{}).summary, "\n")[4:]
	if len(lines) != 4 {
		t.Fatalf("mistakes on %d lines, want 4:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, line := range lines {
		prefix := strings.Repeat(" ", reportLabelWidth)
		if i == 0 {
			prefix = "Mistakes:    "
		}
		if !strings.HasPrefix(line, prefix+"mistake") || len(line) > reportLabelWidth+reportMistakesWidth {
			t.Errorf("line %q, want it aligned and at most %d characters long", line, reportLabelWidth+reportMistakesWidth)
		}
	}
}

// The chart is left out of small screens, and then the help of the keys.
func TestReportLayout(t *testing.T) {
	t.Parallel()

	r := report{"WPM: 50\nCPM: 250", []string{"60 │██████", "50 │██████", "   └──────"}, "Someone"}
	const (
		text  = "WPM: 50\nCPM: 250\n\n"
		chart = "60 │██████\n50 │██████\n   └──────\n\n"
		by    = "Attribution: Someone"
		help  = "\n\nEnter: next"
	)

	for _, tc := range []struct {
		sw, sh int
		want   string
	}{
		{80, 24, text + chart + by + help},
		{11, 10, text + chart + by + help},
		{10, 10, text + chart + by},
		{9, 10, text + by},
		{80, 9, text + by + help},
		{80, 6, text + by + help},
		{80, 5, text + by},
		{80, 1, text + by},
	} {
		if got := r.layout("Enter: next", tc.sw, tc.sh); got != tc.want {
			t.Errorf("%dx%d: got\n%s\nwant\n%s", tc.sw, tc.sh, got, tc.want)
		}
	}
}

// startReport shows r in the background with a clock which only moves when
// told to. What the user chose is delivered on the returned channel.
func startReport(v *view, clock *fakeClock, oneShot bool, r report) <-chan outcome {
	done := make(chan outcome, 1)
	go func() { done <- screenReporter{v, newReportKeymap(oneShot), clock.now}.show(r) }()
	return done
}

func waitChoice(t *testing.T, done <-chan outcome) outcome {
	t.Helper()

	select {
	case o := <-done:
		return o
	case <-time.After(testWait):
		t.Fatal("the report was not closed")
	}

	return -1
}

// The report is centered again when the screen is resized.
func TestShowReport(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)
	resizeScreen(t, sim, 60, 10)
	done := startReport(v, newFakeClock(), false, report{summary: "WPM: 50\nCPM: 250"})

	// The help of the keys is 49 characters long.
	waitForScreenText(t, sim, "Enter: next test   r: same test again   C-c: quit", true)
	if line := screenLine(sim, 3); line != strings.Repeat(" ", 5)+"WPM: 50" {
		t.Errorf("report line = %q, want it centered", line)
	}

	// Too low for the help.
	resizeScreen(t, sim, 20, 2)
	waitFor(t, sim, func() bool { return screenLine(sim, 0) == strings.Repeat(" ", 6)+"WPM: 50" })

	sendKeys(t, sim, tcell.KeyEscape)
	if o := waitChoice(t, done); o != outcomeNext {
		t.Errorf("outcome after escape = %d, want %d", o, outcomeNext)
	}
}

func TestReportKeys(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		oneShot bool
		keys    []interface{}
		want    outcome
	}{
		{"enter", false, []interface{}{tcell.KeyEnter}, outcomeNext},
		{"escape", false, []interface{}{tcell.KeyEscape}, outcomeNext},
		{"r", false, []interface{}{"r"}, outcomeRestart},
		{"C-c", false, []interface{}{tcell.KeyCtrlC}, outcomeQuit},
		{"other keys", false, []interface{}{"x ", tcell.KeyLeft, "r"}, outcomeRestart},
		{"r with -oneshot", true, []interface{}{"r", tcell.KeyEnter}, outcomeNext},
	} {
		v, sim := newTestView(t, defaultViewOptions)
		clock := newFakeClock()
		done := startReport(v, clock, tc.oneShot, report{summary: "WPM: 50"})
		waitForScreenText(t, sim, "WPM: 50", true)

		// Characters typed when the time was up are not meant for the report.
		sendKeys(t, sim, "r")
		resizeScreen(t, sim, 70, 20) //Handled after the key.
		waitFor(t, sim, func() bool { return strings.Contains(screenLine(sim, 8), "WPM: 50") })
		clock.advance(reportGrace)

		sendKeys(t, sim, tc.keys...)
		if o := waitChoice(t, done); o != tc.want {
			t.Errorf("%s: outcome %d, want %d", tc.name, o, tc.want)
		}
	}
}

// The report is shown in the colours of the current theme of the view.
func TestScreenReporter(t *testing.T) {
	t.Parallel()

	v, sim := newTestView(t, defaultViewOptions)
	v.setTheme(theme{testHi, testHi2, testHi3, testHi, testHi, testErrCol, testBg})
	done := startReport(v, newFakeClock(), false, report{summary: "WPM: 50"})

	waitForScreenText(t, sim, "WPM: 50", true)
	if fg, bg, _ := cellColors(sim, 0, 0); fg != testHi || bg != testHi2 {
		t.Errorf("background drawn in (%v, %v), want the colours of the current theme", fg, bg)
	}

	sendKeys(t, sim, tcell.KeyCtrlC)
	waitChoice(t, done)
}

// Printing the results leaves them as they are, so that they can be shared.
func TestWriteResultsKeepsTheResults(t *testing.T) {
	t.Parallel()

	results := []result{{Wpm: 60, Timestamp: 1000}}

	for format := range resultWriters {
		if err := writeResults(&bytes.Buffer{}, results, format); err != nil {
			t.Fatal(err)
		}
		if results[0].Mistakes != nil {
			t.Errorf("%s: the mistakes of the results were changed to %#v", format, results[0].Mistakes)
		}
	}
}

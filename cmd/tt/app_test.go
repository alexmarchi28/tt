package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
	"github.com/alexmarchi28/tt/internal/resource"
	"github.com/alexmarchi28/tt/internal/textgen"
	"github.com/alexmarchi28/tt/internal/typing"
	"github.com/gdamore/tcell"
)

func newTestApp(t *testing.T, s settings) (*app, tcell.SimulationScreen) {
	t.Helper()

	res, _ := newTestResources(t)
	sim := newSimScreen(t)

	s.source.kind = history.Kind{Mode: "words", Source: "test"}
	a, err := newApp(sim, s, appDeps{newTestStore(t), res, time.Now, keptCursor{}})
	if err != nil {
		t.Fatal(err)
	}

	return a, sim
}

// testSequence returns a test generator producing the given texts, one test
// each, and then nil. The number of calls is stored in calls.
func testSequence(calls *int, texts ...string) func() []textgen.Segment {
	return func() []textgen.Segment {
		*calls++
		if *calls > len(texts) {
			return nil
		}

		return []textgen.Segment{{Text: texts[*calls-1]}}
	}
}

func startApp(a *app, testFn func() []textgen.Segment) <-chan int {
	return startSource(a, textgen.Func(testFn))
}

// startSource runs the app in the background on the tests of src. The exit
// code is delivered on the returned channel, -1 for an error.
func startSource(a *app, src textgen.Source) <-chan int {
	done := make(chan int, 1)
	go func() {
		rc, err := a.run(src)
		if err != nil {
			rc = -1
		}
		done <- rc
	}()
	return done
}

func waitExitCode(t *testing.T, done <-chan int) int {
	t.Helper()

	select {
	case rc := <-done:
		return rc
	case <-time.After(testWait):
		t.Fatal("app did not return")
	}

	return -1
}

func TestAppRecordsCompletedTests(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	a, sim := newTestApp(t, opts)
	a.kind = history.Kind{Mode: "words", Source: "test", Seconds: 30, Punct: true}

	var calls int
	done := startApp(a, testSequence(&calls, "zz", "ab", "cd"))
	sendKeys(t, sim, "x", tcell.KeyEscape, "ab", "cx")

	if rc := waitExitCode(t, done); rc != 0 {
		t.Errorf("exit code = %d, want 0", rc)
	}

	if len(a.results) != 2 || a.results[0].Mistakes != nil || !reflect.DeepEqual(a.results[1].Mistakes, []typing.Mistake{{Word: "cd", Typed: "cx"}}) {
		t.Errorf("results = %+v, want two tests with a single mistake in the second", a.results)
	}

	stored, err := a.store.Results()
	if err != nil || len(stored) != 2 {
		t.Fatalf("persisted results = %+v (%v), want 2", stored, err)
	}
	for _, r := range stored {
		if r.Kind != a.kind || r.Duration <= 0 || r.Duration > 5 {
			t.Errorf("persisted result %+v, want the kind of test and its duration", r)
		}
	}

	if ks := a.store.KeyStats(); ks.Chars["a"].Count != 1 || ks.Chars["d"].ErrorRate != 1 {
		t.Errorf("key statistics = %+v, want those of the completed tests", ks)
	}

	// The mistake of the abandoned test is not recorded.
	if mistakes, err := a.store.Mistakes(); err != nil || !reflect.DeepEqual(mistakes, []typing.Mistake{{Word: "cd", Typed: "cx"}}) {
		t.Errorf("stored mistakes = %v (%v), want [{cd cx}]", mistakes, err)
	}
}

func TestAppNavigation(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "ab", "cd", "ef"))
	sendKeys(t, sim, tcell.KeyRight, tcell.KeyRight, tcell.KeyLeft, tcell.KeyLeft, tcell.KeyLeft, "ab", "cd", "ef")

	if rc := waitExitCode(t, done); rc != 0 {
		t.Errorf("exit code = %d, want 0", rc)
	}
	if calls != 4 {
		t.Errorf("tests generated %d times, want 4", calls)
	}
	if len(a.results) != 3 {
		t.Fatalf("got %d results, want 3", len(a.results))
	}
	for _, r := range a.results {
		if r.Mistakes != nil {
			t.Errorf("unexpected mistakes %v, the wrong test was shown", r.Mistakes)
		}
	}
}

// Escape starts a new test of random text, even after going back to a previous
// one, while files and piped text are typed again from the start.
func TestAppEscape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		mode  string
		keys  []interface{}
		calls int
	}{
		{history.ModeWords, []interface{}{"a", tcell.KeyEscape, "cd"}, 2},
		{history.ModeMistakes, []interface{}{"a", tcell.KeyEscape, "cd"}, 2},
		{history.ModeAdaptive, []interface{}{"a", tcell.KeyEscape, "cd"}, 2},
		{history.ModeQuotes, []interface{}{"a", tcell.KeyEscape, "cd"}, 2},
		{history.ModeWords, []interface{}{tcell.KeyRight, tcell.KeyLeft, tcell.KeyEscape, "ef"}, 3},
		{history.ModeWords, []interface{}{"a", tcell.KeyEscape, tcell.KeyLeft, "ab"}, 2},
		{history.ModeFile, []interface{}{"a", tcell.KeyEscape, "ab"}, 1},
		{history.ModeText, []interface{}{"a", tcell.KeyEscape, "ab"}, 1},
	}

	for _, tc := range tests {
		opts := resolveFlags(nil)
		opts.output.noReport = true
		opts.output.oneShot = true
		a, sim := newTestApp(t, opts)
		a.kind = history.Kind{Mode: tc.mode}

		var calls int
		done := startApp(a, testSequence(&calls, "ab", "cd", "ef"))
		sendKeys(t, sim, tc.keys...)

		if rc := waitExitCode(t, done); rc != 0 || calls != tc.calls {
			t.Errorf("%s, %v: exit code %d, %d tests generated, want 0, %d", tc.mode, tc.keys, rc, calls, tc.calls)
		}
		if len(a.results) != 1 || a.results[0].Mistakes != nil {
			t.Errorf("%s, %v: results = %+v, want one test without mistakes", tc.mode, tc.keys, a.results)
		}
	}
}

func TestAppOneShot(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	opts.output.oneShot = true
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "ab", "cd"))
	sendKeys(t, sim, "ab")

	if rc := waitExitCode(t, done); rc != 0 || calls != 1 || len(a.results) != 1 {
		t.Errorf("exit code %d, %d tests generated, %d results, want 0, 1, 1", rc, calls, len(a.results))
	}
}

func TestAppQuit(t *testing.T) {
	t.Parallel()

	a, sim := newTestApp(t, resolveFlags(nil))

	var calls int
	done := startApp(a, testSequence(&calls, "ab"))
	sendKeys(t, sim, "a", tcell.KeyCtrlC)

	if rc := waitExitCode(t, done); rc != 1 || len(a.results) != 0 {
		t.Errorf("exit code %d with %d results, want 1 and none", rc, len(a.results))
	}
}

func TestAppReport(t *testing.T) {
	t.Parallel()

	a, sim := newTestApp(t, resolveFlags(nil))

	var calls int
	done := startApp(a, func() []textgen.Segment {
		calls++
		return []textgen.Segment{{Text: "ab cd", Attribution: "Someone"}}
	})

	sendKeys(t, sim, "xb cd")
	waitForScreenText(t, sim, "Mistakes:    ab", true)
	waitForScreenText(t, sim, "Attribution: Someone", true)
	if text := simulationScreenText(sim); !strings.Contains(text, "WPM:") || !strings.Contains(text, "Accuracy:    75.00%") {
		t.Errorf("unexpected report:\n%s", text)
	}

	// Escape moves on to the next test, C-c in the report quits.
	sendKeys(t, sim, tcell.KeyEscape)
	waitForScreenText(t, sim, "Mistakes:", false)
	sendKeys(t, sim, "ab cd", tcell.KeyCtrlC)

	if rc := waitExitCode(t, done); rc != 1 || calls != 2 || len(a.results) != 2 {
		t.Errorf("exit code %d, %d tests generated, %d results, want 1, 2, 2", rc, calls, len(a.results))
	}
}

func TestAppReflowsText(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	opts.display.maxLineLen = 10
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "the  quick\nbrown fox"))
	waitForScreenText(t, sim, "brown fox", true)

	lines := strings.Split(simulationScreenText(sim), "\n")
	for _, l := range lines {
		if strings.Contains(l, "quick") && strings.Contains(l, "brown") {
			t.Errorf("text was not wrapped at 10 characters: %q", l)
		}
	}

	sendKeys(t, sim, "the quick brown fox")
	waitExitCode(t, done)

	if len(a.results) != 1 || a.results[0].Mistakes != nil {
		t.Errorf("results = %+v, want one test without mistakes", a.results)
	}
}

func TestAppResizeKeepsTheTest(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	opts.display.maxLineLen = 80
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "alpha beta gamma delta"))
	waitForScreenText(t, sim, "beta gamma", true)

	sendKeys(t, sim, "alpha be")
	resizeScreen(t, sim, 20, 25)
	waitForScreenText(t, sim, "gamma delta", true)
	waitForScreenText(t, sim, "beta gamma", false)
	sendKeys(t, sim, "ta gamma delta")
	waitExitCode(t, done)

	if calls != 2 || len(a.results) != 1 || a.results[0].Mistakes != nil {
		t.Errorf("%d tests generated, results = %+v, want 2 and one test without mistakes", calls, a.results)
	}
}

func TestAppRawMode(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	opts.display.reflow = false
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "ab\ncd"))
	sendKeys(t, sim, "abcd")
	waitExitCode(t, done)

	if len(a.results) != 1 || a.results[0].Mistakes != nil {
		t.Errorf("results = %+v, want one test without mistakes", a.results)
	}
}

func TestAppCyclesThemes(t *testing.T) {
	t.Parallel()

	a, sim := newTestApp(t, resolveFlags(nil))

	res, _ := newTestResources(t)
	names := res.List("themes")
	next := names[resource.Index(names, "default")+1]

	var calls int
	done := startApp(a, testSequence(&calls, "ab"))
	sendKeys(t, sim, tcell.KeyCtrlN)
	waitForScreenText(t, sim, "Theme: "+next, true)
	sendKeys(t, sim, tcell.KeyCtrlC)
	waitExitCode(t, done)

	if a.theme != next {
		t.Errorf("theme to remember = %q, want %q", a.theme, next)
	}
}

func TestAppWithoutTheme(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.display.noTheme = true
	a, sim := newTestApp(t, opts)

	var calls int
	done := startApp(a, testSequence(&calls, "ab"))
	sendKeys(t, sim, tcell.KeyCtrlN, tcell.KeyCtrlC)
	waitExitCode(t, done)

	if a.theme != "" || a.typer.cycleTheme != nil {
		t.Errorf("themes should not be used with -notheme, theme to remember %q", a.theme)
	}
}

func TestNewAppAppliesOptions(t *testing.T) {
	t.Parallel()

	opts := resolveFlags([]string{"-noskip", "-nobackspace", "-showwpm", "-showaccuracy", "-nohighlight", "-blind", "-pace", "70", "-raw"})
	a, _ := newTestApp(t, opts)

	ty := a.typer
	if want := (typingRules{noSkip: true, noBackspace: true}); ty.session.rules != want || ty.session.pace != 70 || ty.session.wrap != nil {
		t.Errorf("typer rules %+v, pace %d, wrapping %t, want %+v, 70 and no wrapping", ty.session.rules, ty.session.pace, ty.session.wrap != nil, want)
	}
	if want := (viewOptions{blind: true, showWpm: true, showAccuracy: true}); ty.view.opts != want {
		t.Errorf("view options %+v, want %+v", ty.view.opts, want)
	}
	if a.theme != "default" {
		t.Errorf("theme to remember = %q, want default", a.theme)
	}
}

func TestAppReportsPersonalBest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		previous []history.Result
		want     bool
	}{
		{"first test", nil, false},
		{"beaten", []history.Result{{Wpm: 1, Kind: history.Kind{Mode: "words", Source: "test"}}}, true},
		{"not beaten", []history.Result{{Wpm: 1_000_000_000, Kind: history.Kind{Mode: "words", Source: "test"}}}, false},
		{"other kind of test", []history.Result{{Wpm: 1, Kind: history.Kind{Mode: "quotes", Source: "en"}}}, false},
		{"other variant of the test", []history.Result{{Wpm: 1, Kind: history.Kind{Mode: "words", Source: "test", Punct: true}}}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, sim := newTestApp(t, resolveFlags(nil))
			for _, r := range tc.previous {
				if _, err := a.store.AddResult(r); err != nil {
					t.Fatal(err)
				}
			}

			var calls int
			done := startApp(a, testSequence(&calls, "ab"))
			sendKeys(t, sim, "ab")
			waitForScreenText(t, sim, "WPM:", true)

			if got := strings.Contains(simulationScreenText(sim), "New personal best!"); got != tc.want {
				t.Errorf("personal best shown = %t, want %t:\n%s", got, tc.want, simulationScreenText(sim))
			}

			sendKeys(t, sim, tcell.KeyCtrlC)
			waitExitCode(t, done)
		})
	}
}

func TestAppRecordsTheTimeOfTests(t *testing.T) {
	t.Parallel()

	opts := resolveFlags(nil)
	opts.output.noReport = true
	a, sim := newTestApp(t, opts)
	a.now = func() time.Time { return time.Unix(1700000000, 0) }

	var calls int
	done := startApp(a, testSequence(&calls, "ab"))
	sendKeys(t, sim, "ab")
	waitExitCode(t, done)

	if stored, err := a.store.Results(); err != nil || len(stored) != 1 || stored[0].Timestamp != 1700000000 {
		t.Errorf("saved results = %+v, %v, want the test typed at the time of the clock", stored, err)
	}
	if len(a.results) != 1 || a.results[0].Timestamp != 1700000000 {
		t.Errorf("results = %+v, want the test typed at the time of the clock", a.results)
	}
}

// fakeReporter records the reports shown and makes the given choices, then
// moves on.
type fakeReporter struct {
	reports []report
	choices []outcome
}

func (r *fakeReporter) show(rep report) outcome {
	r.reports = append(r.reports, rep)
	if len(r.reports) > len(r.choices) {
		return outcomeNext
	}

	return r.choices[len(r.reports)-1]
}

func TestAppReportsCompletedTests(t *testing.T) {
	t.Parallel()

	a, sim := newTestApp(t, resolveFlags(nil))
	rep := &fakeReporter{choices: []outcome{outcomeNext, outcomeQuit}}
	a.reporter = rep

	done := startApp(a, func() []textgen.Segment { return []textgen.Segment{{Text: "ab", Attribution: "Someone"}} })
	sendKeys(t, sim, "ab", "ab")

	if rc := waitExitCode(t, done); rc != 1 {
		t.Errorf("exit code = %d, want 1 as the report asked to quit", rc)
	}
	if len(rep.reports) != 2 || rep.reports[0].attribution != "Someone" {
		t.Errorf("reports = %+v, want two reports with the attribution", rep.reports)
	}
}

// The same test can be typed again from its report, unless a single one was
// requested.
func TestAppRepeatsTests(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		oneShot bool
		keys    []interface{}
		calls   int
		results int
	}{
		{false, []interface{}{"ab", "ab", "cd"}, 3, 3},
		{true, []interface{}{"ab"}, 1, 1},
	} {
		opts := resolveFlags(nil)
		opts.output.oneShot = tc.oneShot
		a, sim := newTestApp(t, opts)
		a.reporter = &fakeReporter{choices: []outcome{outcomeRestart}}

		var calls int
		done := startApp(a, testSequence(&calls, "ab", "cd"))
		sendKeys(t, sim, tc.keys...)

		if rc := waitExitCode(t, done); rc != 0 || calls != tc.calls || len(a.results) != tc.results {
			t.Errorf("one shot %t: exit code %d, %d tests generated, %d results, want 0, %d, %d", tc.oneShot, rc, calls, len(a.results), tc.calls, tc.results)
		}
		for _, r := range a.results {
			if r.Mistakes != nil {
				t.Errorf("one shot %t: unexpected mistakes %v, the wrong test was shown", tc.oneShot, r.Mistakes)
			}
		}
	}
}

func TestNewAppReporter(t *testing.T) {
	t.Parallel()

	if a, _ := newTestApp(t, resolveFlags([]string{"-noreport"})); a.reporter != (noReporter{}) {
		t.Errorf("reporter = %#v with -noreport, want none", a.reporter)
	}

	a, _ := newTestApp(t, resolveFlags(nil))
	if r, ok := a.reporter.(screenReporter); !ok || r.view != a.typer.view {
		t.Errorf("reporter = %#v, want the report shown on the screen of the typer", a.reporter)
	}
}

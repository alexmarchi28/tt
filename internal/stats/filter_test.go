package stats

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
	"github.com/alexmarchi28/tt/internal/typing"
)

func isQuotes(k history.Kind) bool { return k.Mode == history.ModeQuotes }

func TestFilterSelect(t *testing.T) {
	t.Parallel()

	quotes := func(r history.Result) history.Result {
		r.Mode = history.ModeQuotes
		return r
	}
	old, recent, other := quotes(resultAt(50, 90, 48*time.Hour)), quotes(resultAt(60, 90, time.Minute)), resultAt(70, 90, time.Minute)
	results := []history.Result{old, other, recent}
	yesterday := statsNow.Add(-24 * time.Hour)

	for _, tc := range []struct {
		name  string
		f     Filter
		want  []history.Result
		label string
	}{
		{"all", Filter{}, results, ""},
		{"kind", Filter{Kind: isQuotes, KindLabel: "quotes"}, []history.Result{old, recent}, "quotes"},
		{"period", Filter{Since: yesterday}, []history.Result{other, recent}, "since 2026-10-09"},
		{"both", Filter{isQuotes, "quotes", yesterday}, []history.Result{recent}, "quotes, since 2026-10-09"},
	} {
		if got := tc.f.Select(results); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		if got := tc.f.String(); got != tc.label {
			t.Errorf("%s: described as %q, want %q", tc.name, got, tc.label)
		}
	}
}

// Days are those of the time zone of now, today being the last one.
func TestParseSince(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		"1":          "2026-10-10",
		"7":          "2026-10-04",
		"2026-01-31": "2026-01-31",
	} {
		got, err := ParseSince(value, statsNow)
		if err != nil || got.Format(time.RFC3339) != want+"T00:00:00+14:00" {
			t.Errorf("ParseSince(%q) = %v, %v, want the start of %s", value, got, err, want)
		}
	}

	for _, value := range []string{"0", "-3", "week", "2026-02-30", "31/01/2026"} {
		if _, err := ParseSince(value, statsNow); err == nil || !strings.HasPrefix(err.Error(), "-since must be ") {
			t.Errorf("ParseSince(%q): %v, want an error", value, err)
		}
	}
}

// Only the averages within the period are shown, and neither the trend nor the
// mistakes, whose tests are unknown.
func TestFormatFiltered(t *testing.T) {
	t.Parallel()

	stored := []history.Result{
		resultAt(40, 80, 40*time.Hour),
		resultAt(50, 90, 30*time.Minute),
		resultAt(60, 100, 10*time.Minute),
	}
	mistakes := []typing.Mistake{{Word: "the", Typed: "teh"}}
	since, _ := ParseSince("3", statsNow)

	got := Format(stored, mistakes, Filter{func(history.Kind) bool { return true }, "words 1000it", since}, statsNow)
	want := "Typing stats: words 1000it, since 2026-10-08\n" +
		"Tests      3\n" +
		"Best       60 wpm (2026-10-10)\n" +
		"Last hour  avg wpm 55.00, avg accuracy 95.00% (2 tests)\n" +
		"Last day   avg wpm 55.00, avg accuracy 95.00% (2 tests)\n" +
		"Period     avg wpm 50.00, avg accuracy 90.00% (3 tests)\n"
	if !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s\nwant it to start with\n%s", got, want)
	}
	if strings.Contains(got, "Most mistyped") || strings.Contains(got, "Trend") {
		t.Errorf("got\n%s\nwant neither the mistakes nor the trend", got)
	}
	//Three days, four cells each.
	chart := "\nProgress (average wpm per day)\n"
	axis := "   └────────────\n    10-08  10-10\n"
	if !strings.Contains(got, chart) || !strings.HasSuffix(got, axis) {
		t.Errorf("got\n%s\nwant the progress since 10-08", got)
	}
}

// The trend is shown if the period includes the two weeks compared.
func TestFormatFilteredTrend(t *testing.T) {
	t.Parallel()

	stored := []history.Result{resultAt(40, 80, 10*24*time.Hour), resultAt(50, 90, time.Minute)}
	for value, want := range map[string]bool{"14": false, "15": true, "30": true} {
		since, _ := ParseSince(value, statsNow)
		if got := Format(stored, nil, Filter{Since: since}, statsNow); strings.Contains(got, "Trend") != want {
			t.Errorf("since %s days: trend shown = %t, want %t:\n%s", value, !want, want, got)
		}
	}
}

func TestProgressSpan(t *testing.T) {
	t.Parallel()

	since := statsNow.AddDate(-2, 0, 0)
	for _, tc := range []struct {
		firstDay int // Days before today of the first result.
		f        Filter
		n, step  int
	}{
		{400, Filter{}, progressDays, 1},
		{0, Filter{Since: since}, 1, 1},
		{9, Filter{Since: since}, 10, 1},
		{59, Filter{Since: since}, 60, 1},
		{60, Filter{Since: since}, 31, 2},
		{364, Filter{Since: since}, 53, 7},
	} {
		results := []history.Result{resultAt(50, 90, time.Minute), resultAt(50, 90, time.Duration(tc.firstDay)*24*time.Hour)}
		if n, step := progressSpan(results, tc.f, statsNow); n != tc.n || step != tc.step {
			t.Errorf("first result %d days ago: %d columns of %d days, want %d of %d", tc.firstDay, n, step, tc.n, tc.step)
		}
	}
}

// Every day of a column counts, the last one being today.
func TestAveragesOfSeveralDays(t *testing.T) {
	t.Parallel()

	const day = 24 * time.Hour
	stored := []history.Result{resultAt(10, 0, 6*day), resultAt(40, 0, 5*day), resultAt(60, 0, 3*day), resultAt(70, 0, 2*day), resultAt(90, 0, time.Minute)}

	got := dailyAverages(stored, 2, 3, statsNow)
	if len(got) != 2 || got[0].wpm != 50 || got[0].count != 2 || got[1].wpm != 80 || got[1].count != 2 {
		t.Errorf("averages = %+v, want 50 and 80 wpm (2 tests each)", got)
	}
	if first, second := got[0].date.Format(dateLayout), got[1].date.Format(dateLayout); first != "2026-10-05" || second != "2026-10-08" {
		t.Errorf("columns start on %s and %s, want 2026-10-05 and 2026-10-08", first, second)
	}
}

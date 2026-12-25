package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
)

// The flags given with -stats choose the kinds of tests they would type.
func TestKindFilter(t *testing.T) {
	t.Parallel()

	kinds := []history.Kind{
		{Mode: "words", Source: "1000en", Words: 50},
		{Mode: "words", Source: "1000en", Seconds: 30, Punct: true},
		{Mode: "words", Source: "1000it", Seconds: 30},
		{Mode: "adaptive", Source: "1000it", Words: 20, Focus: 70},
		{Mode: "mistakes", Words: 50, Numbers: true},
		{Mode: "quotes", Source: "en"},
		{Mode: "file", Source: "book.txt"},
		{}, //Of an older version.
	}

	for _, tc := range []struct {
		args  string
		want  []int // Indexes of kinds.
		label string
	}{
		{"", []int{0, 1, 2, 3, 4, 5, 6, 7}, ""},
		{"-showwpm -w 60", []int{0, 1, 2, 3, 4, 5, 6, 7}, ""},
		{"-words 1000en", []int{0, 1}, "words 1000en"},
		{"-words 1000en -t 30", []int{1}, "words 1000en, 30s"},
		{"-t 30", []int{1, 2}, "30s"},
		{"-t -1", []int{0, 3, 4, 5, 6}, "no time limit"},
		{"-t 30 -n 10", []int{1, 2}, "30s"},
		{"-n 50", []int{0, 4}, "50 words"},
		{"-n 10 -g 2", []int{3}, "20 words"},
		{"-punct", []int{1}, "punctuation"},
		{"-words 1000en -punct=false", []int{0}, "words 1000en, no punctuation"},
		{"-numbers", []int{4}, "numbers"},
		{"-adaptive", []int{3}, "adaptive"},
		{"-adaptive -words 1000it -focus 70", []int{3}, "adaptive 1000it, focus 70%"},
		{"-adaptive -focus 40", nil, "adaptive, focus 40%"},
		{"-mistakes", []int{4}, "mistakes"},
		{"-quotes en", []int{5}, "quotes en"},
		{"-quotes en -punct -n 10", []int{5}, "quotes en"},
		{"dir/book.txt", []int{6}, "file book.txt"},
	} {
		args := append([]string{"-stats"}, strings.Fields(tc.args)...)
		//Whether something is piped to stdin doesn't matter.
		for _, stdinIsTerminal := range []bool{true, false} {
			s, err := resolve(parseFlags(args), stdinIsTerminal)
			if err != nil {
				t.Fatalf("tt %s: %v", strings.Join(args, " "), err)
			}

			var got []int
			for i, k := range kinds {
				if s.filter.Kind == nil || s.filter.Kind(k) {
					got = append(got, i)
				}
			}
			if !reflect.DeepEqual(got, tc.want) || s.filter.KindLabel != tc.label {
				t.Errorf("tt %s: kinds %v as %q, want %v as %q", strings.Join(args, " "), got, s.filter.KindLabel, tc.want, tc.label)
			}
		}
	}
}

func TestCLIFilteredStats(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	now := time.Now().Unix()
	writeFile(t, filepath.Join(home, ".local", "share", "tt", ".results"), fmt.Sprintf(
		`[{"wpm":90,"accuracy":95,"timestamp":%d,"mode":"quotes","source":"en"},{"wpm":60,"accuracy":95,"timestamp":%d,"mode":"quotes","source":"en"},{"wpm":40,"accuracy":85,"timestamp":%d,"mode":"words","source":"1000en","words":50}]`,
		now-100*24*3600, now, now))

	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"-quotes", "en"}, []string{"Typing stats: quotes en\n", "All time   avg wpm 75.00", "(2 tests)"}},
		{[]string{"-quotes", "en", "-since", "30"}, []string{"Typing stats: quotes en, since ", "Period     avg wpm 60.00", "(1 tests)"}},
		{[]string{"-since", "30"}, []string{"Period     avg wpm 50.00", "By test"}},
		{[]string{"-quotes", "it"}, []string{"No saved results: quotes it.\n"}},
	} {
		got := runCLI(t, home, nil, append([]string{"-stats"}, tc.args...)...)
		for _, want := range tc.want {
			if got.code != 0 || !strings.Contains(got.stdout, want) {
				t.Errorf("tt -stats %s = %+v, want %q", strings.Join(tc.args, " "), got, want)
			}
		}
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-stats", "-since", "soon"}, "-since must be a number of days or a date such as 2026-01-31"},
		{[]string{"-since", "7"}, "-since only applies to -stats"},
		{[]string{"-stats", "-quotes", "en", "-words", "1000en"}, "-words and -quotes can't be used together"},
	} {
		if got := runCLI(t, home, nil, tc.args...); got != (cliResult{"", "ERROR: " + tc.want + "\n", 1}) {
			t.Errorf("tt %s = %+v, want %q", strings.Join(tc.args, " "), got, tc.want)
		}
	}
}

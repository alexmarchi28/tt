package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
	"github.com/alexmarchi28/tt/internal/stats"
)

// kindFilter returns the filter of -stats choosing the kinds of tests which the
// flags given would choose without -stats.
func kindFilter(o options) (stats.Filter, error) {
	var f stats.Filter

	//Whatever is piped to stdin is not typed.
	mode, path, err := requestedMode(o, true)
	if err != nil {
		return f, err
	}
	want := resolveSource(o, mode, path).kind

	//Each flag given chooses the kinds having the same property as want.
	var same []func(k history.Kind) bool
	var labels []string
	add := func(given bool, label string, property func(k history.Kind) interface{}) {
		if given {
			same = append(same, func(k history.Kind) bool { return property(k) == property(want) })
			if label != "" {
				labels = append(labels, label)
			}
		}
	}
	either := func(b bool, yes, no string) string {
		if b {
			return yes
		}
		return no
	}

	named := o.wordFile != "" || o.quoteFile != "" || len(o.files) > 0
	name := want.Mode
	if named {
		name += " " + want.Source
	}
	add(named || o.adaptive || o.mistakes, name, func(k history.Kind) interface{} { return k.Mode })
	add(named, "", func(k history.Kind) interface{} { return k.Source })
	add(o.given["t"], either(want.Seconds > 0, fmt.Sprintf("%ds", want.Seconds), "no time limit"), func(k history.Kind) interface{} { return k.Seconds })
	add(o.given["n"] || o.given["g"], either(want.Words > 0, fmt.Sprintf("%d words", want.Words), ""), func(k history.Kind) interface{} { return k.Words })
	add(o.given["punct"] && want.MadeOfWords(), either(want.Punct, "punctuation", "no punctuation"), func(k history.Kind) interface{} { return k.Punct })
	add(o.given["numbers"] && want.MadeOfWords(), either(want.Numbers, "numbers", "no numbers"), func(k history.Kind) interface{} { return k.Numbers })
	add(o.given["focus"], fmt.Sprintf("focus %d%%", want.Focus), func(k history.Kind) interface{} { return k.Focus })

	if len(same) > 0 {
		f.KindLabel = strings.Join(labels, ", ")
		f.Kind = func(k history.Kind) bool {
			if k.Mode == "" { //Saved by an older version, without its kind.
				return false
			}
			for _, s := range same {
				if !s(k) {
					return false
				}
			}
			return true
		}
	}

	return f, nil
}

// printStats prints the statistics about the saved results of the kinds of tests
// and period chosen by f.
func printStats(w io.Writer, st historyStore, f stats.Filter, now time.Time) error {
	stored, err := st.Results()
	if err != nil {
		return err
	}

	if len(stored) == 0 {
		_, err := fmt.Fprintln(w, "No saved results yet.")
		return err
	}

	stored = f.Select(stored)
	if len(stored) == 0 {
		_, err := fmt.Fprintf(w, "No saved results: %s.\n", f)
		return err
	}

	//Mistakes are only an addition to the results, ignore them if they can't be read.
	mistakes, _ := st.Mistakes()

	_, err = fmt.Fprint(w, stats.Format(stored, mistakes, f, now))
	return err
}

// printKeys prints how each key is typed on the given keyboard layout.
func printKeys(w io.Writer, st keyStatsStore, layout string, color bool) error {
	rows, err := stats.KeyboardLayout(layout)
	if err != nil {
		return err
	}

	ks := st.KeyStats()
	if len(ks.Chars) == 0 {
		_, err := fmt.Fprintln(w, "No keystrokes recorded yet.")
		return err
	}

	_, err = fmt.Fprint(w, stats.FormatKeys(ks, rows, color))
	return err
}

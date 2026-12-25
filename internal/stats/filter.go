package stats

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
)

const dateLayout = "2006-01-02"

// Filter chooses the results described by Format. Its zero value chooses all
// of them.
type Filter struct {
	Kind      func(history.Kind) bool // Whether a kind of test is chosen, nil for all of them.
	KindLabel string                  // Describes the kinds chosen.
	Since     time.Time               // The start of the period chosen, zero for all time.
}

// Select returns the results chosen by f.
func (f Filter) Select(results []history.Result) []history.Result {
	if f.Kind != nil {
		results = filterResults(results, func(r history.Result) bool { return f.Kind(r.Kind) })
	}
	if !f.Since.IsZero() {
		results = since(results, f.Since)
	}

	return results
}

// all reports whether every result is chosen.
func (f Filter) all() bool {
	return f.Kind == nil && f.Since.IsZero()
}

// String describes the results chosen, empty for all of them.
func (f Filter) String() string {
	var parts []string
	if f.Kind != nil {
		parts = append(parts, f.KindLabel)
	}
	if !f.Since.IsZero() {
		parts = append(parts, "since "+f.Since.Format(dateLayout))
	}

	return strings.Join(parts, ", ")
}

// covers reports whether the results of the given time up to now are all in
// the period chosen.
func (f Filter) covers(d time.Duration, now time.Time) bool {
	return !now.Add(-d).Before(f.Since)
}

// ParseSince returns the start of the period given to -since: a date, or a
// number of days up to today included.
func ParseSince(value string, now time.Time) (time.Time, error) {
	if days, err := strconv.Atoi(value); err == nil && days > 0 {
		return startOfDay(now).AddDate(0, 0, 1-days), nil
	}

	t, err := time.ParseInLocation(dateLayout, value, now.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("-since must be a number of days or a date such as 2026-01-31")
	}

	return t, nil
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

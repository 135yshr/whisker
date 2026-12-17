// Package workday counts business days: Monday to Friday.
package workday

import "time"

const day = 24 * time.Hour

// Add is the day n business days after start, in UTC: a start on a weekend
// counts from the Friday before it.
func Add(start time.Time, n int) time.Time {
	t := start.UTC()
	// Monday is 0, Sunday 6.
	idx := (int(t.Weekday()) + 6) % 7
	from := idx
	if from > 4 {
		from = 4
	}
	total := from + n
	days := total/5*7 + total%5 - idx
	return t.Add(time.Duration(days) * day)
}

// IsWeekday reports whether t falls on Monday to Friday, in its location.
func IsWeekday(t time.Time) bool {
	wd := t.Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

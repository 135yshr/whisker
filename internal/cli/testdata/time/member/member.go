// Package member keeps the terms of a membership: it starts at a time and
// expires a year later, as time.AddDate counts a year.
package member

import "time"

// ExpiresAt is when a membership that starts at start expires.
func ExpiresAt(start time.Time) time.Time {
	return start.AddDate(1, 0, 0)
}

// IsActive reports whether a membership that expires at expiresAt is still
// active at now.
func IsActive(expiresAt, now time.Time) bool {
	return now.Before(expiresAt)
}

// Moment is the time of the day d of the month m of the year y, at the hour
// h, the minute mi, the second s and the nanosecond ns, in a zone off seconds
// east of UTC.
func Moment(y, m, d, h, mi, s, ns, off int) time.Time {
	return time.Date(y, time.Month(m), d, h, mi, s, ns, time.FixedZone("", off))
}

// At is the time sec seconds and nsec nanoseconds after the Unix epoch, in
// UTC.
func At(sec, nsec int64) time.Time {
	return time.Unix(sec, nsec).UTC()
}

// Shift is the time d nanoseconds after t, or before it when d is negative.
func Shift(t time.Time, d int64) time.Time {
	return t.Add(time.Duration(d))
}

// YMD is the year, the month and the day of t, as a number yyyymmdd.
func YMD(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

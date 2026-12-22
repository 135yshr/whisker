package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

func TestTheCalendarOfTimeIsRead(t *testing.T) {
	t.Parallel()
	src := `import "time"

func ExpiresAt(start time.Time) time.Time { return start.AddDate(1, 0, 0) }

func IsActive(expiresAt, now time.Time) bool { return now.Before(expiresAt) }

func Make(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func Zoned(sec int64) (int, time.Month, int) {
	z := time.FixedZone("JST", 9*60*60)
	t := time.Unix(sec, 0).In(z)
	y, mo, d := t.Date()
	return y + t.Hour(), mo, d + int(t.Weekday())
}

func Span(a, b time.Time) time.Duration { return b.Sub(a).Round(time.Minute) + 2*time.Hour }

func Zero() time.Time {
	var t time.Time
	if t.IsZero() {
		return time.Time{}.Add(time.Second)
	}
	return t
}
`
	r := lib(t, src)
	for _, name := range []string{"ExpiresAt", "IsActive", "Make", "Zoned", "Span", "Zero"} {
		mustRead(t, r, name)
	}
}

func TestWhatOfTimeIsNotTheCalendarIsRefused(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for _, c := range []struct{ body, want string }{
		{"func F() time.Time { return time.Now() }", "a call of time.Now is not read: it reads the clock, which is an effect"},
		{"func F(t time.Time) time.Duration { return time.Since(t) }", "a call of time.Since is not read: it reads the clock"},
		{"func F() int { time.Sleep(1); return 1 }", "a call of time.Sleep is not read: it waits"},
		{"func F(t time.Time) string { return t.Format(time.RFC3339) }", "a call of time.Time.Format is not read: formatting a time is not modeled"},
		{"func F(t time.Time) string { return t.String() }", "a call of time.Time.String is not read"},
		{"func F(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }", "a call of time.Parse is not read: parsing a time is not modeled"},
		{"func F() (*time.Location, error) { return time.LoadLocation(\"Asia/Tokyo\") }", "a call of time.LoadLocation is not read: a named time zone is not modeled"},
		{"func F(t time.Time) time.Time { return t.In(time.Local) }", "time.Local is not read"},
		{"func F(t time.Time) time.Time { return t.Local() }", "a call of time.Time.Local is not read"},
		{"func F(d time.Duration) bool { return d.Hours() > 1 }", "a call of time.Duration.Hours is not read: it gives a floating-point number"},
		{"func F(t time.Time) ([]byte, error) { return t.MarshalJSON() }", "a call of time.Time.MarshalJSON is not read: serializing a time is not modeled"},
		{"func F(a, b time.Time) bool { return a == b }", "comparing two time.Time with == or != is not read"},
		{"func F(a time.Time) bool { return a != time.Time{} }", "comparing two time.Time with == or != is not read"},
		{"func F(t time.Time) bool { return t.Location() == time.UTC }", "comparing two *time.Location is not read"},
		{"func F(t time.Time) bool { return t.Location() == nil }", "comparing a *time.Location with nil is not read"},
		{"func F(t time.Time) time.Time { return t.In(nil) }", "nil given to time.Time.In is not read"},
		{"func F(t *time.Timer) bool { return t.Stop() }", "time.Timer is not read"},
		{"func F(t *time.Time) int { return t.Year() }", "a pointer to a time.Time is not read"},
	} {
		t.Run(c.body, func(t *testing.T) {
			t.Parallel()
			r := lib(t, "import \"time\"\n\n"+c.body+"\n")
			_, rej := r.Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.want) {
				t.Errorf("%s:\n got %v\nwant %q", c.body, rej, c.want)
			}
		})
	}
}

// The calendar is modeled for an int of 64 bits: on a target whose int is
// narrower, a year or a day that Go counts in it wraps where the model's
// does not, so nothing of time is read there, an alias of int included.
func TestTimeIsNotReadWhereIntIsNarrow(t *testing.T) {
	t.Parallel()
	src := "package lib\n\nimport \"time\"\n\ntype I = int\n\n" +
		"func F() int64 {\n\tvar n I = 2147483647\n\tvar z I\n\treturn time.Time{}.AddDate(n, z, z).Unix()\n}\n\n" +
		"func G() time.Time { return time.Unix(9223371974719179008, 0).UTC() }\n"
	r := newReaderArch(t, map[string]string{"lib/lib.go": src}, "386")
	for _, name := range []string{"F", "G"} {
		_, rej := r.Read(libPath, name)
		if rej == nil || !strings.Contains(rej.Error(), "modeled for an int of 64 bits, and this target's int is of 32") {
			t.Errorf("%s on 386: %v", name, rej)
		}
	}
}

// An alias of *time.Location is the type it names.
func TestAnAliasOfALocationIsRead(t *testing.T) {
	t.Parallel()
	mustRead(t, lib(t, "import \"time\"\n\ntype Z = *time.Location\n\nfunc F(sec int64) int {\n\tvar z Z = time.UTC\n\treturn time.Unix(sec, 0).In(z).Hour()\n}\n"), "F")
}

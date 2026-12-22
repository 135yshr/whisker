package verify

import (
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// timeCheck is a term of the time model and what Go says its value is.
type timeCheck struct {
	what, term, want string
}

// evalTime asks z3 for the value of each check's term, and reports every one
// that is not what Go says.
func evalTime(t *testing.T, checks []timeCheck) {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	var script strings.Builder
	script.WriteString(timeScript() + "\n(check-sat)\n")
	for _, c := range checks {
		fmt.Fprintf(&script, "(eval %s)\n", c.term)
	}
	cmd := exec.Command(z3, "-in", "-T:600")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.CombinedOutput()
	answers := readSexps(string(out))
	if err != nil || len(answers) != len(checks)+1 || answers[0].atom != "sat" {
		t.Fatalf("z3 answered %v:\n%s", err, firstLines(string(out), 8))
	}
	bad := 0
	for i, a := range answers[1:] {
		got, ok := modelValueText(a)
		if !ok || got != checks[i].want {
			bad++
			if bad <= 30 {
				t.Errorf("%s: %s is %s, Go says %s", checks[i].what, checks[i].term, got, checks[i].want)
			}
		}
	}
	if bad > 30 {
		t.Errorf("and %d more", bad-30)
	}
}

// modelValueText is an Int or a String the solver gave, as text.
func modelValueText(v sexp) (string, bool) {
	if v.isAtom() {
		if _, err := strconv.ParseInt(v.atom, 10, 64); err == nil {
			return v.atom, true
		}
		if strings.HasPrefix(v.atom, `"`) {
			return stringValue(v)
		}
		return v.atom, false
	}
	if len(v.list) == 2 && v.list[0].atom == "-" && v.list[1].isAtom() {
		return "-" + v.list[1].atom, true
	}
	if s, ok := stringValue(v); ok {
		return s, true
	}
	return fmt.Sprint(v), false
}

func smtInt(x int64) string {
	if x < 0 {
		if x == math.MinInt64 {
			return "(- 9223372036854775808)"
		}
		return fmt.Sprintf("(- %d)", -x)
	}
	return strconv.FormatInt(x, 10)
}

func smtStr(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// internalSec is the seconds of t since year 1, as Time holds them.
func internalSec(t time.Time) int64 {
	return int64(uint64(t.Unix()) + 62135596800)
}

// smtLoc is a location of the model; only UTC and fixed zones are written.
func smtLoc(l *time.Location) string {
	if l == time.UTC {
		return "loc_utc"
	}
	name, off := time.Date(2000, 1, 1, 0, 0, 0, 0, l).Zone()
	return fmt.Sprintf("(loc_fixed %s %s)", smtStr(name), smtInt(int64(off)))
}

func smtTime(t time.Time) string {
	return fmt.Sprintf("(gotime %s %d %s)", smtInt(internalSec(t)), t.Nanosecond(), smtLoc(t.Location()))
}

// sameTime checks the three fields of a time term.
func sameTime(what, term string, want time.Time) []timeCheck {
	return []timeCheck{
		{what + " sec", "(gt_sec " + term + ")", strconv.FormatInt(internalSec(want), 10)},
		{what + " nsec", "(gt_nsec " + term + ")", strconv.Itoa(want.Nanosecond())},
		{what + " loc", fmt.Sprintf("(ite (= (gt_loc %s) %s) 1 0)", term, smtLoc(want.Location())), "1"},
	}
}

// fields checks what the model reads of a time against Go.
func fields(what string, t time.Time) []timeCheck {
	tm := smtTime(t)
	abs := "(t_abs " + tm + ")"
	days := "(t_days " + abs + ")"
	iy, iw := t.ISOWeek()
	i := strconv.Itoa
	return []timeCheck{
		{what + " Year", "(t_year " + days + ")", i(t.Year())},
		{what + " Month", "(t_month " + days + ")", i(int(t.Month()))},
		{what + " Day", "(t_day " + days + ")", i(t.Day())},
		{what + " Hour", "(t_hour " + abs + ")", i(t.Hour())},
		{what + " Minute", "(t_min " + abs + ")", i(t.Minute())},
		{what + " Second", "(t_sec " + abs + ")", i(t.Second())},
		{what + " Weekday", "(t_wday " + days + ")", i(int(t.Weekday()))},
		{what + " YearDay", "(t_yday " + days + ")", i(t.YearDay())},
		{what + " ISOWeek year", "(t_isoyear " + days + ")", i(iy)},
		{what + " ISOWeek week", "(t_isoweek " + days + ")", i(iw)},
		{what + " Unix", "(t_unix " + tm + ")", strconv.FormatInt(t.Unix(), 10)},
		{what + " UnixMilli", "(t_unixmilli " + tm + ")", strconv.FormatInt(t.UnixMilli(), 10)},
		{what + " UnixMicro", "(t_unixmicro " + tm + ")", strconv.FormatInt(t.UnixMicro(), 10)},
		{what + " UnixNano", "(t_unixnano " + tm + ")", strconv.FormatInt(t.UnixNano(), 10)},
		{what + " RFC3339", "(t_rfc3339 " + tm + ")", t.Format(time.RFC3339)},
	}
}

var (
	timeLocs = []*time.Location{
		time.UTC,
		time.FixedZone("JST", 9*3600),
		time.FixedZone("", -(3*3600 + 30*60)),
		time.FixedZone("X", 14*3600),
		time.FixedZone("Y", -12*3600-59*60-59),
	}
	// timeDates are arguments of Date: in range and out, at the ends of
	// months, years and the range of an int64.
	timeDates = [][7]int{
		{2024, 2, 29, 0, 0, 0, 0}, {2023, 2, 29, 12, 0, 0, 0}, {2024, 1, 31, 23, 59, 59, 999999999},
		{2023, 12, 31, 23, 59, 60, 0}, {2000, 2, 29, 1, 2, 3, 4}, {1900, 2, 29, 0, 0, 0, 0},
		{2100, 3, 1, 0, 0, 0, 0}, {1970, 1, 1, 0, 0, 0, 0}, {1969, 12, 31, 23, 59, 59, 999999999},
		{1, 1, 1, 0, 0, 0, 0}, {0, 1, 1, 0, 0, 0, 0}, {0, 2, 29, 0, 0, 0, 0}, {-1, 12, 31, 0, 0, 0, 0},
		{-400, 3, 1, 0, 0, 0, 0}, {-4713, 11, 24, 12, 0, 0, 0}, {9999, 12, 31, 23, 59, 59, 0},
		{10000, 1, 1, 0, 0, 0, 0}, {2024, 13, 1, 0, 0, 0, 0}, {2024, 0, 0, 0, 0, 0, 0},
		{2024, -1, -1, -1, -1, -1, -1}, {2024, 1, 1, 25, 61, 61, 1500000000}, {2024, 25, 400, 0, 0, 0, 0},
		{2021, 1, 3, 0, 0, 0, 0}, {2020, 12, 31, 0, 0, 0, 0}, {2026, 12, 28, 0, 0, 0, 0}, {2027, 1, 1, 0, 0, 0, 0},
		{2024, 2, 29, 0, 0, 0, -1}, {1, 1, 1, 0, 0, 0, -1},
	}
	timeDurations = []time.Duration{
		0, 1, -1, time.Second, -time.Second, 1500 * time.Millisecond, -1500 * time.Millisecond,
		time.Hour, 24 * time.Hour, -24 * time.Hour, 7 * 24 * time.Hour, 365 * 24 * time.Hour,
		math.MaxInt64, math.MinInt64, math.MaxInt64 - 999999999, 999999999, -999999999,
		3*time.Second + 7, 17 * time.Minute, 1000000001,
	}
	timeUnits = []time.Duration{
		-time.Second, 0, 1, 7, 250 * time.Millisecond, time.Second, 2 * time.Second, time.Minute,
		90 * time.Minute, time.Hour, 24 * time.Hour, 7*24*time.Hour + 1, 3, 1000000007, math.MaxInt64,
	}
)

// timeBigDates are the years at the ends of an int64's range: an int holds
// them only where it is of 64 bits, so they are dates only there.
var timeBigDates = [][7]int64{
	{292277026596, 12, 4, 15, 30, 7, 0}, {-292277022399, 1, 1, 0, 0, 0, 0}, {292277026597, 1, 1, 0, 0, 0, 0},
}

func init() {
	if strconv.IntSize != 64 {
		return
	}
	for _, b := range timeBigDates {
		var d [7]int
		for i, v := range b {
			d[i] = int(v)
		}
		timeDates = append(timeDates, d)
	}
}

func dateOf(d [7]int, loc *time.Location) time.Time {
	return time.Date(d[0], time.Month(d[1]), d[2], d[3], d[4], d[5], d[6], loc)
}

func dateTerm(d [7]int, loc *time.Location) string {
	var args []string
	for _, x := range d {
		args = append(args, smtInt(int64(x)))
	}
	return fmt.Sprintf("(t_date %s %s)", strings.Join(args, " "), smtLoc(loc))
}

func TestTheTimeModelsDateIsGos(t *testing.T) {
	t.Parallel()
	var checks []timeCheck
	for _, d := range timeDates {
		for _, loc := range timeLocs {
			what := fmt.Sprintf("Date%v in %v", d, loc)
			want := dateOf(d, loc)
			checks = append(checks, sameTime(what, dateTerm(d, loc), want)...)
			checks = append(checks, fields(what, want)...)
		}
	}
	evalTime(t, checks)
}

func TestTheTimeModelsArithmeticIsGos(t *testing.T) {
	t.Parallel()
	var checks []timeCheck
	var times []time.Time
	for i, d := range timeDates {
		times = append(times, dateOf(d, timeLocs[i%len(timeLocs)]))
	}
	for i, a := range times {
		at := smtTime(a)
		for _, d := range timeDurations {
			what := fmt.Sprintf("%v.Add(%d)", a, int64(d))
			sum := a.Add(d)
			checks = append(checks, sameTime(what, fmt.Sprintf("(t_add %s %s)", at, smtInt(int64(d))), sum)...)
			checks = append(checks, fields(what, sum)...)
		}
		for _, b := range times {
			bt := smtTime(b)
			what := fmt.Sprintf("%v and %v", a, b)
			checks = append(checks,
				timeCheck{what + " Sub", fmt.Sprintf("(t_sub %s %s)", at, bt), strconv.FormatInt(int64(a.Sub(b)), 10)},
				timeCheck{what + " Compare", fmt.Sprintf("(t_cmp %s %s)", at, bt), strconv.Itoa(a.Compare(b))},
				timeCheck{what + " Before", fmt.Sprintf("(ite (t_before %s %s) 1 0)", at, bt), boolText(a.Before(b))},
				timeCheck{what + " Equal", fmt.Sprintf("(ite (t_equal %s %s) 1 0)", at, bt), boolText(a.Equal(b))},
			)
		}
		for _, u := range timeUnits {
			what := fmt.Sprintf("%v by %d", a, int64(u))
			checks = append(checks, sameTime(what+" Truncate", fmt.Sprintf("(t_trunc %s %s)", at, smtInt(int64(u))), a.Truncate(u))...)
			checks = append(checks, sameTime(what+" Round", fmt.Sprintf("(t_round %s %s)", at, smtInt(int64(u))), a.Round(u))...)
		}
		for _, ymd := range [][3]int{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {-1, 0, 0}, {0, -13, 0}, {0, 0, -366}, {4, 0, 0}, {100, 1, 1}} {
			what := fmt.Sprintf("%v.AddDate%v", a, ymd)
			got := a.AddDate(ymd[0], ymd[1], ymd[2])
			checks = append(checks, sameTime(what, fmt.Sprintf("(t_adddate %s %s %s %s)", at, smtInt(int64(ymd[0])), smtInt(int64(ymd[1])), smtInt(int64(ymd[2]))), got)...)
		}
		_ = i
	}
	evalTime(t, checks)
}

func TestTheTimeModelsDurationIsGos(t *testing.T) {
	t.Parallel()
	var checks []timeCheck
	for _, d := range timeDurations {
		ds := smtInt(int64(d))
		checks = append(checks, timeCheck{fmt.Sprintf("Duration(%d).Abs", int64(d)), "(d_abs " + ds + ")", strconv.FormatInt(int64(d.Abs()), 10)})
		for _, m := range timeUnits {
			what := fmt.Sprintf("Duration(%d) by %d", int64(d), int64(m))
			ms := smtInt(int64(m))
			checks = append(checks,
				timeCheck{what + " Truncate", fmt.Sprintf("(d_trunc %s %s)", ds, ms), strconv.FormatInt(int64(d.Truncate(m)), 10)},
				timeCheck{what + " Round", fmt.Sprintf("(d_round %s %s)", ds, ms), strconv.FormatInt(int64(d.Round(m)), 10)},
			)
		}
	}
	evalTime(t, checks)
}

func TestTheTimeModelsUnixIsGos(t *testing.T) {
	t.Parallel()
	var checks []timeCheck
	for _, sec := range []int64{0, 1, -1, 1700000000, -62135596800, -62135596801, math.MaxInt64, math.MinInt64, 253402300799} {
		for _, nsec := range []int64{0, 1, 999999999, 1000000000, -1, -1000000001, 3000000000, math.MaxInt64, math.MinInt64} {
			got := time.Unix(sec, nsec)
			what := fmt.Sprintf("Unix(%d, %d)", sec, nsec)
			term := fmt.Sprintf("(t_ofunix %s %s)", smtInt(sec), smtInt(nsec))
			checks = append(checks,
				timeCheck{what + " sec", "(gt_sec " + term + ")", strconv.FormatInt(internalSec(got), 10)},
				timeCheck{what + " nsec", "(gt_nsec " + term + ")", strconv.Itoa(got.Nanosecond())},
				timeCheck{what + " loc", "(ite (= (gt_loc " + term + ") loc_local) 1 0)", "1"},
			)
		}
	}
	evalTime(t, checks)
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

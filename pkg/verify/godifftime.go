package verify

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// A time handed to the comparison program is an *rt.List of its seconds
// since year 1, its nanoseconds and its location; a location is an *rt.List
// of its kind (U, L, N or F) and, for F, its name and offset. Both are
// written as tokens the program reads: T(seconds,nanoseconds,location), and
// U, L, N or F"name":offset.
//
// The program runs with TZ empty, so its Local is UTC; the model's Local is
// any zone, and is compared as UTC (timeLocalAsUTC).

// timeLocalAsUTC are the definitions that make the model's Local UTC, in
// place of the declarations that leave it any zone.
var timeLocalAsUTC = map[string]string{
	"(declare-fun t_loff (Int) Int)":     "(define-fun t_loff ((x Int)) Int 0)",
	"(declare-fun t_lname (Int) String)": `(define-fun t_lname ((x Int)) String "UTC")`,
	"(declare-fun t_ldate (Int) Int)":    "(define-fun t_ldate ((x Int)) Int 0)",
}

// localAsUTC writes the model's Local as UTC in the script head.
func localAsUTC(head string) string {
	for decl, def := range timeLocalAsUTC {
		head = strings.Replace(head, decl+"\n", def+"\n", 1)
	}
	return head
}

// timeZones are the fixed zones times are drawn in: a name or none, at the
// edges of the offsets Go writes and between.
var timeZones = []rt.Value{
	locValue("F", "JST", 9*3600), locValue("F", "", -(3*3600 + 30*60)), locValue("F", "X", 14*3600),
	locValue("F", "", -12*3600), locValue("F", "Y", 45), locValue("F", "UTC", 0),
}

func locValue(kind, name string, off int) rt.Value {
	if kind != "F" {
		return rt.NewList(rt.NewString(kind))
	}
	return rt.NewList(rt.NewString(kind), rt.NewString(name), rt.NewInt(int64(off)))
}

func timeValue(sec, nsec int64, loc rt.Value) rt.Value {
	return rt.NewList(rt.NewInt(sec), rt.NewInt(nsec), loc)
}

// timeEdges are the times a run meets first: the zero time, the Unix
// epoch, a February 29, the turn of a year in a zone, the year 0 and
// before, and the ends of an int64.
var timeEdges = []rt.Value{
	timeValue(0, 0, locValue("U", "", 0)),
	timeValue(62135596800, 0, locValue("U", "", 0)),
	timeValue(63844761600, 0, locValue("U", "", 0)),
	timeValue(63871199999, 999999999, timeZones[0]),
	timeValue(-86400*366, 1, timeZones[1]),
	timeValue(math.MaxInt64, 999999999, locValue("U", "", 0)),
	timeValue(math.MinInt64, 0, locValue("U", "", 0)),
	timeValue(63844761600, 0, locValue("L", "", 0)),
}

// timeGen generates times: the edges, then times of the years -1000 to
// 11000 to the second or the nanosecond, now and then one of any int64
// second, in UTC, Local or a fixed zone.
func timeGen() rttesting.Gen {
	return rttesting.Gen{
		Name: "time.Time",
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i < len(timeEdges) {
				return timeEdges[i]
			}
			var sec int64
			if r.IntN(10) == 0 {
				sec = int64(r.Uint64())
			} else {
				sec = -1001*31556952 + r.Int64N(12002*31556952)
			}
			var nsec int64
			if r.IntN(2) == 0 {
				nsec = r.Int64N(1000000000)
			}
			return timeValue(sec, nsec, locGenerate(r, false))
		},
		Shrink: func(rt.Value) []rt.Value { return nil },
	}
}

// locGenerate draws a location: UTC, Local, a fixed zone, and with
// orNil nil.
func locGenerate(r *rand.Rand, orNil bool) rt.Value {
	switch n := r.IntN(8); {
	case orNil && n == 0:
		return locValue("N", "", 0)
	case n < 3:
		return locValue("U", "", 0)
	case n == 3:
		return locValue("L", "", 0)
	}
	return timeZones[r.IntN(len(timeZones))]
}

// locGen generates locations, nil among them.
func locGen() rttesting.Gen {
	return rttesting.Gen{
		Name: "*time.Location",
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i == 0 {
				return locValue("U", "", 0)
			}
			return locGenerate(r, true)
		},
		Shrink: func(rt.Value) []rt.Value { return nil },
	}
}

// locParts are the kind, the name and the offset of a location value.
func locParts(v rt.Value) (kind, name string, off int64, ok bool) {
	l, isList := v.(*rt.List)
	if !isList || len(l.Items) == 0 {
		return "", "", 0, false
	}
	k, isStr := l.Items[0].(*rt.String)
	if !isStr {
		return "", "", 0, false
	}
	if k.Val != "F" {
		return k.Val, "", 0, len(l.Items) == 1
	}
	if len(l.Items) != 3 {
		return "", "", 0, false
	}
	nm, ok1 := l.Items[1].(*rt.String)
	o, ok2 := l.Items[2].(*rt.Int)
	if !ok1 || !ok2 {
		return "", "", 0, false
	}
	return "F", nm.Val, o.Val, true
}

// timeParts are the seconds, the nanoseconds and the location of a time.
func timeParts(v rt.Value) (sec, nsec int64, loc rt.Value, ok bool) {
	l, isList := v.(*rt.List)
	if !isList || len(l.Items) != 3 {
		return 0, 0, nil, false
	}
	s, ok1 := l.Items[0].(*rt.Int)
	n, ok2 := l.Items[1].(*rt.Int)
	if !ok1 || !ok2 {
		return 0, 0, nil, false
	}
	return s.Val, n.Val, l.Items[2], true
}

// locToken writes a location value as the program reads it.
func locToken(v rt.Value) string {
	kind, name, off, ok := locParts(v)
	if !ok {
		return goValue(v)
	}
	if kind == "F" {
		return "F" + quoteToken(name) + ":" + strconv.FormatInt(off, 10)
	}
	return kind
}

// timeToken writes a time value as the program reads it.
func timeToken(v rt.Value) string {
	sec, nsec, loc, ok := timeParts(v)
	if !ok {
		return goValue(v)
	}
	return fmt.Sprintf("T(%d,%d,%s)", sec, nsec, locToken(loc))
}

// smtLocValue writes a location value as a term.
func smtLocValue(v rt.Value) string {
	kind, name, off, _ := locParts(v)
	switch kind {
	case "U":
		return "loc_utc"
	case "L":
		return "loc_local"
	case "F":
		return fmt.Sprintf("(loc_fixed %s %s)", stringLit(name), smtIntLit(off))
	}
	return "loc_nil"
}

// smtTimeValue writes a time value as a term.
func smtTimeValue(v rt.Value) string {
	sec, nsec, loc, _ := timeParts(v)
	return fmt.Sprintf("(gotime %s %s %s)", smtIntLit(sec), smtIntLit(nsec), smtLocValue(loc))
}

// smtIntLit writes an integer of the solver's.
func smtIntLit(x int64) string {
	if x >= 0 {
		return strconv.FormatInt(x, 10)
	}
	return "(- " + strings.TrimPrefix(strconv.FormatInt(x, 10), "-") + ")"
}

// modelInt reads an integer of the solver's: a numeral or its negation.
func modelInt(v sexp) (string, bool) {
	v = unwrapAs(expandLets(v))
	if v.isAtom() {
		if _, err := strconv.ParseUint(v.atom, 10, 64); err == nil || isDigits(v.atom) {
			return v.atom, true
		}
		return "", false
	}
	if len(v.list) == 2 && v.list[0].atom == "-" && v.list[1].isAtom() && isDigits(v.list[1].atom) {
		return "-" + v.list[1].atom, true
	}
	return "", false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// modelLocToken writes a location the solver gave as a token.
func modelLocToken(v sexp) string {
	v = unwrapAs(expandLets(v))
	if v.isAtom() {
		switch v.atom {
		case "loc_utc":
			return "U"
		case "loc_local":
			return "L"
		case "loc_nil":
			return "N"
		}
	} else if len(v.list) == 3 && v.list[0].atom == "loc_fixed" {
		name, ok1 := stringValue(unwrapAs(expandLets(v.list[1])))
		off, ok2 := modelInt(v.list[2])
		if ok1 && ok2 {
			return "F" + quoteToken(name) + ":" + off
		}
	}
	return "(a location the solver did not write out)"
}

// modelTimeToken writes a time the solver gave as a token.
func modelTimeToken(v sexp) string {
	v = unwrapAs(expandLets(v))
	if !v.isAtom() && len(v.list) == 4 && v.list[0].atom == "gotime" {
		sec, ok1 := modelInt(v.list[1])
		nsec, ok2 := modelInt(v.list[2])
		if ok1 && ok2 {
			return fmt.Sprintf("T(%s,%s,%s)", sec, nsec, modelLocToken(v.list[3]))
		}
	}
	return "(a time the solver did not write out)"
}

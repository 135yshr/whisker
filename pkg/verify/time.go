package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The calendar of the package time is modeled by timelib.go: a call of one
// of its functions or methods the reader read (see goreader/time.go) is a
// Std, translated here. A Go integer is a bit vector and the model works on
// the solver's integers: an argument is read as the number it is, and a
// result, which the model computes as Go does, wrapping where Go wraps, is
// written back in the bits of its type.
//
// A time.Time crosses to Whisker as the String time.RFC3339 writes of it,
// and the String keeps the time it was read from (see rt.Origin): handed
// back to Go, it is that time again, to the nanosecond, in its location. So
// a String read from a Go time is known here by its term, with the time it
// came from (timeOrigins); one that is not, which the bridge would parse, is
// refused where it is handed to a time.Time, as parsing is not modeled.

// timeSort is a time.Time, and locSort a *time.Location (see timeDatatypes).
// Their fields are the model's own, and are not read as a struct's.
var (
	timeSort = sort{data: &dataSort{name: "GoTime", same: "go:time", base: "GoTime", show: "time.Time",
		variants: []variantSort{{name: "time", show: "time.Time", ctor: "gotime"}}}}
	locSort = sort{data: &dataSort{name: "GoLoc", same: "go:loc", base: "GoLoc", show: "*time.Location",
		variants: []variantSort{{name: "nil", show: "nil", ctor: "loc_nil"}}}}
)

// isTimeSort reports whether s is a time.Time's or a *time.Location's.
func isTimeSort(s sort) bool {
	return s.data != nil && (s.data.same == "go:time" || s.data.same == "go:loc")
}

// holdsTime reports whether a time or a location is anywhere in s.
func holdsTime(s sort) bool {
	return holdsTimeSeen(s, map[*dataSort]bool{})
}

func holdsTimeSeen(s sort, seen map[*dataSort]bool) bool {
	switch {
	case isTimeSort(s):
		return true
	case s.isList():
		return holdsTimeSeen(*s.elem, seen)
	case s.isDict():
		return holdsTimeSeen(*s.dict, seen)
	case s.data != nil:
		if seen[s.data] {
			return false
		}
		seen[s.data] = true
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if holdsTimeSeen(f.sort, seen) {
					return true
				}
			}
		}
	}
	for _, e := range s.elems {
		if holdsTimeSeen(e, seen) {
			return true
		}
	}
	return false
}

// useTime puts the model's datatypes and library in the script, once.
func (t *translator) useTime() {
	if t.declared["GoTime"] {
		return
	}
	t.declared["GoTime"] = true
	t.declared["GoLoc"] = true
	t.usesStrings = true
	t.datatypes = append(t.datatypes, timeDatatypes...)
	t.funs = append(t.funs, timeLibrary()...)
}

// gint is the number the Go integer v stands for.
func gint(v val) string { return intOf(v.term, v.sort) }

// goBits is the number x, which fits, in the bits of the sort s.
func goBits(x string, s sort) string {
	return fmt.Sprintf("((_ int2bv %d) %s)", s.bits, x)
}

// stdTime translates a function or a method of the package time.
func (t *translator) stdTime(fr *goFrame, e *goreader.Std, args []val, res []sort) ([]string, error) {
	t.useTime()
	need := func(n int) error {
		if len(args) != n {
			return unsup("%s: time.%s is given %d values, modeled with %d", e.At, e.Name, len(args), n)
		}
		for _, a := range args {
			if !isTimeSort(a.sort) && !a.sort.isStr && !a.sort.isInt() {
				return unsup("%s: a value given to time.%s is not of the sort it is modeled with", e.At, e.Name)
			}
		}
		return nil
	}
	a := func(i int) string { return args[i].term }
	n := func(i int) string { return gint(args[i]) }
	out := func(i int, x string) string { return goBits(x, res[i]) }
	abs := func() string { return fmt.Sprintf("(t_abs %s)", a(0)) }
	days := func() string { return fmt.Sprintf("(t_days %s)", abs()) }
	where := fmt.Sprintf("%s (in %s)", e.At, fr.f.Qualified)
	switch e.Name {
	case "UTC":
		if len(args) == 0 {
			return []string{"loc_utc"}, nil
		}
		if err := need(1); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(gotime (gt_sec %s) (gt_nsec %s) loc_utc)", a(0), a(0))}, nil
	case "Time{}":
		return []string{"(gotime 0 0 loc_utc)"}, nil
	case "nil":
		return []string{"loc_nil"}, nil
	case "FixedZone":
		if err := need(2); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(loc_fixed %s %s)", a(0), n(1))}, nil
	case "Date":
		if err := need(8); err != nil {
			return nil, err
		}
		t.goObligation("panic", "the location given to time.Date at "+where+" is not nil",
			fmt.Sprintf("(= %s loc_nil)", a(7)))
		return []string{fmt.Sprintf("(t_date %s %s %s %s %s %s %s %s)", n(0), n(1), n(2), n(3), n(4), n(5), n(6), a(7))}, nil
	case "Unix":
		if err := need(2); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(t_ofunix %s %s)", n(0), n(1))}, nil
	case "UnixMilli":
		if err := need(1); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(t_ofunix (t_quo %s 1000) (* (t_rem %s 1000) 1000000))", n(0), n(0))}, nil
	case "UnixMicro":
		if err := need(1); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(t_ofunix (t_quo %s 1000000) (* (t_rem %s 1000000) 1000))", n(0), n(0))}, nil
	case "Duration.Milliseconds", "Duration.Microseconds", "Duration.Nanoseconds":
		if err := need(1); err != nil {
			return nil, err
		}
		div := map[string]string{"Duration.Milliseconds": "1000000", "Duration.Microseconds": "1000", "Duration.Nanoseconds": "1"}[e.Name]
		return []string{out(0, fmt.Sprintf("(t_quo %s %s)", n(0), div))}, nil
	case "Duration.Truncate", "Duration.Round":
		if err := need(2); err != nil {
			return nil, err
		}
		f := map[string]string{"Duration.Truncate": "d_trunc", "Duration.Round": "d_round"}[e.Name]
		return []string{out(0, fmt.Sprintf("(%s %s %s)", f, n(0), n(1)))}, nil
	case "Duration.Abs":
		if err := need(1); err != nil {
			return nil, err
		}
		return []string{out(0, fmt.Sprintf("(d_abs %s)", n(0)))}, nil
	}
	if len(args) == 0 || !args[0].sort.equal(timeSort) {
		return nil, unsup("%s: time.%s is not modeled", e.At, e.Name)
	}
	switch e.Name {
	case "Time.Add":
		if err := need(2); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(t_add %s %s)", a(0), n(1))}, nil
	case "Time.AddDate":
		if err := need(4); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(t_adddate %s %s %s %s)", a(0), n(1), n(2), n(3))}, nil
	case "Time.Sub":
		if err := need(2); err != nil {
			return nil, err
		}
		return []string{out(0, fmt.Sprintf("(t_sub %s %s)", a(0), a(1)))}, nil
	case "Time.Truncate", "Time.Round":
		if err := need(2); err != nil {
			return nil, err
		}
		f := map[string]string{"Time.Truncate": "t_trunc", "Time.Round": "t_round"}[e.Name]
		return []string{fmt.Sprintf("(%s %s %s)", f, a(0), n(1))}, nil
	case "Time.Before", "Time.After", "Time.Equal", "Time.Compare":
		if err := need(2); err != nil {
			return nil, err
		}
		switch e.Name {
		case "Time.Before":
			return []string{fmt.Sprintf("(t_before %s %s)", a(0), a(1))}, nil
		case "Time.After":
			return []string{fmt.Sprintf("(t_before %s %s)", a(1), a(0))}, nil
		case "Time.Equal":
			return []string{fmt.Sprintf("(t_equal %s %s)", a(0), a(1))}, nil
		}
		return []string{out(0, fmt.Sprintf("(t_cmp %s %s)", a(0), a(1)))}, nil
	case "Time.In":
		if err := need(2); err != nil {
			return nil, err
		}
		t.goObligation("panic", "the location given to time.Time.In at "+where+" is not nil",
			fmt.Sprintf("(= %s loc_nil)", a(1)))
		return []string{fmt.Sprintf("(gotime (gt_sec %s) (gt_nsec %s) %s)", a(0), a(0), a(1))}, nil
	}
	if err := need(1); err != nil {
		return nil, err
	}
	switch e.Name {
	case "Time.IsZero":
		return []string{fmt.Sprintf("(and (= (gt_sec %s) 0) (= (gt_nsec %s) 0))", a(0), a(0))}, nil
	case "Time.UTC":
		return []string{fmt.Sprintf("(gotime (gt_sec %s) (gt_nsec %s) loc_utc)", a(0), a(0))}, nil
	case "Time.Location":
		return []string{fmt.Sprintf("(gt_loc %s)", a(0))}, nil
	case "Time.Zone":
		return []string{fmt.Sprintf("(t_zname %s)", a(0)), out(1, fmt.Sprintf("(t_off %s)", a(0)))}, nil
	case "Time.Year":
		return []string{out(0, fmt.Sprintf("(t_year %s)", days()))}, nil
	case "Time.Month":
		return []string{out(0, fmt.Sprintf("(t_month %s)", days()))}, nil
	case "Time.Day":
		return []string{out(0, fmt.Sprintf("(t_day %s)", days()))}, nil
	case "Time.Weekday":
		return []string{out(0, fmt.Sprintf("(t_wday %s)", days()))}, nil
	case "Time.YearDay":
		return []string{out(0, fmt.Sprintf("(t_yday %s)", days()))}, nil
	case "Time.Hour":
		return []string{out(0, fmt.Sprintf("(t_hour %s)", abs()))}, nil
	case "Time.Minute":
		return []string{out(0, fmt.Sprintf("(t_min %s)", abs()))}, nil
	case "Time.Second":
		return []string{out(0, fmt.Sprintf("(t_sec %s)", abs()))}, nil
	case "Time.Nanosecond":
		return []string{out(0, fmt.Sprintf("(gt_nsec %s)", a(0)))}, nil
	case "Time.Date":
		d := days()
		return []string{out(0, "(t_year "+d+")"), out(1, "(t_month "+d+")"), out(2, "(t_day "+d+")")}, nil
	case "Time.Clock":
		x := abs()
		return []string{out(0, "(t_hour "+x+")"), out(1, "(t_min "+x+")"), out(2, "(t_sec "+x+")")}, nil
	case "Time.ISOWeek":
		d := days()
		return []string{out(0, "(t_isoyear "+d+")"), out(1, "(t_isoweek "+d+")")}, nil
	case "Time.Unix":
		return []string{out(0, fmt.Sprintf("(t_unix %s)", a(0)))}, nil
	case "Time.UnixMilli":
		return []string{out(0, fmt.Sprintf("(t_unixmilli %s)", a(0)))}, nil
	case "Time.UnixMicro":
		return []string{out(0, fmt.Sprintf("(t_unixmicro %s)", a(0)))}, nil
	case "Time.UnixNano":
		return []string{out(0, fmt.Sprintf("(t_unixnano %s)", a(0)))}, nil
	}
	return nil, unsup("%s: time.%s is not modeled", e.At, e.Name)
}

// timeToWhisker is the String the bridge makes of the Go time r: what
// time.RFC3339 writes of it, remembered with the time it came from.
func (t *translator) timeToWhisker(r val) val {
	t.useTime()
	g := r.term
	if !isAtom(g) {
		g = t.define("go_time", r).term
	}
	term := fmt.Sprintf("(t_rfc3339 %s)", g)
	if t.timeOrigins == nil {
		t.timeOrigins = map[string]string{}
	}
	t.timeOrigins[term] = g
	return val{term: term, sort: stringSort}
}

// withoutOrigin is v, or each element of it, under a name of its own that
// keeps no time it was read from.
func (t *translator) withoutOrigin(v val) val {
	if v.sort.isTuple() {
		out := v
		out.elems = make([]val, len(v.elems))
		for i, e := range v.elems {
			out.elems[i] = t.withoutOrigin(e)
		}
		return out
	}
	if _, ok := t.timeOrigins[v.term]; !ok {
		return v
	}
	d := t.define("go_str", v)
	delete(t.timeOrigins, d.term)
	return d
}

// bindOrigin notes that name, bound to term, is the String read from the
// Go time term was read from, where the compiled binding keeps that time: a
// binding of the String a Go call gave holds the value the bridge made,
// origin and all. A binding of a name is not followed: the compiled copy of a
// typed String is a Go string, which has lost the time.
func (t *translator) bindOrigin(name, term string) {
	if !strings.HasPrefix(term, "(t_rfc3339 ") {
		return
	}
	if g, ok := t.timeOrigins[term]; ok {
		t.timeOrigins[name] = g
	}
}

// forgetOrigin is v, a value under a name of its own (or a tuple of such),
// no longer known to be read from a Go time. A Whisker function's String
// result is a Go string in the compiled program (rt.AsString), which drops
// the time it was read from: handed on to Go, it is parsed again. The model
// hands the time on through none of a function's or a lambda's parameters
// and results, which is the safe side of that.
func (t *translator) forgetOrigin(v val) val {
	if v.sort.isTuple() {
		for _, e := range v.elems {
			t.forgetOrigin(e)
		}
		return v
	}
	delete(t.timeOrigins, v.term)
	return v
}

// timeOrigin is the Go time a Whisker String was read from, when it is
// known to have been read from one.
func (t *translator) timeOrigin(term string) (string, bool) {
	g, ok := t.timeOrigins[term]
	return g, ok
}

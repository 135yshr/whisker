package goreader

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Of the package time, the calendar is read: making a time, adding to it,
// comparing two, and taking one apart, in UTC, in a zone of a fixed offset,
// or in the zone time.Unix gives (Local). verify models it (see
// pkg/verify/timelib.go), as Go 1.27's time.go computes it. A call gives a
// Std of the package time, named after the function, or after the type and
// the method (Time.Add, Duration.Round), with the receiver as the first of
// Args. A time.Time is a TimeKind and a *time.Location a LocationKind;
// Duration, Month and Weekday are the integers they are.
//
// What reads the clock or waits is an effect, and is not read, so that a
// function that calls it is not pure: Now, Since, Until, Sleep and the
// timers. Formatting and parsing, named zones (time.Local, LoadLocation) and
// what gives a float are refused, each with its reason.

// timeFuncs are the functions of time that are read, and timeMethods the
// methods, by type.
var (
	timeFuncs   = []string{"Date", "Unix", "UnixMilli", "UnixMicro", "FixedZone"}
	timeMethods = map[string][]string{
		"Time": {
			"Add", "AddDate", "Sub", "Truncate", "Round", "Before", "After", "Equal", "Compare", "IsZero",
			"Year", "Month", "Day", "Hour", "Minute", "Second", "Nanosecond", "Weekday", "YearDay",
			"Date", "Clock", "ISOWeek", "Unix", "UnixMilli", "UnixMicro", "UnixNano",
			"In", "UTC", "Location", "Zone",
		},
		"Duration": {"Milliseconds", "Microseconds", "Nanoseconds", "Truncate", "Round", "Abs"},
	}
)

// timeEffects are the functions of time that read the clock or wait.
var timeEffects = map[string]string{
	"Now":       "it reads the clock",
	"Since":     "it reads the clock",
	"Until":     "it reads the clock",
	"Sleep":     "it waits",
	"After":     "it makes a timer",
	"Tick":      "it makes a ticker",
	"NewTimer":  "it makes a timer",
	"NewTicker": "it makes a ticker",
	"AfterFunc": "it makes a timer",
}

// timeRefused says why a function or method of time is not read.
var timeRefused = map[string]string{
	"Parse":                  "parsing a time is not modeled",
	"ParseInLocation":        "parsing a time is not modeled",
	"ParseDuration":          "parsing a duration is not modeled",
	"LoadLocation":           "a named time zone is not modeled: of zones, only time.UTC and time.FixedZone are",
	"LoadLocationFromTZData": "a named time zone is not modeled: of zones, only time.UTC and time.FixedZone are",
	"Time.Format":            "formatting a time is not modeled",
	"Time.AppendFormat":      "formatting a time is not modeled",
	"Time.String":            "formatting a time is not modeled",
	"Time.GoString":          "formatting a time is not modeled",
	"Time.Local":             "the local zone is read only as what time.Unix gives",
	"Time.ZoneBounds":        "the bounds of a zone are not modeled",
	"Duration.String":        "formatting a duration is not modeled",
	"Duration.Hours":         "it gives a floating-point number",
	"Duration.Minutes":       "it gives a floating-point number",
	"Duration.Seconds":       "it gives a floating-point number",
	"Month.String":           "formatting a month is not modeled",
	"Weekday.String":         "formatting a weekday is not modeled",
	"Location.String":        "the name of a location is not modeled",
}

// timeSerial are the methods of Time that serialize it, which are refused.
var timeSerial = []string{
	"MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText", "AppendText",
	"MarshalBinary", "UnmarshalBinary", "AppendBinary", "GobEncode", "GobDecode",
}

// timeType reads the type t, when it is one of the package time: a Time or
// a *Location, or why it is not read. Duration, Month and Weekday are the
// integers they are, and answered as neither.
func timeType(t types.Type) (kind Kind, why string) {
	ptr := false
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t, ptr = p.Elem(), true
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != "time" {
		return 0, ""
	}
	switch name := n.Obj().Name(); {
	case name == "Time" && !ptr:
		return TimeKind, ""
	case name == "Location" && ptr:
		return LocationKind, ""
	case name == "Duration" || name == "Month" || name == "Weekday":
		return 0, ""
	case ptr && name == "Time":
		return 0, "a pointer to a time.Time is not read"
	default:
		return 0, fmt.Sprintf("time.%s is not read: of the package time, only Time, *Location, Duration, Month and Weekday are", name)
	}
}

// timeVar reads a variable of the package time: time.UTC.
func (t *fn) timeVar(pos token.Pos, v *types.Var) Expr {
	if v.Name() != "UTC" {
		if v.Name() == "Local" {
			t.reject(pos, "time.Local is not read: the local zone is read only as what time.Unix gives")
		}
		t.reject(pos, "time.%s is not read", v.Name())
	}
	ty := t.convert(pos, v.Type())
	return &Std{Pkg: "time", Name: "UTC", T: []Type{ty}, At: t.pos(pos)}
}

// timeEffect rejects call when it is of a function of time that is an
// effect, saying so.
func (t *fn) timeEffect(call *ast.CallExpr) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	fo, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	if !ok || fo.Pkg() == nil || fo.Pkg().Path() != "time" || fo.Type().(*types.Signature).Recv() != nil {
		return
	}
	if _, ok := timeEffects[fo.Name()]; ok {
		t.timeCall(call, fo, nil)
	}
}

// timeCall reads a call of the function, or with recv the method, fo of
// the package time.
func (t *fn) timeCall(e *ast.CallExpr, fo *types.Func, recv ast.Expr) Expr {
	sig := fo.Type().(*types.Signature)
	name := fo.Name()
	q := "time." + name
	if sig.Recv() != nil {
		rt := sig.Recv().Type()
		if p, ok := rt.(*types.Pointer); ok {
			rt = p.Elem()
		}
		if n, ok := types.Unalias(rt).(*types.Named); ok {
			name = n.Obj().Name() + "." + name
		}
		q = "time." + name
		if recv == nil {
			t.reject(e.Pos(), "a method as a value is not read")
		}
	}
	if why, ok := timeEffects[name]; ok && sig.Recv() == nil {
		t.reject(e.Pos(), "a call of %s is not read: %s, which is an effect: a Go function that calls it is not pure, and is called only from an effect fn", q, why)
	}
	if why, ok := timeRefused[name]; ok {
		t.reject(e.Pos(), "a call of %s is not read: %s", q, why)
	}
	if sig.Recv() != nil && slices.Contains(timeSerial, fo.Name()) {
		t.reject(e.Pos(), "a call of %s is not read: serializing a time is not modeled", q)
	}
	read := false
	if sig.Recv() == nil {
		read = slices.Contains(timeFuncs, name)
	} else if typ, m, ok := strings.Cut(name, "."); ok {
		read = slices.Contains(timeMethods[typ], m)
	}
	if !read {
		t.reject(e.Pos(), "a call of %s is not read: of the package time, only the calendar is modeled", q)
	}
	if len(e.Args) == 1 && sig.Params().Len() > 1 {
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	at := t.pos(e.Pos())
	std := &Std{Pkg: "time", Name: name, At: at}
	g := &Func{Pkg: "time", Name: name, Qualified: q, At: at}
	var args []Expr
	addArg := func(x Expr) {
		p := Param{Name: fmt.Sprintf("a%d", len(g.Params)), Type: x.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
		args = append(args, x)
	}
	if recv != nil {
		x := t.expr(recv)
		if x.Type().Kind == PointerKind {
			t.reject(recv.Pos(), "a method of time called through a pointer is not read")
		}
		addArg(x)
	}
	for i, a := range e.Args {
		pt := sig.Params().At(i).Type()
		if isNil(t.p.info, a) {
			t.reject(a.Pos(), "nil given to %s is not read: Go panics on a nil *time.Location", q)
		}
		addArg(t.valueFor(a, t.convert(a.Pos(), pt)))
	}
	for i := range sig.Results().Len() {
		ty := t.convert(e.Pos(), sig.Results().At(i).Type())
		std.T = append(std.T, ty)
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	return &Call{Func: g, Args: args, Results: std.T, At: at}
}

// timeZero is the zero value of a time or a location: January 1 of year 1,
// UTC, and nil.
func timeZero(ty Type, at Pos) Expr {
	name := "Time{}"
	if ty.Kind == LocationKind {
		name = "nil"
	}
	return &Std{Pkg: "time", Name: name, T: []Type{ty}, At: at}
}

// TimeFuncs are the functions of the package time that are read, and
// TimeMethods the methods, by type: for the documents and the tests.
func TimeFuncs() []string { return slices.Clone(timeFuncs) }

// TimeMethods are the methods of the type typ of the package time that are
// read.
func TimeMethods(typ string) []string { return slices.Clone(timeMethods[typ]) }

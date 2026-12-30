package verify

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// This file expands a call of a Go function of the user's module that the
// reader read completely (pkg/goreader): the function, and everything it
// calls, is translated in place of the call, with Go's semantics. Nothing is
// assumed of it; a proof that calls it rests on what it does.
//
// A Go integer is a bit vector of its type's width, read as signed or not as
// the type is. Arithmetic wraps at that width, as Go's does: MinInt64 / -1 is
// MinInt64, and a conversion keeps the low bits or extends the sign. What makes
// a Go program panic is an obligation, named by the Go file and line: a
// division or a remainder by zero, a shift by a negative count, and reaching a
// panic. So is the boundary: a Whisker integer handed to a narrower Go integer
// parameter has to fit it, as the bridge refuses one that does not.

// GoSource is what the Go packages a program was checked with may also offer:
// the Go functions of the user's module as they were read, for a proof to
// expand. It is the reader the checker asked whether a function is pure.
type GoSource interface {
	ReadGo(path, name string) (*goreader.Func, *goreader.Rejection)
}

// goTrace is a return of a Go function expanded in the function being proved:
// a symbol that is true on the inputs that return there, and how a report says
// it. after is how many pendings were met before it: the obligations from that
// one on may run through it.
type goTrace struct {
	sym, text string
	after     int
}

// goCall expands the call e of the Go function m names, which the checker
// found read completely.
func (t *translator) goCall(e *ast.CallExpr, m *ast.MemberExpr, member types.GoMember, shown ast.Expr, env scope) (val, error) {
	return t.goInvoke(e, nil, t.modelCallOf(m), member, shown, env)
}

// modelCallOf is the call with a model that m names the function of, nil when
// it is none.
func (t *translator) modelCallOf(m *ast.MemberExpr) *checker.GoModelCall {
	if mc, uses := t.info.GoModelCalls[m]; uses {
		return &mc
	}
	return nil
}

// goMethodCall expands the call e of a method of a Go value of the user's
// module, which the checker found read completely: the receiver is the
// method's first parameter.
func (t *translator) goMethodCall(e *ast.CallExpr, m *ast.MemberExpr, member types.GoMember, shown ast.Expr, env scope) (val, error) {
	recv, err := t.expr(m.Object, env, nil)
	if err != nil {
		return val{}, err
	}
	return t.goInvoke(e, &recv, t.modelCallOf(m), member, shown, env)
}

// goInvoke expands the call e of the Go function or method member names, its
// receiver recv when it is a method. mc is set where one argument is the state
// of a model, in the place of the interface or, where a struct holds that, as
// an argument that Go is not given: the call then answers (the state
// afterwards, what it answers).
func (t *translator) goInvoke(e *ast.CallExpr, recv *val, mc *checker.GoModelCall, member types.GoMember, shown ast.Expr, env scope) (val, error) {
	written := ast.ExprString(e.Fn)
	src, ok := t.info.GoPackages.(GoSource)
	if !ok || member.Func == nil {
		return val{}, unsup("a call of %s is not supported: the Go function was read, but what was read is not at hand", written)
	}
	f, rej := src.ReadGo(member.Path, member.Name)
	if rej != nil {
		return val{}, unsup("a call of %s is not supported: %s", written, rej.Error())
	}
	sig := member.Func
	first := 0
	if recv != nil {
		first = 1
	}
	results := f.Results
	if sig.Fails {
		if len(results) == 0 || results[len(results)-1].Type.Kind != goreader.Error {
			return val{}, unsup("a call of %s is not supported: its last result is not an error the reader reads", written)
		}
		results = results[:len(results)-1]
	}
	// param is the position among the Go function's own parameters of the
	// argument i.
	param := func(i int) int {
		if mc != nil && mc.Held && i > mc.Index {
			i--
		}
		return i
	}
	if param(len(e.Args))+first != len(f.Params) || len(sig.Params)+first != len(f.Params) || len(sig.Results) != len(results) {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	// A run evaluates every argument before the bridge narrows any to its Go
	// parameter, so what a later argument does is met before an earlier one
	// is found not to fit.
	evaluated := make([]val, len(e.Args))
	for i, a := range e.Args {
		var ty types.Type
		if mc != nil && i == mc.Index {
			ty = mc.Model.State
		} else {
			ty = sig.Params[param(i)].Type
		}
		ws, why := t.sortOf(types.Peel(ty))
		if why != "" {
			return val{}, unsup("parameter %d of %s: %s", i+1, written, why)
		}
		v, err := t.expr(a, env, &ws)
		if err != nil {
			return val{}, err
		}
		evaluated[i] = v
	}
	args := make([]val, len(f.Params))
	if recv != nil {
		want := t.goSort(f.Params[0].Type)
		r := *recv
		if isGoPtr(want) && deref(want, "").sort.equal(r.sort) {
			r = val{term: ptrTo(want, r.term), sort: want}
		}
		if !r.sort.equal(want) {
			return val{}, unsup("the receiver of %s is not of the type %s", written, f.Params[0].Type)
		}
		args[0] = r
	}
	for i, a := range e.Args {
		if mc != nil && i == mc.Index {
			if !mc.Held {
				// The interface itself: the model stands for it.
				s := t.goSort(f.Params[i+first].Type)
				if !isGoIface(s) {
					return val{}, unsup("parameter %d of %s is not read as an interface that has a model", i+1, written)
				}
				args[i+first] = val{term: ifaceModel(s), sort: s}
			}
			continue
		}
		at := param(i) + first
		gv, err := t.toGo(evaluated[i], f.Params[at], f, a)
		if err != nil {
			return val{}, err
		}
		args[at] = gv
	}
	t.readsGo(f)
	saved := t.modelRun
	defer func() { t.modelRun = saved }()
	var run *modelRun
	if mc != nil {
		run = &modelRun{model: mc.Model, state: evaluated[mc.Index]}
		t.restsOnModel(mc.Model)
	}
	t.modelRun = run
	got, err := t.callGo(f, args, "the call "+ast.ExprString(shown))
	if err != nil {
		return val{}, err
	}
	// withState is what the call answers: v, after the state where there is
	// a model.
	withState := func(v val, err error) (val, error) {
		if err != nil || run == nil {
			return v, err
		}
		return val{sort: sort{elems: []sort{run.state.sort, v.sort}}, elems: []val{run.state, v}}, nil
	}
	out := make([]val, len(results))
	here := t.pc
	if sig.Fails {
		// The bridge reads the values only where the error is nil (see
		// rt.resultOf): what they must be is asked only there.
		t.pc = and(here, isNilError(got[len(got)-1].term))
	}
	for i := range results {
		ws, why := t.sortOf(types.Peel(sig.Results[i]))
		if why != "" {
			t.pc = here
			return val{}, unsup("the result of %s: %s", written, why)
		}
		out[i], err = t.fromGo(got[i], ws, written, &f.Results[i].Type)
		if err != nil {
			t.pc = here
			return val{}, err
		}
	}
	t.pc = here
	if sig.Fails {
		ty := t.info.ExprTypes[e]
		if ty == nil {
			ty = t.info.ExprTypes[shown]
		}
		if run != nil && ty != nil {
			tt, ok := types.Unwrap(ty).(types.TupleType)
			if !ok || len(tt.Elems) != 2 {
				return val{}, unsup("the result of %s is not read as (state, result)", written)
			}
			ty = tt.Elems[1]
		}
		return withState(t.goResult(ty, out, got[len(got)-1], written))
	}
	if len(out) == 1 {
		return withState(out[0], nil)
	}
	tuple := val{sort: sort{elems: make([]sort, len(out))}, elems: out}
	for i, o := range out {
		tuple.sort.elems[i] = o.sort
	}
	return withState(tuple, nil)
}

// goResult is what the bridge makes of a call whose last result is an error:
// Ok of the value where the error is nil, and Err of its message where it is
// not, which is the message of the sentinel it is. Its type is the one the
// checker gave the call, ty.
func (t *translator) goResult(ty types.Type, out []val, err val, written string) (val, error) {
	rs, why := t.sortOf(ty)
	if why != "" {
		return val{}, unsup("the result of %s: %s", written, why)
	}
	if rs.data == nil {
		return val{}, unsup("the result of %s is not read as a Result", written)
	}
	okV, hasOk := rs.data.variant(prelude.Ok)
	errV, hasErr := rs.data.variant(prelude.Err)
	if !hasOk || !hasErr || len(okV.fields) != 1 || len(errV.fields) != 1 || !errV.fields[0].sort.isStr {
		return val{}, unsup("the result of %s is not read as a Result of a value and a String", written)
	}
	if len(out) == 0 && okV.fields[0].sort.equal(unitSort) {
		out = []val{{term: "unit_value", sort: unitSort}}
	}
	if len(out) != 1 || !out[0].sort.equal(okV.fields[0].sort) {
		return val{}, unsup("the result of %s: only a call that gives one value and an error is supported", written)
	}
	t.usesStrings = true
	term := fmt.Sprintf("(ite %s %s %s)", isNilError(err.term),
		okV.build([]string{out[0].term}), errV.build([]string{errorMessage(err.term)}))
	return val{term: term, sort: rs, goErr: err.term}, nil
}

// readsGo notes that the proof reads f and what it calls, and their tables.
func (t *translator) readsGo(f *goreader.Func) {
	t.newly = t.newly || f.ReadsNew()
	for _, g := range append([]*goreader.Func{f}, f.Reached()...) {
		if _, ok := goreader.Model(g); ok {
			// A function of the standard library that is modeled is not
			// read, and is compared with Go by the tests of its model.
			continue
		}
		name := fmt.Sprintf("%s (%s)", g.Qualified, g.At)
		if !contains(t.goReads, name) {
			t.goReads = append(t.goReads, name)
			t.goFuncs = append(t.goFuncs, g)
		}
		for _, tb := range g.Tables {
			if name := fmt.Sprintf("%s (%s)", tb.Qualified, tb.At); !contains(t.goReads, name) {
				t.goReads = append(t.goReads, name)
			}
		}
	}
}

// extend widens or narrows the bit vector term of sort from to width bits: a
// narrower one keeps the low bits, a wider one extends the sign of a signed
// one and zeros of an unsigned one, as Go converts.
func extend(term string, from sort, bits int) string {
	switch {
	case bits < from.bits:
		return fmt.Sprintf("((_ extract %d 0) %s)", bits-1, term)
	case bits > from.bits && from.signed:
		return fmt.Sprintf("((_ sign_extend %d) %s)", bits-from.bits, term)
	case bits > from.bits:
		return fmt.Sprintf("((_ zero_extend %d) %s)", bits-from.bits, term)
	}
	return term
}

// toGo hands the Whisker value v to the Go parameter p of f. A bool is a bool,
// and a string a string; an integer is the same number in p's type, and an
// obligation that it fits, as the bridge stops a program whose number does
// not.
func (t *translator) toGo(v val, p goreader.Param, f *goreader.Func, arg ast.Expr) (val, error) {
	gs := t.goSort(p.Type)
	if v.sort.isRune {
		// A Rune is a code point, and a rune of Go's is any int32: it is
		// handed over as it is.
		if gs.bits != 32 || !gs.signed {
			return val{}, unsup("parameter %s of %s is a %s, and the argument %s is a Rune", p.Name, f.Qualified, p.Type, ast.ExprString(arg))
		}
		return val{term: v.term, sort: gs}, nil
	}
	if holdsGoMap(gs) {
		return val{}, unsup("parameter %s of %s is a %s, which is or holds a Go map: a Dict is not handed to Go as a map", p.Name, f.Qualified, p.Type)
	}
	if gs.equal(timeSort) {
		// The bridge hands on the time a String was read from; one that
		// was not read from one it parses, which is not modeled.
		g, ok := t.timeOrigin(v.term)
		if !v.sort.isStr || !ok {
			return val{}, unsup("parameter %s of %s is a time.Time, and the argument %s is not known to be a String read from a Go time.Time: the bridge would parse it with time.Parse, which is not modeled", p.Name, f.Qualified, ast.ExprString(arg))
		}
		return val{term: g, sort: gs}, nil
	}
	if holdsTime(gs) {
		return val{}, unsup("parameter %s of %s is a %s, which is or holds a time or a location: only a time.Time itself is handed to Go", p.Name, f.Qualified, p.Type)
	}
	if isGoPtr(gs) && isGoStruct(v.sort) && deref(gs, "").sort.equal(v.sort) {
		// Whisker holds a pointer to a struct as the struct, the same Go
		// type; it came from Go not nil (see fromGo).
		return val{term: ptrTo(gs, v.term), sort: gs}, nil
	}
	if gs.isBool || v.sort.isBool || gs.isStr || v.sort.isStr || gs.data != nil || v.sort.data != nil || gs.isList() || v.sort.isList() {
		// A list is handed over element by element; one of elements the
		// bridge would have to narrow is not modeled, and is refused.
		if !gs.equal(v.sort) {
			return val{}, unsup("parameter %s of %s is a %s, and the argument %s is not", p.Name, f.Qualified, p.Type, ast.ExprString(arg))
		}
		if gs.isList() {
			// The bridge makes a slice of a list, never nil.
			v.isNil = "false"
		}
		if holdsArray(p.Type) {
			// The bridge makes an array only of a list of its length.
			if p.Type.Kind != goreader.ArrayKind || holdsArray(*p.Type.Elem) {
				return val{}, unsup("parameter %s of %s is a %s, which holds an array not at its top: the length of each list Whisker hands over is not followed", p.Name, f.Qualified, p.Type)
			}
			t.goObligation("argument", fmt.Sprintf("the argument %s has %d elements, the length of %s, the type of parameter %s of %s (%s)", ast.ExprString(arg), p.Type.Len, p.Type, p.Name, f.Qualified, f.At),
				fmt.Sprintf("(not (= (%s %s) %s))", t.lenFun(v.sort), v.term, bvLit(int64(p.Type.Len), sort{bits: 64, signed: true})))
		}
		return v, nil
	}
	if !v.sort.isInt() {
		return val{}, unsup("parameter %s of %s is a %s, and the argument %s is not an integer", p.Name, f.Qualified, p.Type, ast.ExprString(arg))
	}
	g := extend(v.term, v.sort, gs.bits)
	// The number fits when it is the same number read either way: both
	// widened one bit past the wider of the two, each by its own sign.
	w := max(v.sort.bits, gs.bits) + 1
	fits := fmt.Sprintf("(= %s %s)", extend(v.term, v.sort, w), extend(g, gs, w))
	// Every value fits when the parameter is at least as wide and of the same
	// sign, or strictly wider and signed.
	always := gs.bits >= v.sort.bits && (gs.signed == v.sort.signed || gs.bits > v.sort.bits && gs.signed)
	if !always {
		name := p.Name
		if name == "_" {
			name = "without a name"
		}
		t.goObligation("argument", fmt.Sprintf("the argument %s fits in %s, the type of parameter %s of %s (%s)", ast.ExprString(arg), p.Type, name, f.Qualified, f.At),
			fmt.Sprintf("(not %s)", fits))
	}
	return val{term: g, sort: gs}, nil
}

// fromGo reads a Go result r, of the Go type gt where it is known, back as
// the Whisker value of sort ws the bridge makes of it: a Go integer becomes
// the same number as an Int or a UInt, which it always fits; a bool, a
// string, a struct and an array are what they are. A pointer to a struct is
// the struct, which Whisker holds as the same Go type: that it is not nil is
// an obligation, as a program that reads it would stop.
func (t *translator) fromGo(r val, ws sort, written string, gt *goreader.Type) (val, error) {
	if structPointers(r.sort) > 1 {
		// The bridge reads a pointer to a struct the first time it meets
		// it, and holds it whole when it meets it again, where Whisker
		// cannot read its fields; two pointers may be one (p := &S{};
		// T{A: p, B: p}), which the model, holding what each points at,
		// does not tell.
		return val{}, unsup("the result of %s holds more than one Go pointer to a struct, which is not supported: the bridge reads a pointer it meets twice as a value it cannot read", written)
	}
	if r.sort.equal(timeSort) {
		if !ws.isStr {
			return val{}, unsup("the result of %s is a time.Time, which the bridge reads as a String", written)
		}
		return t.timeToWhisker(r), nil
	}
	// What Go gives back is a new value to the bridge, read without the
	// time a String it was given came from: a Go string that is such a
	// String, handed back, reaches a time.Time later through time.Parse.
	r = t.withoutOrigin(r)
	if holdsTime(r.sort) {
		return val{}, unsup("the result of %s is or holds a time or a location, which is not supported: only a time.Time itself crosses to Whisker", written)
	}
	if isGoMap(r.sort) {
		return t.mapToDict(r, ws, written)
	}
	if holdsGoMap(r.sort) {
		// The bridge reads a nil map in it as (), and the model would
		// read the map as a Go map, not a Dict.
		return val{}, unsup("the result of %s holds a Go map not at its top, which is not supported", written)
	}
	if isGoPtr(r.sort) {
		d := deref(r.sort, r.term)
		if !isGoStruct(d.sort) || !d.sort.equal(ws) {
			return val{}, unsup("%s is a Go pointer to something but a struct, which is not supported", written)
		}
		t.goObligation("result", fmt.Sprintf("%s gives a Go pointer that is not nil", written), isNilPtr(r.sort, r.term))
		var inner *goreader.Type
		if gt != nil && gt.Kind == goreader.PointerKind {
			inner = gt.Elem
		}
		return t.fromGo(d, ws, written, inner)
	}
	if hasList(r.sort) && !crossesWhole(r.sort, gt) {
		// A nil slice crosses to Whisker as (), not as an empty list. A Go
		// struct that holds one crosses whole; reading the slice from it is
		// an obligation that it is not nil (see translator.member).
		return val{}, unsup("the result of %s holds a Go slice, which is not supported: a nil slice comes back as (), not as an empty list", written)
	}
	if ws.isRune {
		if r.sort.bits != 32 || !r.sort.signed {
			return val{}, unsup("the result of %s is not a rune, and is read as a Rune", written)
		}
		return val{term: r.term, sort: ws}, nil
	}
	if r.sort.isBool || ws.isBool || r.sort.isStr || ws.isStr || r.sort.data != nil || ws.data != nil || r.sort.isList() || ws.isList() {
		// A list of elements the bridge would have to widen is not
		// modeled, and is refused.
		if !r.sort.equal(ws) {
			return val{}, unsup("the result of %s is not of the type it is read as", written)
		}
		return r, nil
	}
	if !ws.isInt() || !r.sort.isInt() {
		return val{}, unsup("the result of %s is not of the type it is read as", written)
	}
	return val{term: extend(r.term, r.sort, ws.bits), sort: ws}, nil
}

// structPointers is how many pointers to a struct a Go value of the sort s
// may hold: 2 for a list of what holds one, which may hold any number.
func structPointers(s sort) int {
	switch {
	case isGoPtr(s):
		d := deref(s, "").sort
		n := structPointers(d)
		if isGoStruct(d) {
			n++
		}
		return n
	case s.isList():
		if structPointers(*s.elem) > 0 {
			return 2
		}
	case isGoStruct(s):
		n := 0
		for _, f := range s.data.variants[0].fields {
			if !f.hidden {
				n += structPointers(f.sort)
			}
		}
		return n
	}
	return 0
}

// crossesWhole reports whether a Go value of the sort s, of the Go type gt
// where it is known, holds no slice that may be nil without the model knowing
// it: an array is never nil, and a struct keeps whether each slice is.
func crossesWhole(s sort, gt *goreader.Type) bool {
	if gt != nil && gt.Kind == goreader.ArrayKind {
		return !hasList(*s.elem) || crossesWhole(*s.elem, gt.Elem)
	}
	return nilTracked(s)
}

// holdsArray reports whether a value of ty is an array or holds one.
func holdsArray(ty goreader.Type) bool {
	switch ty.Kind {
	case goreader.ArrayKind:
		return true
	case goreader.SliceKind:
		return holdsArray(*ty.Elem)
	case goreader.Struct:
		for _, f := range ty.Fields {
			if holdsArray(f.Type) {
				return true
			}
		}
	}
	return false
}

// isGoStruct reports whether the sort is of a struct of Go's, which keeps
// whether each of its slices is nil.
func isGoStruct(s sort) bool {
	return s.data != nil && s.data.isStruct && strings.HasPrefix(s.data.same, "go:")
}

// nilTracked reports whether s is a Go struct whose every slice the model
// knows the nil of: a field that is a slice, of what holds no slice or of
// such structs, or a struct such as s, or a pointer to one. A slice of slices is not one: a nil
// slice in it would cross as an empty list.
func nilTracked(s sort) bool {
	if !isGoStruct(s) {
		return false
	}
	for _, f := range s.data.variants[0].fields {
		if isGoPtr(f.sort) {
			// What a pointer points at crosses with it.
			f.sort = deref(f.sort, "").sort
		}
		switch {
		case f.hidden || !hasList(f.sort):
		case f.sort.isList():
			if hasList(*f.sort.elem) && !nilTracked(*f.sort.elem) {
				return false
			}
		case !nilTracked(f.sort):
			return false
		}
	}
	return true
}

// hasList reports whether a list is anywhere in the sort.
func hasList(s sort) bool {
	return hasListSeen(s, map[*dataSort]bool{})
}

func hasListSeen(s sort, seen map[*dataSort]bool) bool {
	switch {
	case s.isList():
		return true
	case s.isTuple():
		for _, e := range s.elems {
			if hasListSeen(e, seen) {
				return true
			}
		}
	case s.data != nil && !seen[s.data]:
		seen[s.data] = true
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if hasListSeen(f.sort, seen) {
					return true
				}
			}
		}
	}
	return false
}

// goObligation records what makes a Go run panic where it is met: bad, under
// the path condition, which is an obligation of the function being proved, and
// which the obligations met after it on the path may assume is false. In a
// callee's contract, or in a callee being expanded, it is only that assumption,
// as noOverflow does.
func (t *translator) goObligation(kind, desc, bad string) {
	fact := t.guard(fmt.Sprintf("(not %s)", bad))
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: kind, desc: desc,
			goal:   and(t.pc, bad),
			assume: t.assume, reached: len(t.reached),
		})
		t.reached = append(t.reached, fact)
	} else if t.expand {
		t.reached = append(t.reached, fact)
	}
	if t.goUnroll > 0 && len(t.goLoopVars) == 0 {
		// Outside a loop it says only what the inputs are: see goDeep.
		t.goPassed = append(t.goPassed, fact)
	}
}

// goFlow is what a run of Go statements comes to. done holds on the inputs
// for which the statements returned (or panicked) before their end; results
// are what they returned there, nil if they never return; env is the
// variables where they did not.
//
// In the body of a loop, stop holds where a break or a continue ended the
// iteration instead, never where done does; brk holds where that was a break,
// and exit is the variables there. ended says that no path runs to the end of
// the statements, which env is then nil for.
type goFlow struct {
	done      string
	results   []val
	env       map[string]val
	stop, brk string
	exit      map[string]val
	ended     bool
}

// maxGoExpanded caps how many Go calls one translation expands.
const maxGoExpanded = 4096

// goFrame is one Go function being expanded.
type goFrame struct {
	f *goreader.Func
}

// inlineGo expands f on the Go values args, at the translator's path
// condition, and answers its results.
func (t *translator) inlineGo(f *goreader.Func, args []val) ([]val, error) {
	// A Go function that calls another twice, which calls another twice, and
	// so on, doubles at each level once expanded: past a bound it is refused
	// rather than written out.
	t.goExpanded++
	if t.goExpanded > maxGoExpanded {
		return nil, unsup("expanding %s calls Go functions more than %d times", f.Qualified, maxGoExpanded)
	}
	// Each argument is named once: a parameter used twice, handed on to the
	// same function again and again, would otherwise double the term at each
	// call.
	env := map[string]val{}
	for i, p := range f.Params {
		if p.Name != "_" {
			a := args[i]
			if !isAtom(a.term) {
				a = t.define(goVar(f, p.Name), a)
			}
			env[p.Name] = a
		}
	}
	saved := t.pc
	defer func() { t.pc = saved }()
	fr := &goFrame{f: f}
	flow, err := t.goBlock(fr, f.Body, env, saved)
	if err != nil {
		return nil, err
	}
	if t.longText {
		return nil, unsup("%s builds a text longer than %d bytes written out, which is not supported", f.Qualified, maxTextSize)
	}
	if flow.results == nil {
		// Every path panics: nothing is returned, and what follows is on no
		// path a run reaches.
		out := make([]val, len(f.Results))
		for i, r := range f.Results {
			out[i] = t.goZero(r.Type)
		}
		return out, nil
	}
	return flow.results, nil
}

func or(a, b string) string {
	switch {
	case a == "false":
		return b
	case b == "false":
		return a
	case a == "true" || b == "true":
		return "true"
	}
	return fmt.Sprintf("(or %s %s)", a, b)
}

func not(a string) string {
	switch a {
	case "true":
		return "false"
	case "false":
		return "true"
	}
	return fmt.Sprintf("(not %s)", a)
}

func iteTerm(c, a, b string) string {
	if a == b {
		return a
	}
	switch c {
	case "true":
		return a
	case "false":
		return b
	}
	return fmt.Sprintf("(ite %s %s %s)", c, a, b)
}

// goVar is the base of a symbol for the Go variable name of f: a name the
// reader made unique with # is written with a dot.
func goVar(f *goreader.Func, name string) string {
	return f.Name + "." + strings.ReplaceAll(name, "#", ".")
}

// goBlock runs stmts from env on the path pc.
func (t *translator) goBlock(fr *goFrame, stmts []goreader.Stmt, env map[string]val, pc string) (goFlow, error) {
	done, stop, brk := "false", "false", "false"
	var results []val
	var exit map[string]val
	cur := env
	// flow ends the statements here: every path that comes this far is
	// done, or stopped where the statement before it says.
	flow := func() goFlow {
		return goFlow{done: done, results: results, stop: stop, brk: brk, exit: exit, ended: true}
	}
	for _, s := range stmts {
		t.pc = and(pc, not(done), not(stop))
		switch s := s.(type) {
		case *goreader.Assign:
			next, err := t.goAssign(fr, s, cur)
			if err != nil {
				return goFlow{}, err
			}
			cur = next
		case *goreader.Return:
			vals, err := t.goValues(fr, s.Values, cur)
			if err != nil {
				return goFlow{}, err
			}
			if len(vals) != len(fr.f.Results) {
				return goFlow{}, unsup("%s: %s returns %d values where it gives %d", s.At, fr.f.Qualified, len(vals), len(fr.f.Results))
			}
			t.traceReturn(fr.f, s.At)
			results = mergeResults(done, results, vals)
			done = or(done, not(stop))
			return flow(), nil
		case *goreader.Panic:
			t.goObligation("panic", fmt.Sprintf("%s does not reach panic(%q) (%s)", fr.f.Qualified, s.Message, s.At), "true")
			done = or(done, not(stop))
			return flow(), nil
		case *goreader.Break, *goreader.Continue:
			live := and(not(done), not(stop))
			exit = t.mergeExit(fr, stop, exit, cur)
			if _, ok := s.(*goreader.Break); ok {
				brk = or(brk, live)
			}
			stop = or(stop, live)
			return flow(), nil
		case *goreader.If:
			cv, err := t.goExpr(fr, s.Cond, cur)
			if err != nil {
				return goFlow{}, err
			}
			c := cv.term
			if !isAtom(c) {
				c = t.define("go_if", val{term: c, sort: boolSort}).term
			}
			here := t.pc
			th, err := t.goBlock(fr, s.Then, cur, and(here, c))
			if err != nil {
				return goFlow{}, err
			}
			el, err := t.goBlock(fr, s.Else, cur, and(here, not(c)))
			if err != nil {
				return goFlow{}, err
			}
			t.pc = here
			var branch []val
			switch {
			case th.results == nil:
				branch = el.results
			case el.results == nil:
				branch = th.results
			default:
				branch = make([]val, len(th.results))
				for i := range th.results {
					branch[i] = ite(c, th.results[i], el.results[i])
				}
			}
			results = mergeResults(done, results, branch)
			// What the branches come to holds only on the paths that ran
			// them: none that stopped before.
			before := stop
			if stops := iteTerm(c, th.stop, el.stop); stops != "false" {
				var out map[string]val
				switch {
				case th.stop == "false":
					out = el.exit
				case el.stop == "false":
					out = th.exit
				default:
					out = t.mergeEnv(fr, c, th.exit, el.exit)
				}
				exit = t.mergeExit(fr, stop, exit, out)
				brk = or(brk, andNot(iteTerm(c, th.brk, el.brk), stop, done))
				stop = or(stop, andNot(stops, stop, done))
				if !isAtom(stop) {
					stop = t.define("go_stop", val{term: stop, sort: boolSort}).term
				}
				if !isAtom(brk) {
					brk = t.define("go_break", val{term: brk, sort: boolSort}).term
				}
			}
			ended := iteTerm(c, th.done, el.done)
			thEnded, elEnded := th.ended || th.done == "true", el.ended || el.done == "true"
			switch {
			case thEnded && elEnded:
				done = or(done, andNot(ended, before))
				return flow(), nil
			case thEnded:
				cur = el.env
			case elEnded:
				cur = th.env
			default:
				cur = t.mergeEnv(fr, c, th.env, el.env)
			}
			done = or(done, andNot(ended, before))
			if !isAtom(done) {
				done = t.define("go_done", val{term: done, sort: boolSort}).term
			}
			if done == "true" {
				return flow(), nil
			}
		case *goreader.For, *goreader.While:
			var ldone string
			var lres []val
			var lenv map[string]val
			var err error
			if w, ok := s.(*goreader.While); ok {
				ldone, lres, lenv, err = t.goWhile(fr, w, cur)
			} else {
				ldone, lres, lenv, err = t.goFor(fr, s.(*goreader.For), cur)
			}
			if err != nil {
				return goFlow{}, err
			}
			cur = lenv
			results = mergeResults(done, results, lres)
			// The loop is said whatever path comes to it: what it returns
			// is returned only where the iteration has not stopped before.
			done = or(done, andNot(ldone, stop))
			if !isAtom(done) {
				done = t.define("go_done", val{term: done, sort: boolSort}).term
			}
		default:
			return goFlow{}, unsup("a Go statement of %s is not translated", fr.f.Qualified)
		}
	}
	return goFlow{done: done, results: results, env: cur, stop: stop, brk: brk, exit: exit}, nil
}

// andNot is x where none of nots holds; false where x is.
func andNot(x string, nots ...string) string {
	if x == "false" {
		return x
	}
	terms := []string{x}
	for _, n := range nots {
		terms = append(terms, not(n))
	}
	return and(terms...)
}

// mergeExit puts the variables where an iteration stopped before, exit where
// stop holds, with those where it stops now, now.
func (t *translator) mergeExit(fr *goFrame, stop string, exit, now map[string]val) map[string]val {
	if stop == "false" || exit == nil {
		return now
	}
	return t.mergeEnv(fr, stop, exit, now)
}

// iterationEnd is what the variables hold at the end of an iteration of a
// loop whose body came to flow: where a break or a continue stopped it, what
// they held there.
func (t *translator) iterationEnd(fr *goFrame, flow goFlow) map[string]val {
	switch {
	case flow.stop == "false" || flow.exit == nil:
		return flow.env
	case flow.env == nil:
		return flow.exit
	}
	return t.mergeEnv(fr, flow.stop, flow.exit, flow.env)
}

// isAtom reports whether a term is a symbol or a constant, which is cheap to
// repeat.
func isAtom(term string) bool {
	return !strings.HasPrefix(term, "(") || strings.HasPrefix(term, "(_ bv")
}

// mergeResults puts what was returned before (where done holds) with what is
// returned now.
func mergeResults(done string, before, now []val) []val {
	switch {
	case before == nil:
		return now
	case now == nil:
		return before
	}
	out := make([]val, len(now))
	for i := range now {
		out[i] = ite(done, before[i], now[i])
	}
	return out
}

// mergeEnv joins the variables of two branches of an if that both go on.
func (t *translator) mergeEnv(fr *goFrame, c string, a, b map[string]val) map[string]val {
	out := make(map[string]val, len(a))
	// In the order of the names, as define numbers what it defines.
	for _, name := range slices.Sorted(maps.Keys(a)) {
		av := a[name]
		bv, ok := b[name]
		switch {
		case !ok || av.term == bv.term && av.isNil == bv.isNil:
			out[name] = av
		default:
			out[name] = t.define(goVar(fr.f, name), ite(c, av, bv))
		}
	}
	for name, bv := range b {
		if _, ok := a[name]; !ok {
			out[name] = bv
		}
	}
	return out
}

// traceReturn notes, in the function being proved, a return met on the path:
// a counterexample says which ones it went through.
func (t *translator) traceReturn(f *goreader.Func, at goreader.Pos) {
	if t.inContract || t.lamDepth > 0 || len(t.goLoopVars) > 0 || len(t.boundRunes) > 0 {
		// A return in a loop is said of the loop (see goFor): here it is
		// one at an index of its own. One in a function given to strings
		// is at a rune of the string, which is not asked.
		return
	}
	if at.File == "" {
		// A model of the standard library called from Whisker has no line
		// of Go to point at.
		return
	}
	sym := t.define("go_ret", val{term: t.pc, sort: boolSort}).term
	t.goTraces = append(t.goTraces, goTrace{sym: sym, text: fmt.Sprintf("%s returned at %s", f.Qualified, at), after: len(t.pendings)})
}

// goAssign runs an assignment: every value first, then the targets.
func (t *translator) goAssign(fr *goFrame, s *goreader.Assign, env map[string]val) (map[string]val, error) {
	vals, err := t.goValues(fr, s.Values, env)
	if err != nil {
		return nil, err
	}
	if len(vals) != len(s.Targets) {
		return nil, unsup("%s: an assignment of %d values to %d variables in %s", s.At, len(vals), len(s.Targets), fr.f.Qualified)
	}
	out := make(map[string]val, len(env)+len(vals))
	for k, v := range env {
		out[k] = v
	}
	for i, name := range s.Targets {
		if name == "_" {
			continue
		}
		v := vals[i]
		if !isAtom(v.term) {
			v = t.define(goVar(fr.f, name), v)
		}
		out[name] = v
	}
	return out, nil
}

// goValues evaluates the values of a return or an assignment, in order: one
// call of several results gives all of them.
func (t *translator) goValues(fr *goFrame, es []goreader.Expr, env map[string]val) ([]val, error) {
	if len(es) == 1 {
		if c, ok := es[0].(*goreader.Call); ok && len(c.Results) > 1 {
			return t.goCallExpr(fr, c, env)
		}
		if c, ok := es[0].(*goreader.Std); ok && len(c.T) > 1 {
			return t.goStd(fr, c, env)
		}
		if c, ok := es[0].(*goreader.IfaceCall); ok && len(c.Results) != 1 {
			return t.ifaceValues(fr, c, env)
		}
		if l, ok := es[0].(*goreader.Lookup); ok {
			return t.goLookup(fr, l, env)
		}
	}
	out := make([]val, len(es))
	err := t.goGroup(fr, env, es, func() error {
		for i, e := range es {
			v, err := t.goExpr(fr, e, env)
			if err != nil {
				return err
			}
			out[i] = v
		}
		return nil
	})
	return out, err
}

// goCallExpr expands a call of a Go function from Go, and answers every result.
func (t *translator) goCallExpr(fr *goFrame, c *goreader.Call, env map[string]val) ([]val, error) {
	if len(c.Args) != len(c.Func.Params) {
		return nil, unsup("%s: the call of %s in %s has %d arguments for %d parameters", c.At, c.Func.Qualified, fr.f.Qualified, len(c.Args), len(c.Func.Params))
	}
	args := make([]val, len(c.Args))
	err := t.goGroup(fr, env, c.Args, func() error {
		for i, a := range c.Args {
			v, err := t.goExpr(fr, a, env)
			if err != nil {
				return err
			}
			if want := t.goSort(c.Func.Params[i].Type); !v.sort.equal(want) {
				return unsup("%s: an argument of %s in %s is not of its parameter's type", c.At, c.Func.Qualified, fr.f.Qualified)
			}
			args[i] = v
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	here := t.pc
	defer func() { t.pc = here }()
	return t.callGo(c.Func, args, fmt.Sprintf("the call of %s at %s", c.Func.Qualified, c.At))
}

// goNode translates a Go expression whose operands are translated by goExpr,
// which orders them (see goorder.go).
func (t *translator) goNode(fr *goFrame, e goreader.Expr, env map[string]val) (val, error) {
	if v, ok, err := t.goMapExpr(fr, e, env); ok || err != nil {
		return v, err
	}
	switch e := e.(type) {
	case *goreader.Lit:
		switch e.T.Kind {
		case goreader.Bool:
			if e.Bool {
				return val{term: "true", sort: boolSort}, nil
			}
			return val{term: "false", sort: boolSort}, nil
		case goreader.String:
			return val{term: stringLit(e.Str), sort: t.goSort(e.T)}, nil
		}
		s := t.goSort(e.T)
		if e.T.Kind == goreader.Error {
			if e.Sentinel != nil {
				return val{term: errorLit(int64(e.Sentinel.ID), e.Sentinel.Message), sort: s}, nil
			}
			return val{term: nilError, sort: s}, nil
		}
		return val{term: goLit(e.Int, s.bits), sort: s}, nil
	case *goreader.IfaceCall:
		out, err := t.ifaceValues(fr, e, env)
		if err != nil {
			return val{}, err
		}
		if len(out) != 1 {
			return val{}, unsup("%s: a call of %s where one value is needed", e.At, e.Method)
		}
		return out[0], nil
	case *goreader.Var:
		v, ok := env[e.Name]
		if !ok {
			return val{}, unsup("%s: the Go variable %s of %s has no value here", e.At, e.Name, fr.f.Qualified)
		}
		return v, nil
	case *goreader.TableRef:
		return t.goTableVal(e.Table)
	case *goreader.Unary:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		switch e.Op {
		case "-":
			return val{term: fmt.Sprintf("(bvneg %s)", x.term), sort: x.sort}, nil
		case "^":
			return val{term: fmt.Sprintf("(bvnot %s)", x.term), sort: x.sort}, nil
		case "!":
			return val{term: not(x.term), sort: boolSort}, nil
		}
		return val{}, unsup("%s: the Go operator %s is not translated", e.At, e.Op)
	case *goreader.Binary:
		return t.goBinary(fr, e, env)
	case *goreader.Convert:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		to := t.goSort(e.T)
		if to.isBool || x.sort.isBool || to.isStr || x.sort.isStr || to.data != nil || x.sort.data != nil || to.isList() || x.sort.isList() || e.T.Kind == goreader.Error {
			// A named string type is read as a string, and a named slice
			// type as a list of its elements: such a conversion changes
			// nothing.
			if !to.equal(x.sort) {
				return val{}, unsup("%s: a Go conversion from %s to %s is not translated", e.At, e.X.Type(), e.T)
			}
			return x, nil
		}
		return val{term: extend(x.term, x.sort, to.bits), sort: to}, nil
	case *goreader.Runes:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		return t.utf8Decode(x, t.goSort(*e.T.Elem)), nil
	case *goreader.RunesString:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		return t.utf8Encode(x), nil
	case *goreader.RuneWidth:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		at, err := t.goExpr(fr, e.At, env)
		if err != nil {
			return val{}, err
		}
		t.declareUTF8()
		t.tieBytes(x.term)
		t.bytesTaken++
		return val{term: fmt.Sprintf("(u8_w %s %s)", x.term, at.term), sort: t.goSort(e.T)}, nil
	case *goreader.ByteString:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		// A string of the solver's is its bytes, each a character of a code
		// below 256.
		t.usesStrings = true
		return val{term: fmt.Sprintf("(str.from_code (bv2nat %s))", x.term), sort: stringSort}, nil
	case *goreader.Call:
		rs, err := t.goCallExpr(fr, e, env)
		if err != nil {
			return val{}, err
		}
		return rs[0], nil
	case *goreader.Std:
		rs, err := t.goStd(fr, e, env)
		if err != nil {
			return val{}, err
		}
		return rs[0], nil
	case *goreader.Len:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		var n val
		switch {
		case x.sort.isStr:
			n = t.stringLength(x)
		case x.sort.isList():
			n = t.goLength(x)
		default:
			return val{}, unsup("%s: len of something that is neither a string nor a slice in %s", e.At, fr.f.Qualified)
		}
		to := t.goSort(e.T)
		return val{term: extend(n.term, n.sort, to.bits), sort: to}, nil
	case *goreader.Index:
		return t.goIndex(fr, e, env)
	case *goreader.Slice:
		return t.goSlice(fr, e, env)
	case *goreader.Append:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		if !x.sort.isList() {
			return val{}, unsup("%s: append to something that is not a slice in %s", e.At, fr.f.Qualified)
		}
		// The elements are evaluated in the order they are written, after
		// the slice, and added at its end one by one.
		term := x.term
		for _, a := range e.Elems {
			v, err := t.goExpr(fr, a, env)
			if err != nil {
				return val{}, err
			}
			if !v.sort.equal(*x.sort.elem) {
				return val{}, unsup("%s: an element appended in %s is not of the slice's element type", e.At, fr.f.Qualified)
			}
			next := fmt.Sprintf("(%s %s %s)", t.snocFun(x.sort), term, v.term)
			t.lengthFact(x.sort, next, "", fmt.Sprintf("(bvadd (%s %s) (_ bv1 64))", t.lenFun(x.sort), term))
			t.madeBy(next, "snoc", x.sort, term, v.term)
			term = next
		}
		isNil := x.isNil
		if len(e.Elems) > 0 {
			isNil = "false"
		}
		return val{term: term, sort: x.sort, isNil: isNil}, nil
	case *goreader.Make:
		n, err := t.goExpr(fr, e.N, env)
		if err != nil {
			return val{}, err
		}
		z, err := t.goExpr(fr, e.Zero, env)
		if err != nil {
			return val{}, err
		}
		s := t.goSort(e.T)
		if !n.sort.isInt() || !s.isList() || !z.sort.equal(*s.elem) {
			return val{}, unsup("%s: a make of something that is not a slice in %s", e.At, fr.f.Qualified)
		}
		// Go panics on a negative length. A longer slice than the reader found
		// Go allocates on every target of the architecture is asked not to be
		// made as well, but Go may make one, or stop for want of memory: that
		// is the model's limit (an "allocation"), which no run confirms.
		w := index65(n)
		length, room := "the length made", w
		if e.Grow {
			length = "the count given to Grow"
		}
		if e.Cap != nil {
			c, err := t.goExpr(fr, e.Cap, env)
			if err != nil {
				return val{}, err
			}
			if !c.sort.isInt() {
				return val{}, unsup("%s: a capacity that is not an integer in %s", e.At, fr.f.Qualified)
			}
			room = index65(c)
		}
		if !e.Grow {
			t.goObligation("make", fmt.Sprintf("the length made at %s is not negative (in %s)", e.At, fr.f.Qualified),
				fmt.Sprintf("(bvslt %s (_ bv0 65))", w))
		}
		if e.Cap != nil {
			// Go panics on a capacity below the length. Of a Grow, the
			// count is not negative here (see goreader).
			if !e.Grow {
				t.goObligation("make", fmt.Sprintf("the capacity made at %s is not less than the length (in %s)", e.At, fr.f.Qualified),
					fmt.Sprintf("(bvslt %s %s)", room, w))
			}
		}
		t.goObligation("allocation", fmt.Sprintf("%s at %s is at most %d, which every target allocates (in %s)", length, e.At, e.Max, fr.f.Qualified),
			fmt.Sprintf("(bvsgt %s (_ bv%d 65))", room, min(e.Max, maxMake)))
		if e.Held != nil && e.Most < 1<<32 {
			// A Grow of a buffer that holds bytes makes under 2*len+3*n of
			// them, where it makes any, as the Lean model asks: in 128 bits,
			// which neither product leaves. A 64-bit target is not asked: there,
			// with a count of at most maxMake, Go panics only on a buffer that
			// holds near 2^47 bytes (2^39 on iOS), which is outside the model.
			held, err := t.goExpr(fr, e.Held, env)
			if err != nil {
				return val{}, err
			}
			if !held.sort.isStr {
				return val{}, unsup("%s: a Grow of a buffer that is not its bytes in %s", e.At, fr.f.Qualified)
			}
			t.goObligation("allocation", fmt.Sprintf("2*len+3*n of the Grow(n) at %s is at most %d, which Go allocates (in %s)", e.At, e.Most, fr.f.Qualified),
				fmt.Sprintf("(bvsgt (bvadd (bvmul (_ bv2 128) ((_ zero_extend 64) %s)) (bvmul (_ bv3 128) ((_ sign_extend 63) %s))) (_ bv%d 128))",
					t.stringLength(held).term, room, e.Most))
		}
		n64 := extend(w, sort{bits: 65, signed: true}, 64)
		term := fmt.Sprintf("(%s %s %s)", t.repFun(s), n64, z.term)
		t.lengthFact(s, term, fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s %s))", n64, n64, bvLit(maxMake, sort{bits: 64, signed: true})), n64)
		t.madeBy(term, "rep", s, n64, z.term)
		return val{term: term, sort: s, isNil: "false"}, nil
	case *goreader.Update:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		var early []goOrdKey
		defer func() {
			for _, k := range early {
				delete(t.goHoisted, k)
			}
		}()
		if failed := t.goBeforeValue(fr, env, e.I, &early); failed != nil {
			return val{}, failed
		}
		v, err := t.goExpr(fr, e.V, env)
		if err != nil {
			return val{}, err
		}
		i, err := t.goExpr(fr, e.I, env)
		if err != nil {
			return val{}, err
		}
		if !x.sort.isList() || !i.sort.isInt() || !v.sort.equal(*x.sort.elem) {
			return val{}, unsup("%s: a write to an element of something that is not a slice in %s", e.At, fr.f.Qualified)
		}
		// The index is computed in part before the value and read in part
		// after it, and checked against the length last (see goBeforeValue).
		at := t.goInRange(fr, x, i, e.At)
		term := fmt.Sprintf("(%s %s %s %s)", t.setFun(x.sort), x.term, at, v.term)
		t.lengthFact(x.sort, term, "", fmt.Sprintf("(%s %s)", t.lenFun(x.sort), x.term))
		t.madeBy(term, "set", x.sort, x.term, at, v.term)
		return val{term: term, sort: x.sort, isNil: x.isNil}, nil
	case *goreader.Composite:
		s := t.goSort(e.T)
		if e.T.Kind == goreader.SliceKind || e.T.Kind == goreader.ArrayKind {
			// The elements are evaluated in the order Go does (see
			// goorder.go), and then put into the list from its end.
			elems := make([]string, len(e.Fields))
			for i, fe := range e.Fields {
				v, err := t.goExpr(fr, fe, env)
				if err != nil {
					return val{}, err
				}
				elems[i] = v.term
			}
			term := nilOf(s)
			for i := len(elems) - 1; i >= 0; i-- {
				term = fmt.Sprintf("(cons_%s %s %s)", s.smt(), elems[i], term)
			}
			// A slice written out is not nil, even with no elements; the
			// zero value of a slice type is read as a Composite of none
			// too, and is nil.
			isNil := "false"
			if e.Zero {
				isNil = "true"
			}
			return val{term: term, sort: s, isNil: isNil}, nil
		}
		fields := make([]val, len(e.Fields))
		idxs := e.Order
		if idxs == nil {
			idxs = make([]int, len(e.Fields))
			for i := range idxs {
				idxs[i] = i
			}
		}
		for _, i := range idxs {
			v, err := t.goExpr(fr, e.Fields[i], env)
			if err != nil {
				return val{}, err
			}
			fields[i] = v
		}
		return val{term: t.goBuild(s, fields), sort: s}, nil
	case *goreader.Ref:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		return val{term: ptrTo(t.goSort(e.T), x.term), sort: t.goSort(e.T)}, nil
	case *goreader.Nil:
		s := t.goSort(e.T)
		return val{term: ptrNil(s), sort: s}, nil
	case *goreader.IsNil:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		if !isGoPtr(x.sort) && !isGoIface(x.sort) {
			return val{}, unsup("%s: a comparison with nil of something that is not a pointer in %s", e.At, fr.f.Qualified)
		}
		return val{term: isNilPtr(x.sort, x.term), sort: boolSort}, nil
	case *goreader.Deref:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		if !isGoPtr(x.sort) {
			return val{}, unsup("%s: what something that is not a pointer points at in %s", e.At, fr.f.Qualified)
		}
		// Go panics on a nil pointer.
		t.goObligation("nil", fmt.Sprintf("the pointer at %s is not nil (in %s)", e.At, fr.f.Qualified), isNilPtr(x.sort, x.term))
		return deref(x.sort, x.term), nil
	case *goreader.Select:
		x, err := t.goExpr(fr, e.X, env)
		if err != nil {
			return val{}, err
		}
		if x.sort.data == nil || e.Field >= len(x.sort.data.variants[0].fields) {
			return val{}, unsup("%s: a field of something that is not a struct in %s", e.At, fr.f.Qualified)
		}
		f := x.sort.data.variants[0].fields[e.Field]
		out := val{term: fmt.Sprintf("(%s %s)", f.sel, x.term), sort: f.sort}
		if sel := hiddenSel(x.sort, e.Field, "nil"); sel != "" {
			out.isNil = fmt.Sprintf("(%s %s)", sel, x.term)
		}
		return out, nil
	}
	return val{}, unsup("a Go expression of %s is not translated", fr.f.Qualified)
}

// index65 widens an index of a string, an integer of any Go type, to 65 bits,
// signed, where every index and every length compares as the number it is.
func index65(v val) string {
	return extend(v.term, v.sort, 65)
}

// goIndex translates s[i] of a string: the byte at i, which has to be in
// range, as Go panics otherwise.
func (t *translator) goIndex(fr *goFrame, e *goreader.Index, env map[string]val) (val, error) {
	x, err := t.goExpr(fr, e.X, env)
	if err != nil {
		return val{}, err
	}
	i, err := t.goExpr(fr, e.I, env)
	if err != nil {
		return val{}, err
	}
	if !x.sort.isStr && !x.sort.isList() || !i.sort.isInt() {
		return val{}, unsup("%s: an index of something that is neither a string nor a slice in %s", e.At, fr.f.Qualified)
	}
	at := t.goInRange(fr, x, i, e.At)
	if x.sort.isList() {
		if v, ok := t.tableAt(x, at); ok {
			return v, nil
		}
		t.nthFacts(x.term, at)
		return val{term: fmt.Sprintf("(%s %s %s)", t.nthFun(x.sort), x.term, at), sort: *x.sort.elem}, nil
	}
	return val{term: t.byteAt(x.term, at), sort: t.goSort(e.T)}, nil
}

// goLength is the length of the Go slice or array x, known of a table.
func (t *translator) goLength(x val) val {
	if n, ok := t.tableLen(x); ok {
		return n
	}
	return t.lengthOf(x)
}

// goInRange is the obligation that the index i of the string or slice x, at
// pos, is in range, as Go panics otherwise; it gives the index as a signed
// 64-bit number, which it is where the obligation holds.
func (t *translator) goInRange(fr *goFrame, x, i val, pos goreader.Pos) string {
	var n val
	if x.sort.isList() {
		n = t.goLength(x)
	} else {
		n = t.stringLength(x)
	}
	at := i.term
	bad := fmt.Sprintf("(or (bvslt %s (_ bv0 64)) (bvsge %s %s))", at, at, n.term)
	if i.sort.bits != 64 || !i.sort.signed {
		w := index65(i)
		at = extend(w, sort{bits: 65, signed: true}, 64)
		bad = fmt.Sprintf("(or (bvslt %s (_ bv0 65)) (bvsge %s %s))", w, w, extend(n.term, n.sort, 65))
	}
	t.goObligation("index", fmt.Sprintf("the index at %s is in range (in %s)", pos, fr.f.Qualified), bad)
	return at
}

// goSlice translates s[lo:hi] of a string: the bytes from lo up to hi, where
// 0 <= lo <= hi <= len(s), as Go panics otherwise.
func (t *translator) goSlice(fr *goFrame, e *goreader.Slice, env map[string]val) (val, error) {
	x, err := t.goExpr(fr, e.X, env)
	if err != nil {
		return val{}, err
	}
	if x.sort.isList() {
		return t.goSubList(fr, e, x, env)
	}
	if !x.sort.isStr {
		return val{}, unsup("%s: a slice of something that is neither a string nor a slice in %s", e.At, fr.f.Qualified)
	}
	n := t.stringLength(x)
	// The bounds compare as bit vectors of 65 bits, where every index and
	// length is the number it is; they cut the string as numbers, which they
	// are where the obligation holds: the length itself, a constant, or the
	// bit vector read as a number.
	lo, hi := "(_ bv0 65)", extend(n.term, n.sort, 65)
	loNat, hiNat := "0", fmt.Sprintf("(str.len %s)", x.term)
	if e.Lo != nil {
		v, err := t.goExpr(fr, e.Lo, env)
		if err != nil {
			return val{}, err
		}
		lo, loNat = index65(v), natOf(v)
	}
	if e.Hi != nil {
		v, err := t.goExpr(fr, e.Hi, env)
		if err != nil {
			return val{}, err
		}
		hi, hiNat = index65(v), natOf(v)
	}
	if e.Lo != nil || e.Hi != nil {
		bad := fmt.Sprintf("(not (and (bvsle (_ bv0 65) %s) (bvsle %s %s) (bvsle %s %s)))", lo, lo, hi, hi, extend(n.term, n.sort, 65))
		t.goObligation("slice", fmt.Sprintf("the bounds of the slice at %s are in range (in %s)", e.At, fr.f.Qualified), bad)
	}
	length := fmt.Sprintf("(- %s %s)", hiNat, loNat)
	if loNat == "0" {
		length = hiNat
	}
	term := fmt.Sprintf("(str.substr %s %s %s)", x.term, loNat, length)
	return val{term: term, sort: stringSort}, nil
}

// goSubList translates xs[lo:hi] of a slice: the elements from lo up to hi,
// where 0 <= lo <= hi <= len(xs). Go panics only past the capacity of xs,
// which a slice may have beyond its length; asking for the length instead
// asks more than Go does, which may withhold a proof but never makes one, and
// a slice that comes from Whisker has as much room as it has elements.
func (t *translator) goSubList(fr *goFrame, e *goreader.Slice, x val, env map[string]val) (val, error) {
	n := t.lengthOf(x)
	lo, hi := "(_ bv0 65)", extend(n.term, n.sort, 65)
	lo64, hi64 := "(_ bv0 64)", n.term
	for _, b := range []struct {
		e      goreader.Expr
		w, n64 *string
	}{{e.Lo, &lo, &lo64}, {e.Hi, &hi, &hi64}} {
		if b.e == nil {
			continue
		}
		v, err := t.goExpr(fr, b.e, env)
		if err != nil {
			return val{}, err
		}
		if !v.sort.isInt() {
			return val{}, unsup("%s: a bound of a slice that is not an integer in %s", e.At, fr.f.Qualified)
		}
		*b.w = index65(v)
		*b.n64 = extend(*b.w, sort{bits: 65, signed: true}, 64)
	}
	if e.Lo != nil || e.Hi != nil {
		// Bounds out of order, or below 0, panic in Go. One past the length
		// panics only past the capacity, which the model does not have: that
		// is the model's limit (a "capacity"), which no run confirms.
		t.goObligation("slice", fmt.Sprintf("the bounds of the slice at %s are in order (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(not (and (bvsle (_ bv0 65) %s) (bvsle %s %s)))", lo, lo, hi))
		t.goObligation("capacity", fmt.Sprintf("the slice at %s ends within the length of what it slices (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(bvsgt %s %s)", hi, extend(n.term, n.sort, 65)))
	}
	if e.Lo == nil && e.Hi == nil {
		return x, nil
	}
	term := fmt.Sprintf("(%s %s %s %s)", t.subFun(x.sort), x.term, lo64, hi64)
	t.madeBy(term, "sub", x.sort, x.term, lo64, hi64)
	t.lengthFact(x.sort, term, fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s %s) (bvsle %s %s))", lo64, lo64, hi64, hi64, n.term), fmt.Sprintf("(bvsub %s %s)", hi64, lo64))
	// A slice of a nil slice is nil; of one that is not, it is not.
	return val{term: term, sort: x.sort, isNil: x.isNil}, nil
}

// natOf is an integer that is not negative as a number of the solver's: a
// constant as it is written, anything else read from its bits.
func natOf(v val) string {
	if rest, ok := strings.CutPrefix(v.term, "(_ bv"); ok {
		if digits, _, ok := strings.Cut(rest, " "); ok {
			return digits
		}
	}
	return fmt.Sprintf("(bv2nat %s)", extend(v.term, v.sort, 64))
}

// goLit is the integer n as a bit vector of the width, wrapped into it as the
// constant's type holds it.
func goLit(n *big.Int, bits int) string {
	mod := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	u := new(big.Int).Mod(n, mod)
	return fmt.Sprintf("(_ bv%s %d)", u.String(), bits)
}

// goBinary translates a Go binary operation, which wraps at its type's width.
func (t *translator) goBinary(fr *goFrame, e *goreader.Binary, env map[string]val) (val, error) {
	x, err := t.goExpr(fr, e.X, env)
	if err != nil {
		return val{}, err
	}
	if e.Op == "&&" || e.Op == "||" {
		// Y is evaluated only when X does not decide.
		saved := t.pc
		if e.Op == "&&" {
			t.pc = and(saved, x.term)
		} else {
			t.pc = and(saved, not(x.term))
		}
		y, yerr := t.goExpr(fr, e.Y, env)
		t.pc = saved
		if yerr != nil {
			return val{}, yerr
		}
		op := "and"
		if e.Op == "||" {
			op = "or"
		}
		return val{term: fmt.Sprintf("(%s %s %s)", op, x.term, y.term), sort: boolSort}, nil
	}
	y, err := t.goExpr(fr, e.Y, env)
	if err != nil {
		return val{}, err
	}
	if e.Op == "<<" || e.Op == ">>" {
		return t.goShift(fr, e, x, y)
	}
	if !x.sort.equal(y.sort) {
		return val{}, unsup("%s: the operands of %s in %s are of different types", e.At, e.Op, fr.f.Qualified)
	}
	switch e.Op {
	case "==":
		return val{term: fmt.Sprintf("(= %s %s)", x.term, y.term), sort: boolSort}, nil
	case "!=":
		return val{term: fmt.Sprintf("(not (= %s %s))", x.term, y.term), sort: boolSort}, nil
	}
	if x.sort.isBool {
		return val{}, unsup("%s: the Go operator %s on bools is not translated", e.At, e.Op)
	}
	if x.sort.isStr {
		// Go orders strings byte by byte, as the solver orders its strings
		// of 8-bit characters.
		switch e.Op {
		case "+":
			// Joined, byte after byte. No string is long enough for the
			// two to be longer than Go allows (see lengthOf).
			return val{term: fmt.Sprintf("(str.++ %s %s)", x.term, y.term), sort: stringSort}, nil
		case "<":
			return val{term: fmt.Sprintf("(str.< %s %s)", x.term, y.term), sort: boolSort}, nil
		case "<=":
			return val{term: fmt.Sprintf("(str.<= %s %s)", x.term, y.term), sort: boolSort}, nil
		case ">":
			return val{term: fmt.Sprintf("(str.< %s %s)", y.term, x.term), sort: boolSort}, nil
		case ">=":
			return val{term: fmt.Sprintf("(str.<= %s %s)", y.term, x.term), sort: boolSort}, nil
		}
		return val{}, unsup("%s: the Go operator %s on strings is not translated", e.At, e.Op)
	}
	if x.sort.data != nil || e.X.Type().Kind == goreader.Error {
		return val{}, unsup("%s: the Go operator %s is not translated on %s", e.At, e.Op, e.X.Type())
	}
	s := x.sort
	pick := func(signed, unsigned string) string {
		if s.signed {
			return signed
		}
		return unsigned
	}
	cmp := map[string][2]string{
		"<": {"bvslt", "bvult"}, ">": {"bvsgt", "bvugt"},
		"<=": {"bvsle", "bvule"}, ">=": {"bvsge", "bvuge"},
	}
	if ops, ok := cmp[e.Op]; ok {
		return val{term: fmt.Sprintf("(%s %s %s)", pick(ops[0], ops[1]), x.term, y.term), sort: boolSort}, nil
	}
	ops := map[string]string{"+": "bvadd", "-": "bvsub", "*": "bvmul", "&": "bvand", "|": "bvor", "^": "bvxor"}
	if op, ok := ops[e.Op]; ok {
		return val{term: fmt.Sprintf("(%s %s %s)", op, x.term, y.term), sort: s}, nil
	}
	switch e.Op {
	case "&^":
		return val{term: fmt.Sprintf("(bvand %s (bvnot %s))", x.term, y.term), sort: s}, nil
	case "/", "%":
		// Dividing by zero panics. The smallest number divided by -1 wraps
		// to itself in Go, and in the solver's bvsdiv too; its remainder is 0.
		t.goObligation("divisor", fmt.Sprintf("the divisor at %s is not zero (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(= %s %s)", y.term, bvLit(0, s)))
		op := pick("bvsdiv", "bvudiv")
		if e.Op == "%" {
			op = pick("bvsrem", "bvurem")
		}
		t.dividedFacts(s, x.term, y.term)
		return val{term: fmt.Sprintf("(%s %s %s)", op, x.term, y.term), sort: s}, nil
	}
	return val{}, unsup("%s: the Go operator %s is not translated", e.At, e.Op)
}

// goShift translates x << y or x >> y. A negative count panics; a count past
// the width shifts every bit out, which >> of a signed number fills with its
// sign. Both are worked out at the wider of the two widths, where the solver's
// shifts do the same.
func (t *translator) goShift(fr *goFrame, e *goreader.Binary, x, y val) (val, error) {
	if x.sort.isBool || y.sort.isBool {
		return val{}, unsup("%s: a Go shift of a bool", e.At)
	}
	if y.sort.signed {
		t.goObligation("shift", fmt.Sprintf("the shift count at %s is not negative (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(bvslt %s %s)", y.term, bvLit(0, y.sort)))
	}
	w := max(x.sort.bits, y.sort.bits)
	count := extend(y.term, sort{bits: y.sort.bits}, w)
	var term string
	switch {
	case e.Op == "<<":
		term = fmt.Sprintf("(bvshl %s %s)", extend(x.term, x.sort, w), count)
	case x.sort.signed:
		term = fmt.Sprintf("(bvashr %s %s)", extend(x.term, x.sort, w), count)
	default:
		term = fmt.Sprintf("(bvlshr %s %s)", extend(x.term, x.sort, w), count)
	}
	return val{term: extend(term, sort{bits: w, signed: x.sort.signed}, x.sort.bits), sort: x.sort}, nil
}

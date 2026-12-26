package verify

import (
	"fmt"
	"math"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/runtime/rt"
)

// Inputs asks the solver at z3 for up to n inputs of fn, a function of prog,
// that satisfy its requires clauses, one value for each parameter: some pinned
// to the edges (0 and the limits of an integer, 0.0, the empty list and
// string), then any, each different from those found before. A contract trial
// runs them before its generated inputs. The functions the requires calls are
// expanded where they can be, one that calls itself opened inputUnfold times
// inside itself, so that an input satisfies them as they are; one that
// satisfies only what they promise is refused by the function when it is run,
// and dropped. Fewer than n come back when no more satisfy the requires, or
// the solver does not find them in limit:
// each question has a share of it, and none is asked after as many as there
// are shares were not decided; none when fn has no requires or a parameter of
// a type an input is not made of (a tuple, a struct, a sum type, a Dict). It
// returns an *Unsupported when the requires is not translated, and an
// *Interrupted, with the inputs found until then, when z3 was interrupted.
func Inputs(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, z3 string, n int, limit Limit) ([][]rt.Value, error) {
	if len(fn.Requires) == 0 || n <= 0 {
		return nil, nil
	}
	var v *Verification
	var err error
	for _, expand := range []bool{true, false} {
		t := newTranslator(prog, info, fn, expand, inputUnfold, nil, -1, false)
		t.requiresOnly = true
		if v, err = t.run(); err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	// A parameter the translation leaves out, a function, has no value in a
	// model, and an input without it is no input.
	if len(v.Params) != len(fn.Params) {
		return nil, nil
	}
	for _, p := range v.Params {
		if !inputParam(p) {
			return nil, nil
		}
	}
	o := v.Obligations[0]
	var finite strings.Builder
	for _, p := range v.Params {
		if p.Float {
			// A generated Float is finite, and so is one the solver finds.
			fmt.Fprintf(&finite, "(assert (not (or (fp.isNaN %s) (fp.isInfinite %s))))\n", p.Sym, p.Sym)
		}
	}
	var found [][]rt.Value
	var blocked strings.Builder
	var stopped error
	undecided := 0
	// ask asks for one input that satisfies extra as well, different from
	// those found, and reports whether there is one.
	ask := func(extra string) bool {
		if stopped != nil || undecided >= inputShares {
			return false
		}
		script := o.head + finite.String() + blocked.String() + extra + finish("", o.goal)
		verdict, model, _, serr := solve(z3, script, v.Params, nil, limit.Share(inputShares))
		stopped = interrupted(serr)
		if verdict == "limit" {
			undecided++
		}
		if serr != nil || verdict != "sat" {
			return false
		}
		var same []string
		for _, p := range v.Params {
			same = append(same, fmt.Sprintf("(= %s %s)", p.Sym, render(valueOf(model, p))))
		}
		fmt.Fprintf(&blocked, "(assert (not %s))\n", and(same...))
		if args, ok := modelValues(v.Params, model); ok {
			found = append(found, args)
		}
		return true
	}
	for _, pin := range edgePins(v.Params) {
		if len(found) >= n {
			return found, nil
		}
		ask("(assert " + pin + ")\n")
	}
	// Each model is blocked whether or not it is read, so this ends; a model
	// that is not read is one that cannot be run, and few are.
	for tries := 0; len(found) < n && tries < 2*n; tries++ {
		if !ask("") {
			break
		}
	}
	return found, stopped
}

// inputShares is how many parts Inputs splits its limit in, one for each
// question, until that many are not decided.
const inputShares = 4

// inputUnfold is how many times Inputs opens a function the requires calls
// inside itself: a list that function walks is found up to about that long.
// More makes the solver much slower.
const inputUnfold = 4

// inputParam reports whether a parameter is of a type an input is made of: a
// number, a Rune, a Bool, a String, or a list of them.
func inputParam(p Param) bool {
	switch {
	case p.Path != nil || p.Data != nil || p.Dict != nil || p.Fields != nil:
		return false
	case p.Elem != nil:
		return inputParam(*p.Elem)
	}
	return true
}

// edgePins are the edges an input is pinned to, one parameter at a time: 0
// and the limits of an integer, 0.0, the empty list and the empty string.
func edgePins(params []Param) []string {
	var pins []string
	for _, p := range params {
		switch {
		case p.Elem != nil:
			pins = append(pins, fmt.Sprintf("((_ is nil_%s) %s)", p.Sort, p.Sym))
		case p.Sort == "String":
			pins = append(pins, fmt.Sprintf(`(= %s "")`, p.Sym))
		case p.Float:
			pins = append(pins, fmt.Sprintf("(fp.isZero %s)", p.Sym))
		case p.Rune || p.Bits != 64:
		case p.Signed:
			pins = append(pins, fmt.Sprintf("(= %s #x0000000000000000)", p.Sym),
				fmt.Sprintf("(= %s #x8000000000000000)", p.Sym), fmt.Sprintf("(= %s #x7fffffffffffffff)", p.Sym))
		default:
			pins = append(pins, fmt.Sprintf("(= %s #x0000000000000000)", p.Sym), fmt.Sprintf("(= %s #xffffffffffffffff)", p.Sym))
		}
	}
	return pins
}

// modelValues are the values a model gives the parameters, as a run is given
// them; false when one is not read.
func modelValues(params []Param, model map[string]sexp) ([]rt.Value, bool) {
	args := make([]rt.Value, len(params))
	for i, p := range params {
		v, ok := runValue(valueOf(model, p), p)
		if !ok {
			return nil, false
		}
		args[i] = v
	}
	return args, true
}

// runValue is a value of the solver's as a run has it. A value the solver
// shares with let, as it does the tails of a long list, is read through it.
func runValue(v sexp, p Param) (rt.Value, bool) {
	v = unwrapAs(expandLets(v))
	switch {
	case p.Elem != nil:
		var items []rt.Value
		for !v.isAtom() && len(v.list) == 3 && strings.HasPrefix(v.list[0].atom, "cons_") {
			item, ok := runValue(v.list[1], *p.Elem)
			if !ok {
				return nil, false
			}
			items = append(items, item)
			v = unwrapAs(v.list[2])
		}
		if !v.isAtom() || !strings.HasPrefix(v.atom, "nil_") {
			return nil, false
		}
		return rt.NewList(items...), true
	case p.Float:
		f := floatOf(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		return rt.NewFloat(f), true
	case p.Sort == "String":
		s, ok := stringValue(v)
		if !ok {
			return nil, false
		}
		return rt.NewString(s), true
	case !v.isAtom():
		return nil, false
	case p.Sort == "Bool":
		return rt.NewBool(v.atom == "true"), v.atom == "true" || v.atom == "false"
	case !strings.HasPrefix(v.atom, "#"):
		return nil, false
	case p.Rune:
		c := number(v.atom, p).Int64()
		if !token.ValidRune(c) {
			return nil, false
		}
		return rt.NewRune(rune(c)), true
	case p.Bits == 64 && p.Signed:
		return rt.NewInt(number(v.atom, p).Int64()), true
	case p.Bits == 64:
		return rt.NewUInt(number(v.atom, p).Uint64()), true
	}
	return nil, false
}

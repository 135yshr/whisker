package verify

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go function that calls itself, directly or through others (Func.Recursive),
// cannot be expanded into what it does: its expansion would not end. A call of
// one stands instead for what its lemmas say of it.
//
// A lemma of a Go function F is a pure fn whose body is a call of F alone, on
// the fn's own parameters in order: `fn depth(i Int) Int requires ... ensures
// ... { lib.depth(i) }`. Its requires and ensures are then a theorem about F:
// on an input that satisfies the requires, F returns, without a panic, what
// satisfies the ensures.
//
// The lemma is proved by induction. F's body is expanded once, and each call
// of F in it, met directly or through the functions of its cycle, is the step:
//
//   - its arguments satisfy the lemma's requires, an obligation;
//   - a measure falls: one parameter of F, the first whose argument at the
//     first such call is not what F was given, decreases as a number of its
//     type, or as the length of a slice or a string, an obligation too. Every
//     value of a type has finitely many below it, so the calls cannot go on
//     for ever;
//   - what it returns satisfies the lemma's ensures, which is assumed.
//
// A function of the cycle other than F is expanded where it is called, and
// what it calls back is F, whose call is again the step; one that calls itself
// without going through F is refused.
//
// Elsewhere, a call of F asks that its arguments satisfy the requires of one
// of its lemmas, and what it returns is assumed to satisfy the ensures of each
// lemma whose requires they satisfy. The proof then rests on the lemmas, which
// are in Calls: it is proved only if they are. A call of a function with no
// lemma is expanded, and its cycle may come to one that has; a call of it met
// again inside its own expansion is refused.
//
// What F returns is an uninterpreted function of its arguments, which the
// ensures of the lemmas tie down: a counterexample that rests on it may not be
// a real one, and is confirmed with F's calls expanded a bounded number of
// times (see goUnfold), as a callee's contract is.
//
// The comparison with Go (DiffGo) expands F's calls up to goUnroll deep, and
// an input that goes deeper is not compared.

// goUnfold is how many calls deep a Go function that calls itself is
// expanded when a counterexample is confirmed.
const goUnfold = 32

// lemmaTarget is the Go function fn is a lemma of, if it is one of a
// recursive one.
func (t *translator) lemmaTarget(fn *ast.FuncStmt) *goreader.Func {
	if fn.Effect || len(fn.TypeParams) > 0 || len(fn.Body) != 1 || len(fn.Params) == 0 {
		return nil
	}
	var e ast.Expr
	switch s := fn.Body[0].(type) {
	case *ast.ExprStmt:
		e = s.Expr
	case *ast.ReturnStmt:
		e = s.Value
	}
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != len(fn.Params) {
		return nil
	}
	m, ok := call.Fn.(*ast.MemberExpr)
	if !ok {
		return nil
	}
	member, read := t.info.GoReadFuncs[m]
	if !read {
		return nil
	}
	for i, a := range call.Args {
		if id, isIdent := a.(*ast.Ident); !isIdent || id.Name != fn.Params[i].Name {
			return nil
		}
	}
	src, ok := t.info.GoPackages.(GoSource)
	if !ok {
		return nil
	}
	f, rej := src.ReadGo(member.Path, member.Name)
	if rej != nil || !f.Recursive {
		return nil
	}
	return f
}

// lemmasOf are the lemmas of f in the program, in the order written.
func (t *translator) lemmasOf(f *goreader.Func) []*ast.FuncStmt {
	var out []*ast.FuncStmt
	if t.program == nil {
		return nil
	}
	for _, s := range t.program.Stmts {
		if fn, ok := s.(*ast.FuncStmt); ok && t.lemmaTarget(fn) == f {
			out = append(out, fn)
		}
	}
	return out
}

// cycleOf reports whether g is in a cycle of calls with f.
func cycleOf(f, g *goreader.Func) bool {
	if f == g {
		return true
	}
	return slices.Contains(f.Reached(), g) && slices.Contains(g.Reached(), f)
}

// callGo is a call of the Go function f on the Go values args, which at
// describes (`the call of lib.F at lib/lib.go:9`), expanded unless f calls
// itself.
func (t *translator) callGo(f *goreader.Func, args []val, at string) ([]val, error) {
	if !f.Recursive {
		return t.inlineGo(f, args)
	}
	switch {
	case t.goUnroll > 0 || t.expand:
		return t.unrollGo(f, args)
	case t.proving == f && !t.provingOpen && t.inBody && t.depth == 0 && !t.inContract:
		// The lemma's own call of F: its body, once.
		t.provingOpen = true
		t.measureFrom = args
		return t.openGo(f, args)
	case t.proving == f:
		return t.stepGo(f, args, at)
	case t.proving != nil && cycleOf(t.proving, f):
		if t.goOpen[f] > 0 {
			return nil, unsup("%s calls itself without going through %s, whose lemma %s is", f.Qualified, t.proving.Qualified, t.fn.Name)
		}
		return t.openGo(f, args)
	}
	lemmas := t.lemmasOf(f)
	if len(lemmas) == 0 && t.goOpen[f] == 0 {
		// Expanded once, its cycle may go through a function with lemmas;
		// back at itself, it is refused.
		return t.openGo(f, args)
	}
	if len(lemmas) == 0 {
		return nil, unsup("%s calls itself, and no fn is a lemma of it: a lemma is a pure fn whose body is a call of %s alone, on its own parameters, whose requires and ensures are proved by induction", f.Qualified, f.Qualified)
	}
	return t.byLemmas(f, lemmas, args, at)
}

// openGo expands f, noting that it is open.
func (t *translator) openGo(f *goreader.Func, args []val) ([]val, error) {
	if t.goOpen == nil {
		t.goOpen = map[*goreader.Func]int{}
	}
	t.goOpen[f]++
	defer func() { t.goOpen[f]-- }()
	return t.inlineGo(f, args)
}

// unrollGo expands f up to a depth, for a comparison with Go or to confirm a
// counterexample: past it the path is cut, taken to be one no run reaches
// (when confirming) or one too deep to compare (see goDeep).
func (t *translator) unrollGo(f *goreader.Func, args []val) ([]val, error) {
	limit := t.goUnroll
	if limit == 0 {
		limit = goUnfold
	}
	if t.goOpen[f] >= limit {
		if t.goUnroll > 0 {
			t.goDeep = or(t.goDeep, t.pc)
		} else {
			t.reached = append(t.reached, t.guard("false"))
		}
		out := make([]val, len(f.Results))
		for i, r := range f.Results {
			out[i] = t.declare(goVar(f, fmt.Sprintf("deep.%d", i)), t.goSort(r.Type))
		}
		return out, nil
	}
	return t.openGo(f, args)
}

// lemmaParams are the arguments args of a Go call of f as the values of the
// lemma's parameters, which the bridge would have handed over as them.
func (t *translator) lemmaParams(lemma *ast.FuncStmt, f *goreader.Func, args []val) (scope, error) {
	ft, ok := t.info.FuncTypes[lemma.Name]
	if !ok || len(ft.Params) != len(args) {
		return nil, unsup("the lemma %s of %s does not take its parameters", lemma.Name, f.Qualified)
	}
	env := scope{}
	for i, p := range lemma.Params {
		ws, why := t.sortOf(ft.Params[i])
		if why != "" {
			return nil, unsup("parameter %s of the lemma %s: %s", p.Name, lemma.Name, why)
		}
		a := args[i]
		switch {
		case a.sort.equal(ws):
		case a.sort.isInt() && ws.isInt():
			// The Whisker number the Go one came from: the bridge narrowed
			// it, which it does only when it fits.
			a = val{term: extend(a.term, a.sort, ws.bits), sort: ws}
		default:
			return nil, unsup("parameter %s of the lemma %s is not what %s takes", p.Name, lemma.Name, f.Qualified)
		}
		env[p.Name] = t.define(lemma.Name+"_"+p.Name, a)
	}
	return env, nil
}

// lemmaResult is what a Go call of f returns, an uninterpreted function of its
// arguments: as Go results, and as the lemma's result.
func (t *translator) lemmaResult(lemma *ast.FuncStmt, f *goreader.Func, args []val) (goResults []val, result val, err error) {
	if len(f.Results) != 1 || f.Results[0].Type.Kind == goreader.Error {
		return nil, val{}, unsup("%s calls itself and gives more than one result, or an error, which a lemma does not speak of", f.Qualified)
	}
	gs := t.goSort(f.Results[0].Type)
	r := t.apply(goVar(f, "result"), args, gs)
	t.goAbstract = append(t.goAbstract, strings.Fields(strings.Trim(r.term, "()"))[0])
	ft := t.info.FuncTypes[lemma.Name]
	ws, why := t.sortOf(ft.Return)
	if why != "" {
		return nil, val{}, unsup("the result of the lemma %s: %s", lemma.Name, why)
	}
	w, err := fromGo(r, ws, f.Qualified)
	if err != nil {
		return nil, val{}, err
	}
	return []val{r}, w, nil
}

// clauses are the terms of the lemma's requires, and of its ensures, in env.
func (t *translator) clauses(es []ast.Expr, env scope) ([]string, error) {
	saved := t.inContract
	t.inContract = true
	defer func() { t.inContract = saved }()
	var out []string
	for _, e := range es {
		v, err := t.expr(e, env, &boolSort)
		if err != nil {
			return nil, err
		}
		out = append(out, v.term)
	}
	return out, nil
}

// stepGo is a call of F, whose lemma t.fn is, met in F's body: the step of the
// induction.
func (t *translator) stepGo(f *goreader.Func, args []val, at string) ([]val, error) {
	lemma := t.fn
	env, err := t.lemmaParams(lemma, f, args)
	if err != nil {
		return nil, err
	}
	if fell := t.decreases(f, args, at); fell != nil {
		return nil, fell
	}
	reqs, err := t.clauses(lemma.Requires, env)
	if err != nil {
		return nil, err
	}
	for i, r := range reqs {
		t.pendings = append(t.pendings, pending{
			kind: "call", desc: fmt.Sprintf("%s satisfies requires %s of %s, the lemma proved", at, ast.ExprString(lemma.Requires[i]), lemma.Name),
			goal:   and(t.pc, fmt.Sprintf("(not %s)", r)),
			assume: t.assume, reached: len(t.reached),
		})
	}
	out, w, err := t.lemmaResult(lemma, f, args)
	if err != nil {
		return nil, err
	}
	ens, err := t.clauses(lemma.Ensures, env.with(resultKey, w))
	if err != nil {
		return nil, err
	}
	for _, e := range ens {
		t.assumptions = append(t.assumptions, fmt.Sprintf("(=> %s %s)", and(append([]string{t.pc}, reqs...)...), e))
	}
	// A run that gets past the call satisfied the requires, as asked.
	if !t.inContract {
		t.reached = append(t.reached, t.guard(and(reqs...)))
	}
	return out, nil
}

// decreases asks that the measure fall from what F was given to args.
func (t *translator) decreases(f *goreader.Func, args []val, at string) error {
	from := t.measureFrom
	if len(from) != len(args) {
		return unsup("%s does not take the parameters of %s", at, f.Qualified)
	}
	if t.goMeasure < 0 {
		for i, a := range args {
			s := a.sort
			if (s.isInt() || s.isList() || s.isStr) && a.term != from[i].term {
				t.goMeasure = i
				break
			}
		}
		if t.goMeasure < 0 {
			same := true
			for i, a := range args {
				same = same && a.term == from[i].term
			}
			if !same {
				return unsup("%s changes what %s was given, but no number, slice or string of it, which is all a measure is", at, f.Qualified)
			}
			// A run that gets to the call makes it again, on the same
			// arguments, for ever.
			t.pendings = append(t.pendings, pending{
				kind: "decrease", desc: fmt.Sprintf("%s is not on what %s was given, on which it would call itself for ever", at, f.Qualified),
				goal:   t.pc,
				assume: t.assume, reached: len(t.reached),
			})
			return nil
		}
	}
	i := t.goMeasure
	a, b := from[i], args[i]
	var falls, what string
	switch {
	case a.sort.isInt():
		lt := "bvult"
		if a.sort.signed {
			lt = "bvslt"
		}
		falls, what = fmt.Sprintf("(%s %s %s)", lt, b.term, a.term), f.Params[i].Name
	case a.sort.isList():
		falls, what = fmt.Sprintf("(bvult (%s %s) (%s %s))", t.lenFun(a.sort), b.term, t.lenFun(a.sort), a.term), "the length of "+f.Params[i].Name
	default:
		t.usesStrings = true
		falls, what = fmt.Sprintf("(< (str.len %s) (str.len %s))", b.term, a.term), "the length of "+f.Params[i].Name
	}
	t.measureName = what
	t.pendings = append(t.pendings, pending{
		kind: "decrease", desc: fmt.Sprintf("%s decreases %s", at, what),
		goal:   and(t.pc, fmt.Sprintf("(not %s)", falls)),
		assume: t.assume, reached: len(t.reached),
	})
	return nil
}

// byLemmas is a call of f, which calls itself, elsewhere than in the proof of
// its own lemma: it stands for what its lemmas say.
func (t *translator) byLemmas(f *goreader.Func, lemmas []*ast.FuncStmt, args []val, at string) ([]val, error) {
	var out []val
	var some []string
	type said struct{ reqs, ens []string }
	var all []said
	for _, lemma := range lemmas {
		env, err := t.lemmaParams(lemma, f, args)
		if err != nil {
			return nil, err
		}
		reqs, err := t.clauses(lemma.Requires, env)
		if err != nil {
			return nil, err
		}
		got, w, err := t.lemmaResult(lemma, f, args)
		if err != nil {
			return nil, err
		}
		out = got
		ens, err := t.clauses(lemma.Ensures, env.with(resultKey, w))
		if err != nil {
			return nil, err
		}
		all = append(all, said{reqs, ens})
		some = append(some, and(reqs...))
		if !contains(t.calls, lemma.Name) {
			t.calls = append(t.calls, lemma.Name)
		}
		if name := fmt.Sprintf("%s (of %s)", lemma.Name, f.Qualified); !contains(t.lemmasUsed, name) {
			t.lemmasUsed = append(t.lemmasUsed, name)
		}
	}
	names := make([]string, len(lemmas))
	for i, l := range lemmas {
		names[i] = l.Name
	}
	holds := some[0]
	for _, s := range some[1:] {
		holds = or(holds, s)
	}
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: "call", desc: fmt.Sprintf("%s satisfies the requires of the lemma %s", at, strings.Join(names, " or ")),
			goal:   and(t.pc, fmt.Sprintf("(not %s)", holds)),
			assume: t.assume, reached: len(t.reached),
		})
	}
	for _, s := range all {
		for _, e := range s.ens {
			t.assumptions = append(t.assumptions, fmt.Sprintf("(=> %s %s)", and(append([]string{t.pc}, s.reqs...)...), e))
		}
	}
	if !t.inContract || t.expand {
		t.reached = append(t.reached, t.guard(holds))
	}
	return out, nil
}

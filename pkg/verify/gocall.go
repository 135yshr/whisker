package verify

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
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
	if len(e.Args) != len(f.Params) || len(sig.Params) != len(f.Params) || len(sig.Results) != len(f.Results) {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	// A run evaluates every argument before the bridge narrows any to its Go
	// parameter, so what a later argument does is met before an earlier one
	// is found not to fit.
	evaluated := make([]val, len(e.Args))
	for i, a := range e.Args {
		ws, why := t.sortOf(types.Peel(sig.Params[i].Type))
		if why != "" {
			return val{}, unsup("parameter %d of %s: %s", i+1, written, why)
		}
		v, err := t.expr(a, env, &ws)
		if err != nil {
			return val{}, err
		}
		evaluated[i] = v
	}
	args := make([]val, len(e.Args))
	for i, a := range e.Args {
		gv, err := t.toGo(evaluated[i], f.Params[i], f, a)
		if err != nil {
			return val{}, err
		}
		args[i] = gv
	}
	t.readsGo(f)
	results, err := t.inlineGo(f, args)
	if err != nil {
		return val{}, err
	}
	out := make([]val, len(results))
	for i, r := range results {
		ws, why := t.sortOf(types.Peel(sig.Results[i]))
		if why != "" {
			return val{}, unsup("the result of %s: %s", written, why)
		}
		out[i], err = fromGo(r, ws, written)
		if err != nil {
			return val{}, err
		}
	}
	if len(out) == 1 {
		return out[0], nil
	}
	tuple := val{sort: sort{elems: make([]sort, len(out))}, elems: out}
	for i, o := range out {
		tuple.sort.elems[i] = o.sort
	}
	return tuple, nil
}

// readsGo notes that the proof reads f and what it calls.
func (t *translator) readsGo(f *goreader.Func) {
	for _, g := range append([]*goreader.Func{f}, f.Reached()...) {
		name := fmt.Sprintf("%s (%s)", g.Qualified, g.At)
		if !contains(t.goReads, name) {
			t.goReads = append(t.goReads, name)
			t.goFuncs = append(t.goFuncs, g)
		}
	}
}

// goSort is the sort of a Go value of type ty.
func goSort(ty goreader.Type) sort {
	if ty.Kind == goreader.Bool {
		return boolSort
	}
	return sort{bits: ty.Bits, signed: ty.Signed}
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

// toGo hands the Whisker value v to the Go parameter p of f. A bool is a bool;
// an integer is the same number in p's type, and an obligation that it fits,
// as the bridge stops a program whose number does not.
func (t *translator) toGo(v val, p goreader.Param, f *goreader.Func, arg ast.Expr) (val, error) {
	gs := goSort(p.Type)
	if gs.isBool || v.sort.isBool {
		if gs.isBool != v.sort.isBool {
			return val{}, unsup("parameter %s of %s is a %s, and the argument %s is not", p.Name, f.Qualified, p.Type, ast.ExprString(arg))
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

// fromGo reads a Go result r back as the Whisker value of sort ws the bridge
// makes of it: a Go integer becomes the same number as an Int or a UInt, which
// it always fits.
func fromGo(r val, ws sort, written string) (val, error) {
	if r.sort.isBool || ws.isBool {
		if r.sort.isBool != ws.isBool {
			return val{}, unsup("the result of %s is not of the type it is read as", written)
		}
		return r, nil
	}
	if !ws.isInt() {
		return val{}, unsup("the result of %s is not of the type it is read as", written)
	}
	return val{term: extend(r.term, r.sort, ws.bits), sort: ws}, nil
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
}

// goFlow is what a run of Go statements comes to. done holds on the inputs
// for which the statements returned (or panicked) before their end; results
// are what they returned there, nil if they never return; env is the
// variables where they did not.
type goFlow struct {
	done    string
	results []val
	env     map[string]val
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
	if flow.results == nil {
		// Every path panics: nothing is returned, and what follows is on no
		// path a run reaches.
		out := make([]val, len(f.Results))
		for i, r := range f.Results {
			out[i] = goZero(r.Type)
		}
		return out, nil
	}
	return flow.results, nil
}

func goZero(ty goreader.Type) val {
	if ty.Kind == goreader.Bool {
		return val{term: "false", sort: boolSort}
	}
	s := goSort(ty)
	return val{term: bvLit(0, s), sort: s}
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
	done := "false"
	var results []val
	cur := env
	for _, s := range stmts {
		t.pc = and(pc, not(done))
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
			return goFlow{done: "true", results: mergeResults(done, results, vals)}, nil
		case *goreader.Panic:
			t.goObligation("panic", fmt.Sprintf("%s does not reach panic(%q) (%s)", fr.f.Qualified, s.Message, s.At), "true")
			return goFlow{done: "true", results: results}, nil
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
			ended := iteTerm(c, th.done, el.done)
			switch {
			case th.done == "true":
				cur = el.env
			case el.done == "true":
				cur = th.env
			default:
				cur = t.mergeEnv(fr, c, th.env, el.env)
			}
			done = or(done, ended)
			if !isAtom(done) {
				done = t.define("go_done", val{term: done, sort: boolSort}).term
			}
			if done == "true" {
				return goFlow{done: "true", results: results}, nil
			}
		default:
			return goFlow{}, unsup("a Go statement of %s is not translated", fr.f.Qualified)
		}
	}
	return goFlow{done: done, results: results, env: cur}, nil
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
	for name, av := range a {
		bv, ok := b[name]
		switch {
		case !ok || av.term == bv.term:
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
	if t.inContract || t.lamDepth > 0 {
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
	}
	out := make([]val, len(es))
	for i, e := range es {
		v, err := t.goExpr(fr, e, env)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// goCallExpr expands a call of a Go function from Go, and answers every result.
func (t *translator) goCallExpr(fr *goFrame, c *goreader.Call, env map[string]val) ([]val, error) {
	if len(c.Args) != len(c.Func.Params) {
		return nil, unsup("%s: the call of %s in %s has %d arguments for %d parameters", c.At, c.Func.Qualified, fr.f.Qualified, len(c.Args), len(c.Func.Params))
	}
	args := make([]val, len(c.Args))
	for i, a := range c.Args {
		v, err := t.goExpr(fr, a, env)
		if err != nil {
			return nil, err
		}
		if want := goSort(c.Func.Params[i].Type); !v.sort.equal(want) {
			return nil, unsup("%s: an argument of %s in %s is not of its parameter's type", c.At, c.Func.Qualified, fr.f.Qualified)
		}
		args[i] = v
	}
	here := t.pc
	defer func() { t.pc = here }()
	return t.inlineGo(c.Func, args)
}

// goExpr translates a Go expression.
func (t *translator) goExpr(fr *goFrame, e goreader.Expr, env map[string]val) (val, error) {
	switch e := e.(type) {
	case *goreader.Lit:
		if e.T.Kind == goreader.Bool {
			if e.Bool {
				return val{term: "true", sort: boolSort}, nil
			}
			return val{term: "false", sort: boolSort}, nil
		}
		s := goSort(e.T)
		return val{term: goLit(e.Int, s.bits), sort: s}, nil
	case *goreader.Var:
		v, ok := env[e.Name]
		if !ok {
			return val{}, unsup("%s: the Go variable %s of %s has no value here", e.At, e.Name, fr.f.Qualified)
		}
		return v, nil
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
		to := goSort(e.T)
		if to.isBool || x.sort.isBool {
			if to.isBool != x.sort.isBool {
				return val{}, unsup("%s: a Go conversion between a bool and a number", e.At)
			}
			return x, nil
		}
		return val{term: extend(x.term, x.sort, to.bits), sort: to}, nil
	case *goreader.Call:
		rs, err := t.goCallExpr(fr, e, env)
		if err != nil {
			return val{}, err
		}
		return rs[0], nil
	}
	return val{}, unsup("a Go expression of %s is not translated", fr.f.Qualified)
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

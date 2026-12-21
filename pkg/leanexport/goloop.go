package leanexport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go loop that goreader reads (goreader.For: `for i := a; i < b; i++`,
// `for i := range n`, or `for i, x := range xs`) runs its body with its index
// at a, a+1, ... up to b, b left out, both worked out once before the loop,
// and the body assigns neither the index nor what b reads. It is written as
// a definition of its own, named after the function and numbered
// (lib.AllPrintable.loop1), recursive on a counter k that runs from a up to
// the bound hi: an Int where the index is signed and a Nat where it is not,
// so that k + 1 does not wrap and Lean's omega reasons about it directly. The
// index is the counter of its Go width, Int64.ofInt k, which is exact, as k
// is in the range of the index's type between a and b. The definition takes
// as parameters the variables of the function its body reads, then hi and k.
//
// The loop is the one verify reads (see pkg/verify/goloop.go), and is written
// in the two forms verify reads:
//
//   - a search, whose body assigns nothing declared outside it, gives an
//     Option of the function's result: some with what the body returns at the
//     first iteration that returns, or none when no iteration does, and the
//     function goes on after the loop;
//   - a fold, whose body assigns variables declared outside it (For.Accs),
//     takes them as parameters after k and gives them back as the loop leaves
//     them, which the function binds again before it goes on. A fold whose
//     body also returns is not written, as verify does not read it.
//
// Where the body stops (an index out of range, a division by zero, a panic,
// a call that can stop), the definition gives .error and is written into an
// Except, as a function is (see except.go). It decreases b - k at each call,
// and k < hi holds where it calls itself, so the definition carries its own
// termination proof, `termination_by (hi - k).toNat` and `decreasing_by
// all_goals omega`, and no proof of it is asked for.

// goLoop is the loop whose body a translator writes: what the end of the body
// writes, a call of the definition at k + 1 with what the body leaves in the
// variables it carries.
type goLoop struct {
	s           *goreader.For
	name        string
	counter, hi string
	accs        []param
	// recurs is set where the end of the body is reached, and the
	// definition calls itself.
	recurs bool
}

// goLoopDef is a loop's definition: its name, the variables of the function
// it takes ahead of hi and k, those it carries after k, and the name that
// holds what a search returns.
type goLoopDef struct {
	name   string
	fixed  []param
	accs   []param
	result string
	b      *body
}

// loopArgs stands, in a call of a loop's definition inside its body, for the
// variables the definition takes, which are known once the body is written.
const loopArgs = "\x00"

// forLoop writes a loop and the statements after it.
func (t *goTranslator) forLoop(s *goreader.For, rest []goreader.Stmt) (string, *unsupported) {
	if t.loop != nil {
		return "", unsup("%s: a loop inside a loop is not supported", s.At)
	}
	if !isGoInt(s.VarType) {
		return "", unsup("%s: a loop over anything but an integer is not supported", s.At)
	}
	lean, err := t.e.goType(s.VarType)
	if err != nil {
		return "", unsup("%s: %s", s.At, err.reason)
	}
	signed := isGoSigned(s.VarType)
	lo, err := t.counter(s.From, lean, signed, s.At)
	if err != nil {
		return "", err
	}
	hi, err := t.counter(s.To, lean, signed, s.At)
	if err != nil {
		return "", err
	}
	pre := t.lines(t.st.take())
	d, err := t.loopDef(s, lean, signed)
	if err != nil {
		return "", err
	}
	parts := []string{d.name}
	for _, p := range d.fixed {
		parts = append(parts, p.name)
	}
	parts = append(parts, atom(hi), atom(lo))
	for _, a := range d.accs {
		parts = append(parts, a.name)
	}
	call := strings.Join(parts, " ")
	t.b.calls[d.name] = true
	stops := t.e.stops[d.name]
	if len(d.accs) == 0 {
		// A search: what it returns is the function's, and none goes on.
		subject := call
		if stops {
			subject = t.st.bind(call, d.b.ret)
			pre += t.lines(t.st.take())
		}
		var after string
		if after, err = t.stmts(rest); err != nil {
			return "", err
		}
		return fmt.Sprintf("%smatch %s with\n| some %s => %s\n| none =>\n%s", pre, subject, d.result, t.pure(nil, d.result), indent(after)), nil
	}
	// A fold: the variables it carries are bound again to what it leaves.
	names := make([]string, len(d.accs))
	for i, a := range d.accs {
		names[i] = a.name
	}
	lhs := names[0]
	if len(names) > 1 {
		lhs = "(" + strings.Join(names, ", ") + ")"
	}
	op := ":="
	if stops {
		op = "←"
	}
	outer := t.st.unsettle(names)
	after, err := t.stmts(rest)
	t.st.settled = outer
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%slet %s %s %s\n%s", pre, lhs, op, call, after), nil
}

// counter writes a bound of a loop as the counter: an Int of a signed index,
// a Nat of an unsigned one.
func (t *goTranslator) counter(x goreader.Expr, lean string, signed bool, at goreader.Pos) (string, *unsupported) {
	if lit, ok := x.(*goreader.Lit); ok && lit.Int != nil {
		if lit.Int.Sign() < 0 {
			return "(" + lit.Int.String() + ")", nil
		}
		return lit.Int.String(), nil
	}
	v, ty, err := t.expr(x, precAtom)
	if err != nil {
		return "", err
	}
	if ty != lean {
		return "", unsup("%s: the bounds of the loop are not of the type of its index", at)
	}
	if signed {
		return atom(v) + ".toInt", nil
	}
	return atom(v) + ".toNat", nil
}

// fresh makes up a name that the function binds nowhere, from base. Each
// loop's definition, and the match of what a search gives, is a scope of its
// own, so two loops can take the same name.
func (t *goTranslator) fresh(base string) string {
	n := base
	for i := 2; t.names[n]; i++ {
		n = fmt.Sprintf("%s%d", base, i)
	}
	return n
}

// loopDef writes the definition of a loop, once: a loop after an if is
// written in each branch, and calls the same definition.
func (t *goTranslator) loopDef(s *goreader.For, lean string, signed bool) (*goLoopDef, *unsupported) {
	if d, ok := t.loops[s]; ok {
		return d, nil
	}
	name := fmt.Sprintf("%s.loop%d", t.g.name, len(t.order)+1)
	l := &goLoop{s: s, name: name, counter: t.fresh("k"), hi: t.fresh("hi")}
	for _, a := range s.Accs {
		i := slices.IndexFunc(t.scope, func(p param) bool { return p.name == goIdent(a) })
		if i < 0 {
			return nil, unsup("%s: the loop assigns %s, which is not supported as what a loop carries from one iteration to the next", s.At, a)
		}
		l.accs = append(l.accs, t.scope[i])
	}
	sub := &goTranslator{e: t.e, g: t.g, b: &body{calls: map[string]bool{}, goDef: true}, names: t.names, loop: l, reads: map[string]bool{}, results: t.results}
	sub.monadic = t.e.stops[name]
	sub.b.monadic = sub.monadic
	sub.st = &steps{taken: sub.taken}
	counterType, of := "Int", "ofInt"
	if !signed {
		counterType, of = "Nat", "ofNat"
	}
	head := ""
	if s.Var != "_" {
		head = fmt.Sprintf("let %s : %s := %s.%s %s\n", goIdent(s.Var), lean, lean, of, l.counter)
	}
	text, err := sub.stmts(s.Body)
	if err != nil {
		return nil, err
	}
	d := &goLoopDef{name: name, accs: l.accs, b: sub.b, result: t.fresh("r")}
	// The variables of the function the body reads, in the order they were
	// bound; those it carries come after k.
	seen := map[string]bool{}
	for _, p := range t.scope {
		carried := slices.ContainsFunc(l.accs, func(a param) bool { return a.name == p.name })
		if sub.reads[p.name] && !seen[p.name] && !carried {
			seen[p.name] = true
			d.fixed = append(d.fixed, p)
		}
	}
	args := make([]string, 0, len(d.fixed)+1)
	for _, p := range d.fixed {
		args = append(args, p.name)
	}
	args = append(args, l.hi)
	text = strings.ReplaceAll(text, loopArgs, strings.Join(args, " "))

	end, ret := "none", "Option "+atom(t.b.ret)
	if len(l.accs) > 0 {
		names := make([]string, len(l.accs))
		typs := make([]string, len(l.accs))
		for i, a := range l.accs {
			names[i], typs[i] = a.name, a.typ
		}
		end, ret = strings.Join(names, ", "), strings.Join(typs, " × ")
		if len(names) > 1 {
			end = "(" + end + ")"
		}
	}
	sub.b.term = fmt.Sprintf("if %s < %s then\n%s\nelse\n%s", l.counter, l.hi, indent(head+text), indent(sub.pure(nil, end)))
	sub.b.params = append(slices.Clone(d.fixed), param{name: l.hi, typ: counterType}, param{name: l.counter, typ: counterType})
	sub.b.params = append(sub.b.params, l.accs...)
	sub.b.ret = ret
	sub.b.own = sub.st.checks > 0
	if l.recurs {
		sub.b.recursive = true
		measure := fmt.Sprintf("(%s - %s).toNat", l.hi, l.counter)
		if !signed {
			measure = l.hi + " - " + l.counter
		}
		sub.b.measure = "termination_by " + measure + "\ndecreasing_by all_goals omega"
	}
	if t.loops == nil {
		t.loops = map[*goreader.For]*goLoopDef{}
	}
	t.loops[s] = d
	t.order = append(t.order, d)
	return d, nil
}

// next writes the end of a loop's body: the call of its definition at the
// next index, with what the body leaves in the variables it carries.
func (t *goTranslator) next() string {
	l := t.loop
	l.recurs = true
	parts := []string{l.name, loopArgs, "(" + l.counter + " + 1)"}
	for _, a := range l.accs {
		parts = append(parts, a.name)
	}
	return t.lines(t.st.take()) + strings.Join(parts, " ")
}

// index writes an index of a string: as a Nat, as a number to compare with
// the string's length (an Int of a signed index), and the condition that it
// is negative, "" where it cannot be.
func (t *goTranslator) index(i goreader.Expr) (nat, num, neg string, err *unsupported) {
	if lit, ok := i.(*goreader.Lit); ok && lit.Int != nil && lit.Int.Sign() >= 0 {
		return lit.Int.String(), lit.Int.String(), "", nil
	}
	if !isGoInt(i.Type()) {
		return "", "", "", unsup("%s: an index of the type %s is not supported", i.Pos(), i.Type().Go)
	}
	v, _, err := t.expr(i, precAtom)
	if err != nil {
		return "", "", "", err
	}
	v = atom(v)
	if isGoSigned(i.Type()) {
		return v + ".toInt.toNat", v + ".toInt", v + ".toInt < 0", nil
	}
	return v + ".toNat", v + ".toNat", "", nil
}

// byteAt writes s[i] of a string, the byte at i, after .error .index where i
// is out of range, as Go panics there.
func (t *goTranslator) byteAt(x *goreader.Index) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	v, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	nat, num, neg, err := t.index(x.I)
	if err != nil {
		return "", "", err
	}
	s := atom(v)
	cond := num + " >= " + s + ".length"
	if neg != "" {
		cond = neg + " || " + cond
	}
	t.st.check(cond, "index")
	return fmt.Sprintf("%s[%s]!", s, nat), ty, nil
}

// bytesPart writes s[i:j], s[i:] or s[:j] of a string, its bytes from i up
// to j, after .error .index where a bound is out of range or i > j, as Go
// panics there.
func (t *goTranslator) bytesPart(x *goreader.Slice, parent int) (term, typ string, bad *unsupported) {
	v, ty, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	s := atom(v)
	lo, hi := x.Lo, x.Hi
	if lit, ok := lo.(*goreader.Lit); ok && lit.Int != nil && lit.Int.Sign() == 0 {
		lo = nil
	}
	var loNat, loNum, loNeg, hiNat, hiNum, hiNeg string
	if lo != nil {
		if loNat, loNum, loNeg, err = t.index(lo); err != nil {
			return "", "", err
		}
	}
	if hi != nil {
		if hiNat, hiNum, hiNeg, err = t.index(hi); err != nil {
			return "", "", err
		}
	}
	var conds []string
	add := func(c string) {
		if c != "" {
			conds = append(conds, c)
		}
	}
	var out string
	switch {
	case lo != nil && hi != nil:
		// j is at least i, which is not negative.
		add(loNeg)
		add(hiNum + " < " + loNum)
		add(hiNum + " > " + s + ".length")
		out = fmt.Sprintf("(%s.take %s).drop %s", s, hiNat, loNat)
	case lo != nil:
		add(loNeg)
		add(loNum + " > " + s + ".length")
		out = s + ".drop " + loNat
	case hi != nil:
		add(hiNeg)
		add(hiNum + " > " + s + ".length")
		out = s + ".take " + hiNat
	default:
		return v, ty, nil
	}
	t.st.check(strings.Join(conds, " || "), "index")
	if parent > precApp {
		out = "(" + out + ")"
	}
	return out, ty, nil
}

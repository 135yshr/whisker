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
//     body also returns gives a Sum, Sum.inl of what the body returns and
//     Sum.inr of what it carries where it ends, which the function matches
//     on.
//
// A loop inside a loop is a definition of its own too, numbered after the
// loop it is in (lib.F.loop2 inside lib.F.loop1), and written ahead of it. Its
// body sees what the outer body has bound: the function's variables, the outer
// loop's index (the Go variable, not the counter) and what that loop carries,
// and the outer body's own locals. Those it reads are its fixed parameters,
// and the outer definition takes, in turn, those of them it does not bind
// itself. A fold inside a loop carries what it assigns, which the outer body
// binds again; a search inside a search returns from both, the outer one
// giving some of what the inner one gives, and a return inside a fold leaves
// the fold as one of its own does, by Sum.inl. A loop inside a loop with only
// a condition, or such a loop inside any loop, is one only a Run writes (see
// run.go).
//
// A continue in the body ends the iteration where it is: it is written as the
// end of the body is, the call of the definition at k + 1 with what the loop
// carries there. A break ends the loop: it is written as the definition's
// else branch is, what a fold carries there, or none of a search, which then
// goes on after the loop as if no iteration had returned. Both refer to the
// innermost loop, whose definition they are written in, and the statements
// after an if one of whose branches breaks or continues run in its other
// branch only, as the if is written with them in each branch that runs on.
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
	s *goreader.For
	// w is set instead of s for a loop with only a condition (gowhile.go),
	// which has no counter; sum where it both carries variables and returns,
	// and direct where it ends only where it returns.
	w           *goreader.While
	sum, direct bool
	// inWhile is set where the loop has only a condition, or is inside one
	// that has.
	inWhile     bool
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
	// Go runs the init statement before it comes to the condition.
	pre := t.lines(t.st.take())
	hi, err := t.counter(s.To, lean, signed, s.At)
	if err != nil {
		return "", err
	}
	pre += t.lines(t.st.take())
	d, err := t.loopDef(s, lean, signed)
	if err != nil {
		return "", err
	}
	if t.loop != nil && t.loop.inWhile {
		t.rootOf().needsRun = true
	}
	parts := []string{d.name}
	for _, p := range d.fixed {
		parts = append(parts, varRef(p.name))
	}
	parts = append(parts, atom(hi), atom(lo))
	for _, a := range d.accs {
		parts = append(parts, varRef(a.name))
	}
	call := strings.Join(parts, " ")
	t.b.calls[d.name] = true
	stops := t.e.stops[d.name]
	if stops {
		call = t.st.lift(call, t.e.run[d.name])
	}
	if len(d.accs) == 0 {
		if !t.givesBack() {
			// Nothing returns out of it, or the loop it is in would.
			return t.forEffect(call, d, stops, pre, rest)
		}
		// A search: what it returns is the function's, and none goes on. In
		// a loop, it is what that one returns.
		subject := call
		if stops {
			subject = t.st.bind(call, d.b.ret)
			pre += t.lines(t.st.take())
		}
		var after string
		if after, err = t.stmts(rest); err != nil {
			return "", err
		}
		return fmt.Sprintf("%smatch %s with\n| some %s => %s\n| none =>\n%s", pre, subject, d.result, t.pure(nil, t.back(d.result)), indent(after)), nil
	}
	names := make([]string, len(d.accs))
	for i, a := range d.accs {
		names[i] = a.name
	}
	lhs := names[0]
	if len(names) > 1 {
		lhs = "(" + strings.Join(names, ", ") + ")"
	}
	if returns(s.Body) {
		// It carries and returns: Sum.inl of what it returns, and Sum.inr of
		// what it leaves, which goes on.
		subject := call
		if stops {
			subject = t.st.bind(call, d.b.ret)
			pre += t.lines(t.st.take())
		}
		outer := t.st.unsettle(names)
		after, bad := t.stmts(rest)
		t.st.settled = outer
		if bad != nil {
			return "", bad
		}
		return fmt.Sprintf("%smatch %s with\n| Sum.inl %s => %s\n| Sum.inr %s =>\n%s", pre, subject, d.result, t.pure(nil, t.back(d.result)), lhs, indent(after)), nil
	}
	// A fold: the variables it carries are bound again to what it leaves.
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
	return fmt.Sprintf("%slet %s %s %s\n%s", pre, lhs, op, call, afterLet(after)), nil
}

// givesBack reports whether what a loop inside the one being written returns
// can be returned here: at the top of the function, and in any loop but one
// that only carries variables, which nothing returns out of.
func (t *goTranslator) givesBack() bool {
	l := t.loop
	return l == nil || len(l.accs) == 0 || l.sum || l.direct
}

// back writes r, what a loop inside the one being written returns, as this
// one returns it.
func (t *goTranslator) back(r string) string {
	switch l := t.loop; {
	case l == nil || l.direct:
		return r
	case l.sum:
		return "Sum.inl " + atom(r)
	}
	return "some " + atom(r)
}

// forEffect writes a loop, called as call, that nothing returns out of and
// whose value nothing reads, and the statements after it: it is run for where
// it stops, or does not end.
func (t *goTranslator) forEffect(call string, d *goLoopDef, stops bool, pre string, rest []goreader.Stmt) (string, *unsupported) {
	after, err := t.stmts(rest)
	if err != nil {
		return "", err
	}
	if !stops {
		return pre + after, nil
	}
	return fmt.Sprintf("%slet _ : %s ← %s\n%s", pre, d.b.ret, call, afterLet(after)), nil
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
	root := t.rootOf()
	if d, ok := root.loops[s]; ok {
		t.readAll(d)
		return d, nil
	}
	root.numbered++
	name := fmt.Sprintf("%s.loop%d", t.g.name, root.numbered)
	l := &goLoop{s: s, name: name, counter: t.fresh("k"), hi: t.fresh("hi"), inWhile: t.loop != nil && t.loop.inWhile}
	l.sum = len(s.Accs) > 0 && returns(s.Body)
	for _, a := range s.Accs {
		i := slices.IndexFunc(t.scope, func(p param) bool { return p.name == goIdent(a) })
		if i < 0 {
			return nil, unsup("%s: the loop assigns %s, which is not supported as what a loop carries from one iteration to the next", s.At, a)
		}
		l.accs = append(l.accs, t.scope[i])
	}
	// The body sees what the function has bound so far, and its index: a
	// loop inside it takes what it reads of them as parameters.
	sub := &goTranslator{e: t.e, g: t.g, b: &body{calls: map[string]bool{}, goDef: true}, names: t.names, loop: l, reads: map[string]bool{}, results: t.results, root: root}
	sub.scope = slices.Clone(t.scope)
	if s.Var != "_" {
		sub.scope = append(sub.scope, param{name: goIdent(s.Var), typ: lean})
	}
	sub.monadic = t.e.stops[name]
	sub.b.monadic = sub.monadic
	sub.b.run = t.e.run[name]
	sub.st = &steps{taken: sub.taken, once: true, inRun: sub.b.run}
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
	bound := map[string]bool{goIdent(s.Var): true}
	goNames(s.Body, bound)
	if why := sub.hiddenBy(d, bound); why != "" {
		return nil, unsup("%s: %s", s.At, why)
	}
	args := make([]string, 0, len(d.fixed)+1)
	for _, p := range d.fixed {
		args = append(args, varRef(p.name))
	}
	args = append(args, l.hi)
	text = strings.ReplaceAll(text, loopArgs, strings.Join(args, " "))

	ret := "Option " + atom(root.b.ret)
	if len(l.accs) > 0 {
		typs := make([]string, len(l.accs))
		for i, a := range l.accs {
			typs[i] = a.typ
		}
		ret = strings.Join(typs, " × ")
		if l.sum {
			ret = "Sum " + atom(root.b.ret) + " " + atom(ret)
		}
	}
	sub.b.term = fmt.Sprintf("if %s < %s then\n%s\nelse\n%s", l.counter, l.hi, indent(head+text), indent(sub.pure(nil, l.end())))
	sub.b.params = append(slices.Clone(d.fixed), param{name: l.hi, typ: counterType}, param{name: l.counter, typ: counterType})
	sub.b.params = append(sub.b.params, l.accs...)
	sub.b.ret = ret
	sub.b.own = sub.st.checks > 0
	if l.recurs {
		sub.b.recursive = true
	}
	// A Run ends in partial_fixpoint, and needs no measure.
	if l.recurs && !sub.b.run {
		measure := fmt.Sprintf("(%s - %s).toNat", l.hi, l.counter)
		if !signed {
			measure = l.hi + " - " + l.counter
		}
		sub.b.measure = "termination_by " + measure + "\ndecreasing_by all_goals omega"
	}
	if root.loops == nil {
		root.loops = map[*goreader.For]*goLoopDef{}
	}
	root.loops[s] = d
	root.order = append(root.order, d)
	t.readAll(d)
	return d, nil
}

// rootOf is the translator of the function, whose loops are those of the
// loops of its loops too.
func (t *goTranslator) rootOf() *goTranslator {
	if t.root != nil {
		return t.root
	}
	return t
}

// readAll notes, in a loop's body, that the call of the definition d of a
// loop inside it reads what d takes: the loop's own definition takes them in
// turn.
func (t *goTranslator) readAll(d *goLoopDef) {
	if t.reads == nil {
		return
	}
	for _, p := range d.fixed {
		t.reads[p.name] = true
	}
	for _, a := range d.accs {
		t.reads[a.name] = true
	}
}

// end writes what a loop gives where it ends, past its last index or at a
// break: none of a search, and what a fold carries, as it is there.
func (l *goLoop) end() string {
	if len(l.accs) == 0 {
		return "none"
	}
	names := make([]string, len(l.accs))
	for i, a := range l.accs {
		names[i] = varRef(a.name)
	}
	out := names[0]
	if len(names) > 1 {
		out = "(" + strings.Join(names, ", ") + ")"
	}
	if l.sum {
		return "Sum.inr " + out
	}
	return out
}

// next writes the end of a loop's body: the call of its definition at the
// next index, with what the body leaves in the variables it carries.
func (t *goTranslator) next() string {
	l := t.loop
	l.recurs = true
	parts := []string{l.name, loopArgs}
	if l.w == nil {
		parts = append(parts, "("+l.counter+" + 1)")
	}
	for _, a := range l.accs {
		parts = append(parts, varRef(a.name))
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

// bytesPart writes s[i:j], s[i:] or s[:j] of a string, its bytes from i up
// to j, or of a slice, its elements, after .error .index where a bound is out
// of range or i > j, as Go panics there.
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
	// past is the condition that the upper bound is past the length.
	past := ""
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
		past = hiNum + " > " + s + ".length"
		out = fmt.Sprintf("(%s.take %s).drop %s", s, hiNat, loNat)
	case lo != nil:
		add(loNeg)
		add(loNum + " > " + s + ".length")
		out = s + ".drop " + loNat
	case hi != nil:
		add(hiNeg)
		past = hiNum + " > " + s + ".length"
		out = s + ".take " + hiNat
	default:
		return v, ty, nil
	}
	// A slice may have room past its length, where Go does not stop. A string
	// or an array has none.
	if past != "" && x.X.Type().Kind == goreader.SliceKind {
		t.b.stricter = true
	}
	// Where the slice is one []rune(s) made, the comparison with Go tells
	// this place apart from any other (see Result.Probe).
	spare := past != "" && x.X.Type().Kind == goreader.SliceKind && madeOfString(x.X, t.g.f)
	if spare {
		t.e.spare = true
	}
	if !spare || !t.e.opts.probe {
		add(past)
	}
	if len(conds) > 0 {
		t.st.check(strings.Join(conds, " || "), "index")
	}
	if spare && t.e.opts.probe {
		t.st.check(past, "shift")
	}
	if parent > precApp {
		out = "(" + out + ")"
	}
	return out, ty, nil
}

// madeOfString reports whether x, in the function f, is for certain what
// []rune(s) made: the conversion itself, or a variable of f that nothing
// gives any other value. A parameter, and a variable that is written into or
// sliced over, is not for certain.
func madeOfString(x goreader.Expr, f *goreader.Func) bool {
	if _, ok := x.(*goreader.Runes); ok {
		return true
	}
	v, ok := x.(*goreader.Var)
	if !ok || slices.ContainsFunc(f.Params, func(p goreader.Param) bool { return p.Name == v.Name }) {
		return false
	}
	made, other := false, false
	var read func([]goreader.Stmt)
	read = func(list []goreader.Stmt) {
		for _, s := range list {
			switch s := s.(type) {
			case *goreader.Assign:
				for i, n := range s.Targets {
					if n != v.Name {
						continue
					}
					if len(s.Targets) == len(s.Values) {
						if _, ok := s.Values[i].(*goreader.Runes); ok {
							made = true
							continue
						}
					}
					other = true
				}
			case *goreader.If:
				read(s.Then)
				read(s.Else)
			case *goreader.For:
				other = other || s.Var == v.Name
				read(s.Body)
			case *goreader.While:
				read(s.Body)
			}
		}
	}
	read(f.Body)
	return made && !other
}

// returns reports whether the statements hold a return, in a branch or a loop
// too.
func returns(stmts []goreader.Stmt) bool {
	for _, s := range stmts {
		switch s := s.(type) {
		case *goreader.Return:
			return true
		case *goreader.If:
			if returns(s.Then) || returns(s.Else) {
				return true
			}
		case *goreader.For:
			if returns(s.Body) {
				return true
			}
		case *goreader.While:
			if returns(s.Body) {
				return true
			}
		}
	}
	return false
}

package leanexport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go loop with only a condition (goreader.While: `for cond { ... }`, or
// `for { ... }`, whose condition is true) runs its body while cond holds,
// each iteration from what the one before left in the variables declared
// outside it that the body assigns (While.Accs). It is written as a
// definition of its own, named and
// numbered as a loop of goloop.go is (lib.Halve.loop1), which takes the
// variables of the function its body reads, then those it carries, and calls
// itself with what an iteration leaves in them:
//
//	def lib.Halve.loop1 (n : Int64) (c : Int64) : Int64 × Int64 :=
//	  if n > 0 then
//	    let n : Int64 := n / 2
//	    let c : Int64 := c + 1
//	    lib.Halve.loop1 n c
//	  else
//	    (n, c)
//
// What it gives is that of a loop of goloop.go: some of what the body returns,
// or none, where it carries nothing; what it carries, where it does not
// return; and where it does both, a Sum of the two, Sum.inl of what the body
// returns and Sum.inr of what the loop carries where it ends, which the
// function matches on. A loop without a condition that does not break ends
// only where it returns: it gives what the function returns, and is the
// function's last statement.
//
// Inside a loop, or holding one, or where no proof that it ends could exist
// (see gotermination.go), it is written into Whisker.Run (see run.go), as are
// the loops with only a condition of a function that is.
//
// Nothing bounds the number of its iterations, so Lean must be shown that the
// definition terminates. Verify looks for a measure of the loop on the inputs
// a program gives, but a Lean definition terminates on every input, without
// the loop's invariant, and export does not run Lean to see that a clause it
// would write is taken: so the definition is written with no termination
// proof, as a recursive function of the program is, and `prove` asks for one
// (`### termination lib.Halve.loop1`). Where no proof of it could exist, the
// loop is written into Whisker.Run instead (see gotermination.go).

// whileLoop writes a loop with only a condition and the statements after it.
func (t *goTranslator) whileLoop(s *goreader.While, rest []goreader.Stmt) (string, *unsupported) {
	d, err := t.whileDef(s)
	if err != nil {
		return "", err
	}
	if t.loop != nil {
		t.rootOf().needsRun = true
	} else if unseen, calls := t.endsUnseen(s); unseen {
		t.needsRun = true
	} else {
		t.b.runIfStops = append(t.b.runIfStops, calls...)
	}
	parts := []string{d.name}
	for _, p := range d.fixed {
		parts = append(parts, varRef(p.name))
	}
	names := make([]string, len(d.accs))
	for i, a := range d.accs {
		names[i] = a.name
	}
	for _, n := range names {
		parts = append(parts, varRef(n))
	}
	call := strings.Join(parts, " ")
	t.b.calls[d.name] = true
	stops := t.e.stops[d.name]
	if stops {
		call = t.st.lift(call, t.e.run[d.name])
	}
	pre := ""
	if endsByReturn(s) {
		// What follows it is never reached.
		switch {
		case t.loop == nil && stops:
			return call, nil
		case t.loop == nil:
			return t.pure(nil, call), nil
		case !t.givesBack():
			// It returns nowhere, and so does not end.
			return t.forEffect(call, d, stops, pre, rest)
		}
		subject := call
		if stops {
			subject = t.st.bind(call, d.b.ret)
		}
		return t.pure(t.st.take(), t.back(subject)), nil
	}
	lhs := ""
	if len(names) == 1 {
		lhs = names[0]
	} else if len(names) > 1 {
		lhs = "(" + strings.Join(names, ", ") + ")"
	}
	if len(names) > 0 && !returns(s.Body) {
		// It carries and does not return: what it leaves is bound again.
		op := ":="
		if stops {
			op = "←"
		}
		outer := t.st.unsettle(names)
		after, bad := t.stmts(rest)
		t.st.settled = outer
		if bad != nil {
			return "", bad
		}
		return fmt.Sprintf("let %s %s %s\n%s", lhs, op, call, afterLet(after)), nil
	}
	if len(names) == 0 && !t.givesBack() {
		return t.forEffect(call, d, stops, pre, rest)
	}
	subject := call
	if stops {
		subject = t.st.bind(call, d.b.ret)
		pre = t.lines(t.st.take())
	}
	if len(names) == 0 {
		// It carries nothing: what it returns is the function's, and none
		// goes on.
		after, bad := t.stmts(rest)
		if bad != nil {
			return "", bad
		}
		return fmt.Sprintf("%smatch %s with\n| some %s => %s\n| none =>\n%s", pre, subject, d.result, t.pure(nil, t.back(d.result)), indent(after)), nil
	}
	// It carries and returns: Sum.inl of what it returns, which is the
	// function's, and Sum.inr of what it leaves, which goes on.
	outer := t.st.unsettle(names)
	after, err := t.stmts(rest)
	t.st.settled = outer
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%smatch %s with\n| Sum.inl %s => %s\n| Sum.inr %s =>\n%s", pre, subject, d.result, t.pure(nil, t.back(d.result)), lhs, indent(after)), nil
}

// whileDef writes the definition of a loop with only a condition, once: a
// loop after an if is written in each branch, and calls the same definition.
func (t *goTranslator) whileDef(s *goreader.While) (*goLoopDef, *unsupported) {
	root := t.rootOf()
	if d, ok := root.whiles[s]; ok {
		t.readAll(d)
		return d, nil
	}
	root.numbered++
	name := fmt.Sprintf("%s.loop%d", t.g.name, root.numbered)
	l := &goLoop{w: s, name: name, direct: endsByReturn(s), inWhile: true}
	l.sum = !l.direct && len(s.Accs) > 0 && returns(s.Body)
	for _, a := range s.Accs {
		i := slices.IndexFunc(t.scope, func(p param) bool { return p.name == goVar(a) })
		if i < 0 {
			return nil, unsup("%s: the loop assigns %s, which is not supported as what a loop carries from one iteration to the next", s.At, a)
		}
		l.accs = append(l.accs, t.scope[i])
	}
	sub := &goTranslator{e: t.e, g: t.g, b: &body{calls: map[string]bool{}, goDef: true}, names: t.names, loop: l, reads: map[string]bool{}, results: t.results, root: root}
	sub.scope = slices.Clone(t.scope)
	sub.monadic = t.e.stops[name]
	sub.b.monadic = sub.monadic
	sub.b.run = t.e.run[name]
	sub.b.while = true
	sub.st = &steps{taken: sub.taken, once: true, inRun: sub.b.run}
	var text string
	if s.NoCond {
		body, err := sub.stmts(s.Body)
		if err != nil {
			return nil, err
		}
		text = body
	} else {
		cond, _, err := sub.expr(s.Cond, 0)
		if err != nil {
			return nil, err
		}
		pre := sub.lines(sub.st.take())
		var then, other string
		sub.st.assuming(sub.settles(s.Cond, true), func() { then, err = sub.stmts(s.Body) })
		if err != nil {
			return nil, err
		}
		sub.st.assuming(sub.settles(s.Cond, false), func() { other = sub.pure(nil, l.end()) })
		text = fmt.Sprintf("%sif %s then\n%s\nelse\n%s", pre, cond, indent(then), indent(other))
	}
	d := &goLoopDef{name: name, accs: l.accs, b: sub.b, result: t.fresh("r")}
	// The variables of the function the body reads, in the order they were
	// bound; those it carries come after them.
	seen := map[string]bool{}
	for _, p := range t.scope {
		carried := slices.ContainsFunc(l.accs, func(a param) bool { return a.name == p.name })
		if sub.reads[p.name] && !seen[p.name] && !carried {
			seen[p.name] = true
			d.fixed = append(d.fixed, p)
		}
	}
	bound := map[string]bool{}
	goNames(s.Body, bound)
	if why := sub.hiddenBy(d, bound); why != "" {
		return nil, unsup("%s: %s", s.At, why)
	}
	args := ""
	for _, p := range d.fixed {
		args += " " + varRef(p.name)
	}
	text = strings.ReplaceAll(text, " "+loopArgs, args)

	var ret string
	typs := make([]string, len(l.accs))
	for i, a := range l.accs {
		typs[i] = a.typ
	}
	switch {
	case l.direct:
		ret = root.b.ret
	case len(l.accs) == 0:
		ret = "Option " + atom(root.b.ret)
	case l.sum:
		ret = "Sum " + atom(root.b.ret) + " " + atom(strings.Join(typs, " × "))
	default:
		ret = strings.Join(typs, " × ")
	}
	sub.b.term = text
	sub.b.params = append(slices.Clone(d.fixed), l.accs...)
	sub.b.ret = ret
	sub.b.own = sub.st.checks > 0
	// Its termination is left to the proof: see above.
	sub.b.recursive = l.recurs
	if root.whiles == nil {
		root.whiles = map[*goreader.While]*goLoopDef{}
	}
	root.whiles[s] = d
	root.order = append(root.order, d)
	t.readAll(d)
	return d, nil
}

// endsByReturn reports whether the loop s ends only where it returns (or
// stops): it has no condition and does not break.
func endsByReturn(s *goreader.While) bool {
	return s.NoCond && !breaks(s.Body)
}

// breaks reports whether the statements hold a break, in a branch too.
func breaks(stmts []goreader.Stmt) bool {
	for _, s := range stmts {
		switch s := s.(type) {
		case *goreader.Break:
			return true
		case *goreader.If:
			if breaks(s.Then) || breaks(s.Else) {
				return true
			}
		}
	}
	return false
}

package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// The builtins over a list that take a function (map, filter and fold) are translated as recursive functions
// over the list datatype, as len is, with the function given to them inlined:
//
//	map(xs, f)       = [] when xs is empty, else f(head) :: map(rest, f)
//	filter(xs, p)    = [] when xs is empty, else head :: filter(rest, p) if p(head)
//	fold(xs, a, f)   = a when xs is empty, else fold(rest, f(a, head), f)
//
// The function is a lambda, a named pure function or a parameter of a function
// type; it is applied once, to constants standing for an element (and for the
// accumulator), and the term that gives is written into a function of those
// parameters, so the recursive function applies it to each element.
//
// What the function can do wrong (an overflow, a division by zero, a call that
// breaks the requires of a named function) happens at some element, with the
// accumulator the run had reached there. Each such obligation is therefore not
// asked of the constants but of a recursive predicate that is true when it
// fails at any element, with the accumulator folded up to it, so it is checked
// for every element and no more than the program does. What was learnt on the
// way through the body (a divisor that is not zero) holds in that predicate
// only, never of the code after the call.
//
// The length of what map and filter return is stated as a fact (the same, and
// at most that of the list), since the solver cannot find it by itself.

// defRec is a define-fun made by define or defineAs.
type defRec struct{ name, sort, term string }

// isListBuiltin reports whether name is a builtin translated here.
func isListBuiltin(name string) bool {
	switch name {
	case "map", "parMap", "filter", "fold":
		return true
	}
	return false
}

// letSpan writes term in the scope of the defs made from mark up to end, as
// letIn does.
func (t *translator) letSpan(mark, end int, term string) string {
	for i := end - 1; i >= mark; i-- {
		d := t.defRecs[i]
		term = fmt.Sprintf("(let ((%s %s)) %s)", d.name, d.term, term)
	}
	return term
}

// letIn writes term in the scope of the defs made since mark, as nested lets,
// so that the result stands without them.
func (t *translator) letIn(mark int, term string) string {
	for i := len(t.defRecs) - 1; i >= mark; i-- {
		d := t.defRecs[i]
		term = fmt.Sprintf("(let ((%s %s)) %s)", d.name, d.term, term)
	}
	return term
}

func (t *translator) listBuiltin(name string, e *ast.CallExpr, env scope) (val, error) {
	// parMap answers exactly what map answers, on several goroutines, so it
	// is translated as map; a reason names it as the program wrote it.
	kind := name
	if name == "parMap" {
		kind = "map"
	}
	fold := kind == "fold"
	want := 2
	if fold {
		want = 3
	}
	if len(e.Args) != want {
		return val{}, unsup("%s is not fully applied", name)
	}
	xs, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if xs.fn != nil || !xs.sort.isList() {
		return val{}, unsup("%s of something that is not a list is not supported", name)
	}
	fv, ok, err := t.fnValue(e.Args[want-1], env)
	if err != nil {
		return val{}, err
	}
	if !ok {
		return val{}, unsup("%s is given a function that is not a lambda, a named function or a parameter of a function type", name)
	}
	elem := *xs.sort.elem
	if elem.isTuple() {
		return val{}, unsup("%s of a list of tuples is not supported", name)
	}
	var init val
	if fold {
		init, err = t.expr(e.Args[1], env, t.argHint(fv, 0))
		if err != nil {
			return val{}, err
		}
		if init.fn != nil || init.sort.isTuple() {
			return val{}, unsup("%s starts from a function or a tuple, which is not supported", name)
		}
	}

	defMark, reachedMark, pendMark, assumeMark := len(t.defRecs), len(t.reached), len(t.pendings), len(t.assumptions)
	e0 := t.declare("elem", elem)
	args := []val{e0}
	var acc val
	if fold {
		acc = t.declare("acc", init.sort)
		args = []val{acc, e0}
	}
	// The application is written as the function applied to what it is given,
	// not as the call of the builtin, so that a reason does not name the
	// builtin.
	applied := &ast.CallExpr{Token: e.Token, Fn: e.Args[want-1], Args: []ast.Expr{&ast.Ident{Name: "element"}}}
	if fold {
		applied.Args = []ast.Expr{&ast.Ident{Name: "acc"}, &ast.Ident{Name: "element"}}
	}
	bytesTaken := t.bytesTaken
	t.perElement++
	out, err := t.applyFn(fv, args, applied)
	t.perElement--
	if err != nil {
		return val{}, err
	}
	// What toBytes says of a string in the function is said where the
	// function is translated, not where it is applied to each element, so a
	// model's bytes there are not the strings' (see bytesAgree).
	if t.bytesTaken != bytesTaken {
		t.bytesLoose = true
	}
	if out.fn != nil || out.sort.isTuple() {
		return val{}, unsup("the function given to %s returns a function or a tuple, which is not supported", name)
	}
	switch {
	case kind == "map" && (hasFloat(out.sort) || out.sort.holdsDict()):
		// A list of these is refused as a type (see sortPath): the solver's =
		// on it would compare Floats as bit patterns, or dicts, which a
		// program cannot.
		return val{}, unsup("the function given to %s returns a Float or a dict, or a value that holds a dict, and a list of them is not supported", name)
	case kind == "filter" && !out.sort.isBool:
		return val{}, unsup("the function given to %s does not return a bool", name)
	case fold && !out.sort.equal(init.sort):
		return val{}, unsup("the function given to %s returns something of another sort than what it starts from", name)
	}

	// params are what the function and the failure predicates take.
	params := fmt.Sprintf("(%s %s)", e0.term, elem.smt())
	if fold {
		params = fmt.Sprintf("(%s %s) %s", acc.term, init.sort.smt(), params)
	}
	step := t.fresh(name)
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s (%s) %s %s)", step, params, out.sort.smt(), t.letIn(defMark, out.term)))

	list := xs.sort.smt()
	const l = "l"
	head := hd(xs.sort, l)
	rest := tl(xs.sort, l)
	// onRest calls fun on the rest of the list, with the accumulator a as it is
	// after the head; onAll calls it on the whole list.
	onRest := func(fun string) string {
		if fold {
			return fmt.Sprintf("(%s %s (%s a %s))", fun, rest, step, head)
		}
		return fmt.Sprintf("(%s %s)", fun, rest)
	}
	onAll := func(fun string) string {
		if fold {
			return fmt.Sprintf("(%s %s %s)", fun, xs.term, init.term)
		}
		return fmt.Sprintf("(%s %s)", fun, xs.term)
	}
	stepped := fmt.Sprintf("(%s %s)", step, head)
	listParams := fmt.Sprintf("(%s %s)", l, list)
	if fold {
		stepped = fmt.Sprintf("(%s a %s)", step, head)
		listParams += fmt.Sprintf(" (a %s)", init.sort.smt())
	}

	// A failure at some element, whatever element: at the k-th of the list,
	// k in range. A function that cannot fail leaves a goal that is false by
	// itself, which needs no induction to refute. A fold fails with the
	// accumulator it has reached there, which is itself a fold over the first k
	// elements. The same is also said of the list as a predicate that is true
	// when it fails at the head or later; the two are one condition, written
	// twice because the solver refutes the one or the other, not always both,
	// on a list it knows or on one it does not.
	// A list written out is walked to its end by the predicate alone; the k-th
	// element of one the solver does not know is where the other form helps.
	literal := strings.HasPrefix(xs.term, "(cons_") || xs.term == nilOf(xs.sort)
	var upTo string
	if fold {
		upTo = t.fresh(name + "_upto")
	}
	n := sort{bits: 64, signed: true}
	var k val
	if len(t.pendings) > pendMark {
		k = t.declare("k", n)
		if fold {
			body := fmt.Sprintf("(ite (= k %s) a (%s %s (%s a %s) (bvsub k %s)))", bvLit(0, n), upTo, rest, step, head, bvLit(1, n))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s ((%s %s) (a %s) (k (_ BitVec 64))) %s %s)", upTo, l, list, init.sort.smt(), init.sort.smt(), body))
		}
	}
	for i := pendMark; i < len(t.pendings); i++ {
		p := &t.pendings[i]
		hyps := append(append([]string{}, t.assumptions[assumeMark:]...), t.reached[reachedMark:p.reached]...)
		bad := t.fresh("bad")
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s (%s) Bool %s)", bad, params, t.letIn(defMark, and(append(hyps, p.goal)...))))
		inRange := and(fmt.Sprintf("(bvsge %s %s)", k.term, bvLit(0, n)), fmt.Sprintf("(bvslt %s %s)", k.term, t.lengthOf(xs).term))
		at := fmt.Sprintf("(%s %s %s)", t.nthFun(xs.sort), xs.term, k.term)
		if !fold {
			p.goal = and(inRange, fmt.Sprintf("(%s %s)", bad, at))
		} else {
			rec := t.fresh("bad_in")
			body := fmt.Sprintf("(ite %s false (or (%s a %s) %s))", isNil(xs.sort, l), bad, head, onRest(rec))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s (%s) Bool %s)", rec, listParams, body))
			if literal {
				p.goal = onAll(rec)
			} else {
				p.goal = and(inRange, fmt.Sprintf("(%s (%s %s %s %s) %s)", bad, upTo, xs.term, init.term, k.term, at), onAll(rec))
			}
		}
		p.reached = reachedMark
	}
	t.reached = t.reached[:reachedMark]

	fun := t.fresh(kind + "_of")
	switch kind {
	case "map":
		rs := sort{elem: &out.sort}
		t.need(rs)
		body := fmt.Sprintf("(ite %s %s (cons_%s %s %s))", isNil(xs.sort, l), nilOf(rs), rs.smt(), stepped, onRest(fun))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s (%s) %s %s)", fun, listParams, rs.smt(), body))
		res := val{term: onAll(fun), sort: rs}
		t.assumptions = append(t.assumptions, fmt.Sprintf("(= %s %s)", t.lengthOf(res).term, t.lengthOf(xs).term))
		return res, nil
	case "filter":
		keep := fmt.Sprintf("(cons_%s %s %s)", list, head, onRest(fun))
		body := fmt.Sprintf("(ite %s %s (ite %s %s %s))", isNil(xs.sort, l), nilOf(xs.sort), stepped, keep, onRest(fun))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s (%s) %s %s)", fun, listParams, list, body))
		res := val{term: onAll(fun), sort: xs.sort}
		t.assumptions = append(t.assumptions, fmt.Sprintf("(bvsle %s %s)", t.lengthOf(res).term, t.lengthOf(xs).term))
		if strings.HasPrefix(xs.term, "(bytes_of ") {
			// What the solver knows of the bytes of a string is what each
			// element is (see toBytes), so it cannot see that a filter of them
			// keeps none, though no element passes: that takes induction over
			// the list. Every element is a byte, so if no byte passes, the
			// filter keeps nothing. It is said of this list alone, and the
			// condition is over the bytes 0 to 255, not over the list: a
			// solver can decide that, where a quantifier over lists inside one
			// over indexes is beyond some versions of z3.
			t.assumptions = append(t.assumptions, fmt.Sprintf(
				"(=> (forall ((b (_ BitVec 64))) (=> (and (bvsge b %s) (bvsle b %s)) (not (%s b)))) (= %s %s))",
				bvLit(0, n), bvLit(255, n), step, res.term, nilOf(xs.sort)))
			// And what Go reads of the string, a byte at an index, is tied to
			// the same filter, should the script read one (see gotypes.go).
			x := strings.TrimSuffix(strings.TrimPrefix(xs.term, "(bytes_of "), ")")
			t.byteFilters = append(t.byteFilters, byteFilterLemma(x, step, res.term, nilOf(xs.sort), t.stringLength(val{term: x, sort: stringSort}).term))
		}
		if strings.HasPrefix(xs.term, "(utf8_from_") {
			// The same of the runes of a string, which Go reads with a range
			// over it, the element at an index (see goloop.go): the filter
			// keeps none exactly when no element at an index in range passes,
			// true of every list by induction on it.
			t.runeFilters = append(t.runeFilters, runeFilter{sort: xs.sort, lemma: fmt.Sprintf(
				"(= (= %s %s) (forall ((k (_ BitVec 64))) (=> (and (bvsge k (_ bv0 64)) (bvslt k %s)) (not (%s (%s %s k))))))",
				res.term, nilOf(xs.sort), t.lengthOf(xs).term, step, "nth_"+xs.sort.smt(), xs.term)})
		}
		return res, nil
	}
	body := fmt.Sprintf("(ite %s a %s)", isNil(xs.sort, l), onRest(fun))
	t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s (%s) %s %s)", fun, listParams, init.sort.smt(), body))
	return val{term: onAll(fun), sort: init.sort}, nil
}

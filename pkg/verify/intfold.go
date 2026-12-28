package verify

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// The integer image of a script (intimage.go) states the time model and the
// Go that computes on it as integers, with every definition a macro. Where a
// theorem fixes most of what goes in, the solver still weighs each division
// and each wrap as if it did not: it learns that a number lies between two
// bounds, but does not fold the quotient that follows from it, and the next
// division needs it again. foldImage folds them before the solver is asked:
// it reads each assertion with the definitions put in, as a sum of terms
// with integer coefficients, and the bounds the script asserts of its
// constants; a quotient or remainder whose dividend lies within one multiple
// of the divisor is folded, as is a comparison or a choice the bounds
// decide, a sum whose terms cancel, and a selector or tester of a
// constructor. Each fold holds in every model of the script, whose top-level
// assertions hold in it, so the folded script is satisfied by the models of
// the script and by no others.

// fnode is a term of the folded script, interned: two terms are one fnode
// when they are written alike.
type fnode struct {
	id   int
	op   string // "lin", "true", "false", "le", "eq", "sym", "app", "lit"
	head string // the symbol of a "sym", the function of an "app", the text of a "lit"
	args []*fnode
	lin  *flin // of a "lin", and the difference of a "le" (≤ 0) or an "eq" (= 0)
}

// flin is a sum of terms, each an fnode that is not a sum times a coefficient,
// and a constant.
type flin struct {
	c     *big.Int
	terms []fterm // by the id of the atom
}

type fterm struct {
	atom *fnode
	k    *big.Int
}

// finterval is a range of integers; a nil end is unbounded.
type finterval struct{ lo, hi *big.Int }

type folder struct {
	nodes      map[string]*fnode
	defs       map[string]sexp // the definitions by name: parameters and body
	params     map[string][]string
	consts     map[string]bool // declared constants of sort Int
	ints       map[string]bool // functions with an Int result, left as they are
	ctors      map[string][]string
	sels       map[string]string  // each selector, and its constructor
	bounds     map[int]finterval  // of each atom, from the assertions
	finite     map[int][]*big.Int // the values an assertion holds an atom to, when they are few
	finiteAtom map[int]*fnode
	memo       map[string]*fnode
	ivals      map[int]finterval
	steps      int
}

// errFold gives up the fold of a script.
type errFold struct{ why string }

const foldSteps = 2_000_000

func newFolder() *folder {
	return &folder{nodes: map[string]*fnode{}, defs: map[string]sexp{}, params: map[string][]string{},
		consts: map[string]bool{}, ints: map[string]bool{}, ctors: map[string][]string{}, sels: map[string]string{},
		bounds: map[int]finterval{}, finite: map[int][]*big.Int{}, finiteAtom: map[int]*fnode{}}
}

// foldImage is image folded, or "" where it could not be.
func foldImage(image string) string {
	folded, _ := foldImageWhy(image)
	return folded
}

// foldImageWhy is image folded, or "" and why it could not be.
func foldImageWhy(image string) (folded, why string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(errFold)
			if !ok {
				panic(r)
			}
			folded, why = "", e.why
		}
	}()
	f := newFolder()
	type line struct {
		text, mark string
		assert     *sexp
	}
	var lines []line
	for l := range strings.SplitSeq(strings.TrimSuffix(image, "\n"), "\n") {
		body, mark := splitComment(l)
		tops := readSexps(body)
		if len(tops) != 1 || tops[0].isAtom() || len(tops[0].list) == 0 {
			lines = append(lines, line{text: l})
			continue
		}
		c := tops[0]
		switch c.list[0].atom {
		case "assert":
			if len(c.list) == 2 && closed(body) {
				a := c.list[1]
				lines = append(lines, line{text: l, mark: mark, assert: &a})
				continue
			}
		case "define-fun":
			// Of one over several lines, as those of JSON are, the rest of
			// the body is not read here: it is left a function by its name.
			if len(c.list) == 5 && closed(body) {
				var ps []string
				for _, p := range c.list[2].list {
					ps = append(ps, p.list[0].atom)
				}
				f.defs[c.list[1].atom], f.params[c.list[1].atom] = c.list[4], ps
			}
		case "declare-const":
			if len(c.list) == 3 && c.list[2].atom == "Int" {
				f.consts[c.list[1].atom] = true
			}
		case "declare-fun", "define-fun-rec":
			if len(c.list) >= 4 && c.list[3].atom == "Int" {
				f.ints[c.list[1].atom] = true
			}
		case "declare-datatypes":
			f.datatypes(c)
		}
		lines = append(lines, line{text: l})
	}
	// The bounds come from the assertions that are in every question the
	// script is put as (see askIn): those without a mark.
	// An assertion a bound is learned of is kept as it is: folded with that
	// bound, it would be true.
	source := map[int]bool{}
	for pass := 0; pass < 2; pass++ {
		f.memo, f.ivals = map[string]*fnode{}, map[int]finterval{}
		for i, l := range lines {
			if l.assert != nil && l.mark == "" && f.learn(f.eval(*l.assert, nil)) {
				source[i] = true
			}
		}
	}
	f.memo, f.ivals = map[string]*fnode{}, map[int]finterval{}
	var out strings.Builder
	if split := f.splitOn(); split != nil && !slices.ContainsFunc(lines, func(l line) bool { return l.assert != nil && l.mark != "" }) {
		// A term the script holds to a few values: the script is the
		// disjunction of it at each, which fold further.
		var cases []*fnode
		kept := f.bounds[split.id]
		for _, v := range f.finite[split.id] {
			// The equation is made before the bound it sets, which would
			// fold it to true.
			f.memo, f.ivals = map[string]*fnode{}, map[int]finterval{}
			f.bounds[split.id] = kept
			parts := []*fnode{f.equal(split, f.constant(v))}
			f.memo, f.ivals = map[string]*fnode{}, map[int]finterval{}
			f.bounds[split.id] = finterval{v, v}
			for i, l := range lines {
				if l.assert != nil && !source[i] {
					parts = append(parts, f.eval(*l.assert, nil))
				}
			}
			cases = append(cases, f.and(parts))
		}
		f.bounds[split.id] = kept
		done := false
		for i, l := range lines {
			switch {
			case l.assert == nil || source[i]:
				out.WriteString(l.text + "\n")
			case !done:
				fmt.Fprintf(&out, "(assert %s)\n", f.printShared(f.or(cases)))
				done = true
			}
		}
		if out.Len() > 8<<20 {
			panic(errFold{"too large"})
		}
		return out.String(), ""
	}
	for i, l := range lines {
		if l.assert == nil || source[i] {
			out.WriteString(l.text + "\n")
			continue
		}
		text := f.printShared(f.eval(*l.assert, nil))
		if out.Len() > 8<<20 {
			panic(errFold{"too large"})
		}
		mark := ""
		if l.mark != "" {
			mark = " " + l.mark
		}
		fmt.Fprintf(&out, "(assert %s)%s\n", text, mark)
	}
	return out.String(), ""
}

// closed reports whether every parenthesis line opens is closed on it.
func closed(line string) bool {
	depth, in := 0, false
	for i := range len(line) {
		switch c := line[i]; {
		case c == '"':
			in = !in
		case in:
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
	}
	return depth == 0
}

func (f *folder) datatypes(c sexp) {
	if len(c.list) != 3 {
		return
	}
	for _, d := range c.list[2].list {
		if len(d.list) == 3 && d.list[0].atom == "par" {
			// (par (X) (ctors...)): a datatype with parameters, whose
			// constructors are the last element.
			d = d.list[2]
		}
		for _, ctor := range d.list {
			if !ctor.isAtom() && len(ctor.list) == 0 {
				panic(errFold{"an empty constructor"})
			}
			if ctor.isAtom() {
				f.ctors[ctor.atom] = nil
				continue
			}
			var fields []string
			for _, fl := range ctor.list[1:] {
				if fl.isAtom() || len(fl.list) != 2 {
					panic(errFold{"a field that is not (name sort)"})
				}
				fields = append(fields, fl.list[0].atom)
				f.sels[fl.list[0].atom] = ctor.list[0].atom
				if len(fl.list) == 2 && fl.list[1].atom == "Int" {
					f.ints[fl.list[0].atom] = true
				}
			}
			f.ctors[ctor.list[0].atom] = fields
		}
	}
}

// intern is the fnode written so.
func (f *folder) intern(n *fnode) *fnode {
	var key strings.Builder
	key.WriteString(n.op + " " + n.head)
	for _, a := range n.args {
		fmt.Fprintf(&key, " %d", a.id)
	}
	if n.lin != nil {
		key.WriteString(" | " + n.lin.c.String())
		for _, t := range n.lin.terms {
			fmt.Fprintf(&key, " %d:%s", t.atom.id, t.k)
		}
	}
	if m, ok := f.nodes[key.String()]; ok {
		return m
	}
	n.id = len(f.nodes) + 1
	f.nodes[key.String()] = n
	return n
}

func (f *folder) boolean(b bool) *fnode {
	if b {
		return f.intern(&fnode{op: "true"})
	}
	return f.intern(&fnode{op: "false"})
}

func (f *folder) constant(c *big.Int) *fnode {
	return f.intern(&fnode{op: "lin", lin: &flin{c: c}})
}

// asLin is n as a sum: itself where it is one, else one term of it.
func (f *folder) asLin(n *fnode) *flin {
	if n.op == "lin" {
		return n.lin
	}
	return &flin{c: new(big.Int), terms: []fterm{{n, big.NewInt(1)}}}
}

// sum is a·x + b·y.
func sumLin(a *big.Int, x *flin, b *big.Int, y *flin) *flin {
	r := &flin{c: new(big.Int).Add(new(big.Int).Mul(a, x.c), new(big.Int).Mul(b, y.c))}
	byID := map[int]*fterm{}
	add := func(k *big.Int, ts []fterm) {
		for _, t := range ts {
			v := new(big.Int).Mul(k, t.k)
			if e, ok := byID[t.atom.id]; ok {
				e.k.Add(e.k, v)
				continue
			}
			byID[t.atom.id] = &fterm{t.atom, v}
		}
	}
	add(a, x.terms)
	add(b, y.terms)
	for _, t := range byID {
		if t.k.Sign() != 0 {
			r.terms = append(r.terms, *t)
		}
	}
	slices.SortFunc(r.terms, func(p, q fterm) int { return p.atom.id - q.atom.id })
	return r
}

func (f *folder) linNode(l *flin) *fnode {
	if len(l.terms) == 1 && l.c.Sign() == 0 && l.terms[0].k.Cmp(big.NewInt(1)) == 0 {
		return l.terms[0].atom
	}
	return f.intern(&fnode{op: "lin", lin: l})
}

func (f *folder) positive(n *fnode) bool {
	c, ok := f.isConst(n)
	return ok && c.Sign() > 0
}

func (f *folder) isConst(n *fnode) (*big.Int, bool) {
	if n.op == "lin" && len(n.lin.terms) == 0 {
		return n.lin.c, true
	}
	return nil, false
}

// interval is the range of an integer term.
func (f *folder) interval(n *fnode) finterval {
	if iv, ok := f.ivals[n.id]; ok {
		return iv
	}
	var iv finterval
	switch {
	case n.op == "lin":
		iv = finterval{new(big.Int).Set(n.lin.c), new(big.Int).Set(n.lin.c)}
		for _, t := range n.lin.terms {
			a := f.interval(t.atom)
			lo, hi := a.lo, a.hi
			if t.k.Sign() < 0 {
				lo, hi = hi, lo
			}
			if iv.lo != nil && lo != nil {
				iv.lo.Add(iv.lo, new(big.Int).Mul(t.k, lo))
			} else {
				iv.lo = nil
			}
			if iv.hi != nil && hi != nil {
				iv.hi.Add(iv.hi, new(big.Int).Mul(t.k, hi))
			} else {
				iv.hi = nil
			}
		}
	case n.op == "app" && (n.head == "div" || n.head == "mod") && f.positive(n.args[1]):
		c, _ := f.isConst(n.args[1])
		a := f.interval(n.args[0])
		if n.head == "mod" {
			iv = finterval{new(big.Int), new(big.Int).Sub(c, big.NewInt(1))}
		} else {
			if a.lo != nil {
				iv.lo = floorDiv(a.lo, c)
			}
			if a.hi != nil {
				iv.hi = floorDiv(a.hi, c)
			}
		}
	case n.op == "app" && n.head == "ite":
		a, b := f.interval(n.args[1]), f.interval(n.args[2])
		iv = finterval{minEnd(a.lo, b.lo, true), minEnd(a.hi, b.hi, false)}
	default:
		if b, ok := f.bounds[n.id]; ok {
			iv = b
		}
	}
	if b, ok := f.bounds[n.id]; ok && n.op != "sym" {
		iv = meet(iv, b)
	}
	f.ivals[n.id] = iv
	return iv
}

// splitOn is the term held to the fewest values, more than one, or nil.
func (f *folder) splitOn() *fnode {
	var best *fnode
	for id, vs := range f.finite {
		if len(vs) > 1 && (best == nil || len(vs) < len(f.finite[best.id]) || len(vs) == len(f.finite[best.id]) && id < best.id) {
			best = f.finiteAtom[id]
		}
	}
	return best
}

// minEnd is the lower of two lower ends (lo) or the higher of two upper
// ends: the hull.
func minEnd(a, b *big.Int, lo bool) *big.Int {
	if a == nil || b == nil {
		return nil
	}
	if (a.Cmp(b) < 0) == lo {
		return a
	}
	return b
}

func meet(a, b finterval) finterval {
	r := a
	if b.lo != nil && (r.lo == nil || b.lo.Cmp(r.lo) > 0) {
		r.lo = b.lo
	}
	if b.hi != nil && (r.hi == nil || b.hi.Cmp(r.hi) < 0) {
		r.hi = b.hi
	}
	return r
}

func floorDiv(a, c *big.Int) *big.Int {
	// Euclidean, as SMT's div is: the floor, for c > 0.
	q, _ := new(big.Int).DivMod(a, c, new(big.Int))
	return q
}

// learn notes the bounds an assertion puts on a term: a conjunction of
// comparisons of a multiple of one term with a constant, or a disjunction of
// equations of one term with constants.
func (f *folder) learn(n *fnode) bool {
	switch n.op {
	case "app":
		switch n.head {
		case "and":
			learned := false
			for _, a := range n.args {
				learned = f.learn(a) || learned
			}
			return learned
		case "or":
			var hull *finterval
			var atom *fnode
			for _, a := range n.args {
				if a.op != "eq" || len(a.lin.terms) != 1 || (atom != nil && a.lin.terms[0].atom != atom) {
					return false
				}
				t := a.lin.terms[0]
				v, r := new(big.Int).QuoRem(new(big.Int).Neg(a.lin.c), t.k, new(big.Int))
				if r.Sign() != 0 {
					continue
				}
				atom = t.atom
				if hull == nil {
					hull = &finterval{v, new(big.Int).Set(v)}
				} else {
					hull.lo, hull.hi = minEnd(hull.lo, v, true), minEnd(hull.hi, v, false)
				}
			}
			if atom != nil && hull != nil {
				f.bound(atom, *hull)
				if len(n.args) <= 16 {
					var vs []*big.Int
					for _, a := range n.args {
						t := a.lin.terms[0]
						v, r := new(big.Int).QuoRem(new(big.Int).Neg(a.lin.c), t.k, new(big.Int))
						if r.Sign() == 0 && !slices.ContainsFunc(vs, func(w *big.Int) bool { return w.Cmp(v) == 0 }) {
							vs = append(vs, v)
						}
					}
					f.finite[atom.id], f.finiteAtom[atom.id] = vs, atom
				}
				return true
			}
		}
	case "le", "eq":
		if len(n.lin.terms) != 1 {
			return false
		}
		t := n.lin.terms[0]
		// k·x + c ≤ 0.
		negc := new(big.Int).Neg(n.lin.c)
		var iv finterval
		if t.k.Sign() > 0 {
			iv.hi = floorDiv(negc, t.k)
			if n.op == "eq" {
				iv.lo = new(big.Int).Neg(floorDiv(n.lin.c, t.k))
			}
		} else {
			// -k·x + c ≤ 0 with k > 0: x ≥ c/k.
			k := new(big.Int).Neg(t.k)
			iv.lo = ceilDiv(n.lin.c, k)
			if n.op == "eq" {
				iv.hi = floorDiv(n.lin.c, k)
			}
		}
		f.bound(t.atom, iv)
		return true
	}
	return false
}

func ceilDiv(a, k *big.Int) *big.Int {
	return new(big.Int).Neg(floorDiv(new(big.Int).Neg(a), k))
}

func (f *folder) bound(atom *fnode, iv finterval) {
	f.bounds[atom.id] = meet(f.bounds[atom.id], iv)
}

type fenv struct {
	names map[string]*fnode
	up    *fenv
}

func (e *fenv) lookup(name string) (*fnode, bool) {
	for s := e; s != nil; s = s.up {
		if n, ok := s.names[name]; ok {
			return n, true
		}
	}
	return nil, false
}

// eval is e folded.
func (f *folder) eval(e sexp, env *fenv) *fnode {
	f.steps++
	if f.steps > foldSteps {
		panic(errFold{"too long"})
	}
	if e.isAtom() {
		return f.atom(e.atom, env)
	}
	if len(e.list) == 0 {
		panic(errFold{"()"})
	}
	if !e.list[0].isAtom() {
		h := e.list[0]
		if len(h.list) == 3 && h.list[0].atom == "_" && h.list[1].atom == "is" && len(e.list) == 2 {
			x := f.eval(e.list[1], env)
			if x.op == "app" {
				if _, ok := f.ctors[x.head]; ok {
					return f.boolean(x.head == h.list[2].atom)
				}
			}
			if x.op == "sym" {
				if _, ok := f.ctors[x.head]; ok {
					return f.boolean(x.head == h.list[2].atom)
				}
			}
		}
		return f.opaque(e, env)
	}
	head, args := e.list[0].atom, e.list[1:]
	ev := func(i int) *fnode { return f.eval(args[i], env) }
	switch head {
	case "forall", "exists", "_", "as":
		if env != nil {
			panic(errFold{"a quantifier under a let"})
		}
		return f.intern(&fnode{op: "lit", head: sexpText(e)})
	case "let":
		in := &fenv{names: map[string]*fnode{}, up: env}
		for _, b := range args[0].list {
			in.names[b.list[0].atom] = f.eval(b.list[1], env)
		}
		return f.eval(args[1], in)
	case "+", "-":
		if head == "-" && len(args) == 1 {
			return f.linNode(sumLin(big.NewInt(-1), f.asLin(ev(0)), big.NewInt(0), &flin{c: new(big.Int)}))
		}
		acc := f.asLin(ev(0))
		k := big.NewInt(1)
		if head == "-" {
			k = big.NewInt(-1)
		}
		for i := 1; i < len(args); i++ {
			acc = sumLin(big.NewInt(1), acc, k, f.asLin(ev(i)))
		}
		return f.linNode(acc)
	case "*":
		k := big.NewInt(1)
		var rest []*fnode
		for i := range args {
			n := ev(i)
			if c, ok := f.isConst(n); ok {
				k = new(big.Int).Mul(k, c)
				continue
			}
			rest = append(rest, n)
		}
		switch len(rest) {
		case 0:
			return f.constant(k)
		case 1:
			return f.linNode(sumLin(k, f.asLin(rest[0]), big.NewInt(0), &flin{c: new(big.Int)}))
		}
		return f.linNode(sumLin(k, f.asLin(f.intern(&fnode{op: "app", head: "*", args: rest})), big.NewInt(0), &flin{c: new(big.Int)}))
	case "div", "mod":
		if len(args) != 2 {
			return f.opaque(e, env)
		}
		return f.divmod(head, ev(0), ev(1))
	case "<=", "<", ">=", ">":
		if len(args) != 2 {
			return f.opaque(e, env)
		}
		a, b := f.asLin(ev(0)), f.asLin(ev(1))
		var d *flin
		switch head {
		case "<=":
			d = sumLin(big.NewInt(1), a, big.NewInt(-1), b)
		case "<":
			d = sumLin(big.NewInt(1), a, big.NewInt(-1), b)
			d.c.Add(d.c, big.NewInt(1))
		case ">=":
			d = sumLin(big.NewInt(1), b, big.NewInt(-1), a)
		default:
			d = sumLin(big.NewInt(1), b, big.NewInt(-1), a)
			d.c.Add(d.c, big.NewInt(1))
		}
		return f.le(d)
	case "=", "distinct":
		if len(args) != 2 {
			if head == "=" {
				var parts []*fnode
				for i := 1; i < len(args); i++ {
					parts = append(parts, f.equal(ev(0), ev(i)))
				}
				return f.and(parts)
			}
			return f.opaque(e, env)
		}
		eq := f.equal(ev(0), ev(1))
		if head == "distinct" {
			return f.not(eq)
		}
		return eq
	case "and", "or":
		var parts []*fnode
		for i := range args {
			parts = append(parts, ev(i))
		}
		if head == "and" {
			return f.and(parts)
		}
		return f.or(parts)
	case "not":
		return f.not(ev(0))
	case "=>":
		// Right-associative: a ⇒ (b ⇒ c).
		r := ev(len(args) - 1)
		for i := len(args) - 2; i >= 0; i-- {
			r = f.or([]*fnode{f.not(ev(i)), r})
		}
		return r
	case "ite":
		c := ev(0)
		switch c.op {
		case "true":
			return ev(1)
		case "false":
			return ev(2)
		}
		return f.ite(c, ev(1), ev(2))
	}
	if sel, ok := f.sels[head]; ok && len(args) == 1 {
		x := ev(0)
		if x.op == "app" && x.head == sel {
			for i, name := range f.ctors[sel] {
				if name == head {
					return x.args[i]
				}
			}
		}
		return f.app(head, []*fnode{x}, f.ints[head])
	}
	if body, ok := f.defs[head]; ok {
		ps := f.params[head]
		if len(ps) != len(args) {
			panic(errFold{"arity of " + head})
		}
		vals := make([]*fnode, len(args))
		var key strings.Builder
		key.WriteString(head)
		for i := range args {
			vals[i] = ev(i)
			fmt.Fprintf(&key, " %d", vals[i].id)
		}
		if m, ok := f.memo[key.String()]; ok {
			return m
		}
		in := &fenv{names: map[string]*fnode{}}
		for i, p := range ps {
			in.names[p] = vals[i]
		}
		r := f.eval(body, in)
		f.memo[key.String()] = r
		return r
	}
	return f.opaque(e, env)
}

// divmod is a quotient or a remainder.
func (f *folder) divmod(head string, a, b *fnode) *fnode {
	c, ok := f.isConst(b)
	if !ok || c.Sign() <= 0 {
		return f.app(head, []*fnode{a, b}, true)
	}
	if ac, ok := f.isConst(a); ok {
		q, m := new(big.Int).DivMod(ac, c, new(big.Int))
		if head == "div" {
			return f.constant(q)
		}
		return f.constant(m)
	}
	iv := f.interval(a)
	if iv.lo != nil && iv.hi != nil {
		if q := floorDiv(iv.lo, c); q.Cmp(floorDiv(iv.hi, c)) == 0 {
			if head == "div" {
				return f.constant(q)
			}
			return f.linNode(sumLin(big.NewInt(1), f.asLin(a), big.NewInt(1), &flin{c: new(big.Int).Neg(new(big.Int).Mul(q, c))}))
		}
	}
	return f.linNode(f.asLin(f.intern(&fnode{op: "app", head: head, args: []*fnode{a, b}})))
}

// ite is a choice by c, which is not a constant. Within each branch, a
// choice by c is the one c makes there.
func (f *folder) ite(c, a, b *fnode) *fnode {
	switch c.op {
	case "true":
		return a
	case "false":
		return b
	}
	a, b = f.assume(a, c, true, map[int]*fnode{}), f.assume(b, c, false, map[int]*fnode{})
	if a == b {
		return a
	}
	if c.op == "app" && c.head == "not" {
		c, a, b = c.args[0], b, a
	}
	n := f.intern(&fnode{op: "app", head: "ite", args: []*fnode{c, a, b}})
	if a.op == "lin" || b.op == "lin" {
		return f.linNode(f.asLin(n))
	}
	return n
}

// assume is n with each choice by c made as c is truth.
func (f *folder) assume(n, c *fnode, truth bool, done map[int]*fnode) *fnode {
	if r, ok := done[n.id]; ok {
		return r
	}
	if n == c {
		return f.boolean(truth)
	}
	var r *fnode
	switch n.op {
	case "lin":
		acc := &flin{c: new(big.Int).Set(n.lin.c)}
		for _, t := range n.lin.terms {
			acc = sumLin(big.NewInt(1), acc, t.k, f.asLin(f.assume(t.atom, c, truth, done)))
		}
		r = f.linNode(acc)
	case "le", "eq":
		d := &flin{c: new(big.Int).Set(n.lin.c)}
		for _, t := range n.lin.terms {
			d = sumLin(big.NewInt(1), d, t.k, f.asLin(f.assume(t.atom, c, truth, done)))
		}
		if n.op == "le" {
			r = f.le(d)
		} else {
			r = f.equal(f.linNode(d), f.constant(new(big.Int)))
		}
	case "app":
		args := make([]*fnode, len(n.args))
		same := true
		for i, a := range n.args {
			args[i] = f.assume(a, c, truth, done)
			same = same && args[i] == a
		}
		switch {
		case same:
			r = n
		case n.head == "ite":
			r = f.ite(args[0], args[1], args[2])
		case n.head == "div" || n.head == "mod":
			r = f.divmod(n.head, args[0], args[1])
		case n.head == "and":
			r = f.and(args)
		case n.head == "or":
			r = f.or(args)
		case n.head == "not":
			r = f.not(args[0])
		case n.head == "=":
			r = f.equal(args[0], args[1])
		default:
			if sel, ok := f.sels[n.head]; ok && len(args) == 1 && args[0].op == "app" && args[0].head == sel {
				for i, name := range f.ctors[sel] {
					if name == n.head {
						r = args[0].args[i]
					}
				}
			}
			if r == nil {
				r = f.intern(&fnode{op: "app", head: n.head, args: args})
			}
		}
	default:
		r = n
	}
	done[n.id] = r
	return r
}

// atom is a symbol or a literal.
func (f *folder) atom(a string, env *fenv) *fnode {
	if n, ok := env.lookup(a); ok {
		return n
	}
	switch {
	case a == "true":
		return f.boolean(true)
	case a == "false":
		return f.boolean(false)
	case isDigits(a) || strings.HasPrefix(a, "-") && len(a) > 1 && isDigits(a[1:]):
		n, _ := new(big.Int).SetString(a, 10)
		return f.constant(n)
	case strings.HasPrefix(a, `"`):
		return f.intern(&fnode{op: "lit", head: a})
	}
	if body, ok := f.defs[a]; ok && len(f.params[a]) == 0 {
		if m, ok := f.memo[a]; ok {
			return m
		}
		r := f.eval(body, nil)
		f.memo[a] = r
		return r
	}
	if fields, ok := f.ctors[a]; ok && len(fields) == 0 {
		return f.intern(&fnode{op: "sym", head: a})
	}
	n := f.intern(&fnode{op: "sym", head: a})
	if f.consts[a] {
		return f.linNode(f.asLin(n))
	}
	return n
}

// opaque is an application the fold does not read, of its arguments folded.
func (f *folder) opaque(e sexp, env *fenv) *fnode {
	if !e.list[0].isAtom() {
		var args []*fnode
		for _, a := range e.list[1:] {
			args = append(args, f.eval(a, env))
		}
		return f.app(sexpText(e.list[0]), args, false)
	}
	head := e.list[0].atom
	var args []*fnode
	for _, a := range e.list[1:] {
		args = append(args, f.eval(a, env))
	}
	isInt := f.ints[head] || head == "bv2nat" || head == "str.len" || head == "str.to_code" || head == "str.to_int" || head == "str.indexof" || head == "abs"
	return f.app(head, args, isInt)
}

func (f *folder) app(head string, args []*fnode, isInt bool) *fnode {
	n := f.intern(&fnode{op: "app", head: head, args: args})
	if isInt {
		return f.linNode(f.asLin(n))
	}
	return n
}

// le is d ≤ 0.
func (f *folder) le(d *flin) *fnode {
	n := f.intern(&fnode{op: "lin", lin: d})
	iv := f.interval(n)
	if iv.hi != nil && iv.hi.Sign() <= 0 {
		return f.boolean(true)
	}
	if iv.lo != nil && iv.lo.Sign() > 0 {
		return f.boolean(false)
	}
	return f.intern(&fnode{op: "le", lin: d})
}

func (f *folder) equal(a, b *fnode) *fnode {
	if a == b {
		return f.boolean(true)
	}
	if a.op == "lin" || b.op == "lin" {
		d := sumLin(big.NewInt(1), f.asLin(a), big.NewInt(-1), f.asLin(b))
		n := f.intern(&fnode{op: "lin", lin: d})
		iv := f.interval(n)
		if iv.lo != nil && iv.hi != nil && iv.lo.Sign() == 0 && iv.hi.Sign() == 0 {
			return f.boolean(true)
		}
		if iv.lo != nil && iv.lo.Sign() > 0 || iv.hi != nil && iv.hi.Sign() < 0 {
			return f.boolean(false)
		}
		return f.intern(&fnode{op: "eq", lin: d})
	}
	ka, kb := f.ctorOf(a), f.ctorOf(b)
	if ka != "" && kb != "" {
		if ka != kb {
			return f.boolean(false)
		}
		var parts []*fnode
		if a.op == "app" {
			for i := range a.args {
				parts = append(parts, f.equal(a.args[i], b.args[i]))
			}
		}
		return f.and(parts)
	}
	if a.op == "lit" && b.op == "lit" && strings.HasPrefix(a.head, `"`) && strings.HasPrefix(b.head, `"`) {
		return f.boolean(a.head == b.head)
	}
	if (a.op == "true" || a.op == "false") && (b.op == "true" || b.op == "false") {
		return f.boolean(a.op == b.op)
	}
	return f.intern(&fnode{op: "app", head: "=", args: []*fnode{a, b}})
}

// ctorOf is the constructor n is made by, or "".
func (f *folder) ctorOf(n *fnode) string {
	if n.op == "app" || n.op == "sym" {
		if fields, ok := f.ctors[n.head]; ok && (n.op == "app" || len(fields) == 0) {
			return n.head
		}
	}
	return ""
}

// flatten is the operands of an n-ary op over parts, flattened and each once,
// with unit dropped; nil where one of them is absorb. Each operand counts
// against the fold's steps, since flattening can make long operand lists.
func (f *folder) flatten(op, absorb, unit string, parts []*fnode) []*fnode {
	kept := []*fnode{}
	seen := map[int]bool{}
	var add func(p *fnode) bool
	add = func(p *fnode) bool {
		f.steps++
		if f.steps > foldSteps {
			panic(errFold{"too long"})
		}
		switch p.op {
		case absorb:
			return false
		case unit:
			return true
		}
		if p.op == "app" && p.head == op {
			for _, a := range p.args {
				if !add(a) {
					return false
				}
			}
			return true
		}
		if !seen[p.id] {
			seen[p.id] = true
			kept = append(kept, p)
		}
		return true
	}
	for _, p := range parts {
		if !add(p) {
			return nil
		}
	}
	return kept
}

func (f *folder) and(parts []*fnode) *fnode {
	kept := f.flatten("and", "false", "true", parts)
	if kept == nil {
		return f.boolean(false)
	}
	switch len(kept) {
	case 0:
		return f.boolean(true)
	case 1:
		return kept[0]
	}
	return f.intern(&fnode{op: "app", head: "and", args: kept})
}

func (f *folder) or(parts []*fnode) *fnode {
	kept := f.flatten("or", "true", "false", parts)
	if kept == nil {
		return f.boolean(true)
	}
	switch len(kept) {
	case 0:
		return f.boolean(false)
	case 1:
		return kept[0]
	}
	return f.intern(&fnode{op: "app", head: "or", args: kept})
}

func (f *folder) not(n *fnode) *fnode {
	switch n.op {
	case "true":
		return f.boolean(false)
	case "false":
		return f.boolean(true)
	case "le":
		// ¬(d ≤ 0) is -d + 1 ≤ 0.
		d := sumLin(big.NewInt(-1), n.lin, big.NewInt(0), &flin{c: new(big.Int)})
		d.c.Add(d.c, big.NewInt(1))
		return f.le(d)
	}
	if n.op == "app" && n.head == "not" {
		return n.args[0]
	}
	return f.intern(&fnode{op: "app", head: "not", args: []*fnode{n}})
}

// print writes n.
func (f *folder) print(n *fnode, printed map[int]string) string {
	if s, ok := printed[n.id]; ok {
		return s
	}
	var s string
	switch n.op {
	case "true", "false":
		s = n.op
	case "sym", "lit":
		s = n.head
	case "lin":
		s = f.printLin(n.lin, printed)
	case "le":
		s = "(<= " + f.printLin(n.lin, printed) + " 0)"
	case "eq":
		s = "(= " + f.printLin(n.lin, printed) + " 0)"
	case "app":
		if len(n.args) == 0 {
			s = n.head
			break
		}
		parts := []string{n.head}
		for _, a := range n.args {
			parts = append(parts, f.print(a, printed))
		}
		s = "(" + strings.Join(parts, " ") + ")"
	}
	if len(s) > 1<<20 {
		panic(errFold{"a term too large"})
	}
	printed[n.id] = s
	return s
}

func (f *folder) printLin(l *flin, printed map[int]string) string {
	var parts []string
	for _, t := range l.terms {
		a := f.print(t.atom, printed)
		if t.k.Cmp(big.NewInt(1)) == 0 {
			parts = append(parts, a)
			continue
		}
		parts = append(parts, "(* "+intLit(t.k)+" "+a+")")
	}
	if l.c.Sign() != 0 || len(parts) == 0 {
		parts = append(parts, intLit(l.c))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(+ " + strings.Join(parts, " ") + ")"
}

// children are the terms n is written of.
func (n *fnode) children() []*fnode {
	cs := slices.Clone(n.args)
	if n.lin != nil {
		for _, t := range n.lin.terms {
			cs = append(cs, t.atom)
		}
	}
	return cs
}

// printShared writes n with each term it has more than once bound by a let,
// the terms it is written of first.
func (f *folder) printShared(n *fnode) string {
	uses := map[int]int{}
	var order []*fnode
	var walk func(*fnode)
	walk = func(m *fnode) {
		uses[m.id]++
		if uses[m.id] > 1 {
			return
		}
		for _, c := range m.children() {
			walk(c)
		}
		order = append(order, m)
	}
	walk(n)
	printed := map[int]string{}
	var binds []string
	for _, m := range order {
		text := f.print(m, printed)
		if m != n && uses[m.id] > 1 && len(text) > 24 {
			name := fmt.Sprintf("f!%d", m.id)
			binds = append(binds, fmt.Sprintf("(%s %s)", name, text))
			printed[m.id] = name
		}
	}
	body := f.print(n, printed)
	for i := len(binds) - 1; i >= 0; i-- {
		body = "(let (" + binds[i] + ") " + body + ")"
	}
	return body
}

package verify

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A struct with requires clauses (see docs/spec.md, "Clauses of a type") is
// read two ways.
//
// Making a value of it, by the constructor or by a record update, is something
// to prove: each clause holds of the new fields. A run that broke one stops
// there, so what comes after assumes it held, as after any other obligation.
//
// Reading a value of it gives a fact: every value a run has was checked when
// it was made, so its clauses hold of it. The fact is said where the value
// comes up, under the path condition of that place, and among the facts that
// are ordered (translator.reached), never among the ones every obligation
// assumes: a value read back out of what a function has just made is the same
// term as the one made, and a fact about it must not prove its own making.
//
// The clauses themselves must not stop on any value of the fields. That is
// asked once for each type (TranslateClauses), as it is for the requires of a
// function, and what makes or reads a value rests on that answer
// (Verification.Types), as it rests on a callee's proof.

// clauseKind is the obligation making a value of a type with clauses makes.
const clauseKind = "clause"

// maxFactDepth bounds how far the clauses read while a fact is said may say
// facts in their turn. Stopping early says less, which proves nothing false.
const maxFactDepth = 3

// maxInputRounds bounds how often the solver is asked again for an input a
// program can make (see checkInput).
const maxInputRounds = 4

// ClauseType is a struct with requires clauses, with its type arguments filled
// in: Range, or Pair at Int.
type ClauseType struct {
	// Name is the type's name, and Key tells one set of type arguments from
	// another.
	Name, Key string
	sort      sort
}

// ClauseTypeNamed is the struct called name, one with requires clauses, when
// it is not generic and its fields are all of types that are read. The second
// result is false otherwise, with the reason.
func ClauseTypeNamed(info *checker.TypeInfo, name string) (ct ClauseType, reason string) {
	st, ok := info.StructTypes[name]
	if !ok || !info.ClauseTypes[name] {
		return ClauseType{Name: name}, "it is not a struct with requires clauses"
	}
	if len(st.Params) > 0 {
		return ClauseType{Name: name}, "it is generic, and a proof is about one type at a time"
	}
	s, why := newSortReader(info).of(st, nil)
	if why != "" {
		return ClauseType{Name: name}, why
	}
	return ClauseType{Name: name, Key: s.data.same, sort: s}, ""
}

// TranslateClauses writes what is asked of the clauses of ct by themselves:
// that no value of the fields stops one (an overflow, a division by zero, the
// requires of a function it calls), each clause assuming those before it.
func TranslateClauses(prog *ast.Program, info *checker.TypeInfo, ct ClauseType) (*Verification, error) {
	decl := structDecl(prog, ct.Name)
	if decl == nil || ct.sort.data == nil {
		return nil, &Unsupported{Func: ct.Name, Reason: "its declaration is not read"}
	}
	t := newTranslator(prog, info, decl.ClauseFunc(), false, 0, nil, -1, false)
	s := ct.sort
	t.clauseOf = &s
	return t.run()
}

// Makes lists the structs with requires clauses that the code under roots
// makes a value of, by name and in the order met: a constructor called or
// named as a value, or a record update.
func Makes(info *checker.TypeInfo, roots ...ast.Node) []string {
	var out []string
	add := func(name string) {
		if info.ClauseTypes[name] && !contains(out, name) {
			out = append(out, name)
		}
	}
	// called is a name standing where a constructor is called.
	called := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && !info.TakenByBinding[id] && !info.FuncRefs[id] {
			add(id.Name)
		}
	}
	for _, root := range roots {
		for n := range ast.Preorder(root) {
			switch n := n.(type) {
			case *ast.CallExpr:
				called(n.Fn)
			case *ast.PipeExpr:
				called(n.Right)
			case *ast.Ident:
				st, ok := info.StructTypes[n.Name]
				if info.CtorRefs[n] || ok && len(st.Fields) == 0 && !info.FuncRefs[n] && !info.TakenByBinding[n] {
					add(n.Name)
				}
			case *ast.UpdateExpr:
				switch ty := types.Unwrap(info.ExprTypes[n.Base]).(type) {
				case types.StructType:
					add(ty.Name)
				case nil, types.AnyType:
					// An update of a value of no known type may be of any.
					for name := range info.ClauseTypes {
						add(name)
					}
				}
			}
		}
	}
	return out
}

func structDecl(prog *ast.Program, name string) *ast.StructStmt {
	for _, s := range prog.Stmts {
		if s, ok := s.(*ast.StructStmt); ok && s.Name == name && len(s.Requires) > 0 {
			return s
		}
	}
	return nil
}

// hasClauses reports whether s is a struct with requires clauses.
func (t *translator) hasClauses(s sort) bool {
	return s.data != nil && s.data.isStruct && !isGoStruct(s) && t.info.ClauseTypes[s.data.base]
}

// holdsClauses reports whether a value of the sort is, or holds at any depth,
// one of a struct with requires clauses.
func (t *translator) holdsClauses(s sort, seen map[*dataSort]bool) bool {
	switch {
	case s.isList():
		return t.holdsClauses(*s.elem, seen)
	case s.isDict():
		return t.holdsClauses(*s.dict, seen)
	case s.isTuple():
		return slices.ContainsFunc(s.elems, func(e sort) bool { return t.holdsClauses(e, seen) })
	case s.data != nil && !seen[s.data]:
		seen[s.data] = true
		if t.hasClauses(s) {
			return true
		}
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if t.holdsClauses(f.sort, seen) {
					return true
				}
			}
		}
	}
	return false
}

// useType notes that what is being proved makes or reads a value of s.
func (t *translator) useType(s sort) {
	ct := ClauseType{Name: s.data.base, Key: s.data.same, sort: s}
	if !slices.ContainsFunc(t.types, func(x ClauseType) bool { return x.Key == ct.Key }) {
		t.types = append(t.types, ct)
	}
}

// typeClauses reads the clauses of the type of s over the fields of a value of it,
// and answers each as a term. They are read as a callee's requires is, adding
// no obligation: that they do not stop is the type's own proof. Each is read
// under the ones before it.
func (t *translator) typeClauses(s sort, fields []val) ([]string, error) {
	decl := structDecl(t.program, s.data.base)
	if decl == nil || len(decl.Fields) != len(fields) {
		return nil, unsup("the clauses of the type %s are not read", s.data.show)
	}
	pc, inContract := t.pc, t.inContract
	defer func() { t.pc, t.inContract = pc, inContract }()
	t.inContract = true
	// Functions written into the script by a map, a filter or a fold in a
	// clause would name what the values of an enclosing function's argument
	// are, and not the argument itself.
	written := len(t.defs) - len(t.defRecs)
	env := scope{}
	for i, f := range decl.Fields {
		env[f.Name] = t.forgetOrigin(t.define(decl.Name+"_"+f.Name, fields[i]))
	}
	var holds []string
	for _, e := range decl.Requires {
		v, err := t.expr(e, env, &boolSort)
		if err != nil {
			return nil, err
		}
		holds = append(holds, v.term)
		t.pc = and(t.pc, v.term)
	}
	if t.perElement > 0 && len(t.defs)-len(t.defRecs) != written {
		return nil, unsup("a value of %s is made or read inside a function given to map, filter or fold, and a clause of %s uses one of those itself", s.data.show, s.data.show)
	}
	return holds, nil
}

// saidFact is where the facts of one value were said.
type saidFact struct {
	at   []int
	text []string
}

// read says that the clauses of v hold, when v is a value of a struct with
// requires clauses that was not made right here, or a tuple that holds one.
func (t *translator) read(v val) error {
	if v.made || v.fn != nil {
		return nil
	}
	if v.sort.isTuple() {
		for _, e := range v.elems {
			if e.exists == "" {
				e.exists = v.exists
			}
			if err := t.read(e); err != nil {
				return err
			}
		}
		return nil
	}
	if !t.hasClauses(v.sort) {
		return nil
	}
	t.useType(v.sort)
	key := v.sort.data.same
	if t.factOpen[key] || t.factDepth >= maxFactDepth {
		return nil
	}
	pc := t.pc
	if v.exists != "" {
		pc = and(pc, v.exists)
	}
	memo := key + "\x00" + v.term + "\x00" + pc
	if said, ok := t.facts[memo]; ok {
		// A fact said in a function given to map, filter or fold, or in one
		// given to a filter of keys, is gone with it.
		still := true
		for i, at := range said.at {
			still = still && at < len(t.reached) && t.reached[at] == said.text[i]
		}
		if still {
			return nil
		}
	}
	vr := v.sort.data.variants[0]
	fields := make([]val, len(vr.fields))
	for i, f := range vr.fields {
		fields[i] = val{term: fmt.Sprintf("(%s %s)", f.sel, v.term), sort: f.sort}
	}
	saved := t.pc
	t.pc = pc
	if t.factOpen == nil {
		t.factOpen = map[string]bool{}
	}
	t.factOpen[key] = true
	t.factDepth++
	holds, err := t.typeClauses(v.sort, fields)
	t.factDepth--
	delete(t.factOpen, key)
	var said saidFact
	if err == nil {
		for _, h := range holds {
			fact := t.guard(h)
			said.at = append(said.at, len(t.reached))
			said.text = append(said.text, fact)
			t.reached = append(t.reached, fact)
		}
		if t.facts == nil {
			t.facts = map[string]saidFact{}
		}
		t.facts[memo] = said
	}
	t.pc = saved
	return err
}

// made asks that the value v, made here of the fields, meets the clauses of
// its type, and marks it as made here. what names the making in the
// description: `the call Range(a, b)`.
func (t *translator) made(v val, fields []val, what string) (val, error) {
	v.made = true
	if !t.hasClauses(v.sort) {
		return v, nil
	}
	t.useType(v.sort)
	holds, err := t.typeClauses(v.sort, fields)
	if err != nil {
		return val{}, err
	}
	decl := structDecl(t.program, v.sort.data.base)
	for i, h := range holds {
		fact := t.guard(h)
		if !t.inContract {
			t.pendings = append(t.pendings, pending{
				kind: clauseKind, desc: fmt.Sprintf("%s satisfies requires %s of %s", what, ast.ExprString(decl.Requires[i]), decl.Name),
				goal:   and(t.pc, fmt.Sprintf("(not %s)", h)),
				assume: t.assume, reached: len(t.reached),
			})
			t.reached = append(t.reached, fact)
		} else if t.expand {
			t.reached = append(t.reached, fact)
		}
	}
	return v, nil
}

// spellUpdate writes a record update, which ast.ExprString does not.
func spellUpdate(e *ast.UpdateExpr) string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Name + ": " + ast.ExprString(f.Value)
	}
	return fmt.Sprintf("{ %s | %s }", ast.ExprString(e.Base), strings.Join(parts, ", "))
}

// ctorValue is the constructor of a struct with clauses named as a value,
// which is applied as a function is.
func (t *translator) ctorValue(e *ast.Ident) (*fnVal, bool, error) {
	if !t.info.CtorRefs[e] || !t.info.ClauseTypes[e.Name] {
		return nil, false, nil
	}
	ct, why := ClauseTypeNamed(t.info, e.Name)
	if why != "" {
		return nil, false, unsup("the constructor %s is used as a value: %s", e.Name, why)
	}
	s := ct.sort
	t.need(s)
	return &fnVal{ctor: &s}, true, nil
}

// applyCtor is a call of a constructor used as a value.
func (t *translator) applyCtor(s sort, args []val, shown ast.Expr) (val, error) {
	vr := s.data.variants[0]
	if len(args) != len(vr.fields) {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	terms := make([]string, len(args))
	for i, a := range args {
		if a.fn != nil || !a.sort.equal(vr.fields[i].sort) {
			return val{}, unsup("the field %s of %s is given a value of another type", vr.fields[i].name, vr.show)
		}
		terms[i] = a.term
	}
	return t.made(val{term: vr.build(terms), sort: s}, args, "the call "+ast.ExprString(shown))
}

// keysFilter reads `filter(keys(d), p)`, written as a call or a pipe.
func (t *translator) keysFilter(e ast.Expr, env scope) (d, p ast.Expr, ok bool) {
	builtin := func(e ast.Expr, name string, n int) ([]ast.Expr, bool) {
		var fn ast.Expr
		var args []ast.Expr
		switch e := e.(type) {
		case *ast.CallExpr:
			fn, args = e.Fn, e.Args
		case *ast.PipeExpr:
			fn = e.Right
			if c, isCall := e.Right.(*ast.CallExpr); isCall {
				fn, args = c.Fn, c.Args
			}
			args = append([]ast.Expr{e.Left}, args...)
		default:
			return nil, false
		}
		id, isIdent := fn.(*ast.Ident)
		if !isIdent || id.Name != name || len(args) != n || t.info.FuncRefs[id] || t.info.TakenByBinding[id] {
			return nil, false
		}
		if _, bound := env[id.Name]; bound {
			return nil, false
		}
		return args, true
	}
	filter, ok := builtin(e, "filter", 2)
	if !ok {
		return nil, nil, false
	}
	keys, ok := builtin(filter[0], "keys", 1)
	if !ok {
		return nil, nil, false
	}
	return keys[0], filter[1], true
}

// noKeys reads `filter(keys(d), p) == []`, or != of the same, either side
// first: it says that no key of d satisfies p. The second result is false for
// any other comparison.
func (t *translator) noKeys(e *ast.BinaryExpr, env scope) (val, bool, error) {
	if e.Op != token.EQ && e.Op != token.NEQ {
		return val{}, false, nil
	}
	empty := func(x ast.Expr) bool {
		l, ok := x.(*ast.ListLit)
		return ok && len(l.Items) == 0
	}
	side := e.Left
	switch {
	case empty(e.Right):
	case empty(e.Left):
		side = e.Right
	default:
		return val{}, false, nil
	}
	d, p, ok := t.keysFilter(side, env)
	if !ok {
		return val{}, false, nil
	}
	term, err := t.noKey(d, p, env)
	if err != nil {
		return val{}, true, err
	}
	if e.Op == token.NEQ {
		term = fmt.Sprintf("(not %s)", term)
	}
	return val{term: term, sort: boolSort}, true, nil
}

// noKey is the term that says no key of the dict d satisfies p: for every
// string the dict holds something under, p of it is false.
//
// p is read once, of a constant that stands for a key. What can go wrong in it
// is asked of that constant, under the key being there: a model picks the key
// that fails, so it is asked of every key. What was learnt on the way through
// p holds of that key only, and goes into the quantified term.
func (t *translator) noKey(dictExpr, p ast.Expr, env scope) (string, error) {
	d, err := t.expr(dictExpr, env, nil)
	if err != nil {
		return "", err
	}
	if !d.sort.isDict() {
		return "", unsup("keys of something that is not %s is not supported", t.dictWord())
	}
	fv, ok, err := t.fnValue(p, env)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", unsup("filter is given a function that is not a lambda, a named function or a parameter of a function type")
	}
	defMark, recMark := len(t.defs), len(t.defRecs)
	reachedMark, pendMark, assumeMark := len(t.reached), len(t.pendings), len(t.assumptions)
	t.usesStrings = true
	k := t.declare("key", stringSort)
	declMark := len(t.decls)
	some, _ := dictParts(d.sort)
	present := d.sort.dict.data.tester(some, fmt.Sprintf("(select %s %s)", d.term, k.term))
	pc := t.pc
	t.pc = and(pc, present)
	bytesTaken := t.bytesTaken
	t.perElement++
	out, err := t.applyFn(fv, []val{k}, &ast.CallExpr{Fn: p, Args: []ast.Expr{&ast.Ident{Name: "key"}}})
	t.perElement--
	t.pc = pc
	if err != nil {
		return "", err
	}
	if t.bytesTaken != bytesTaken {
		t.bytesLoose = true
	}
	if out.fn != nil || !out.sort.isBool {
		return "", unsup("the function given to filter does not return a bool")
	}
	ownConst := slices.ContainsFunc(t.decls[declMark:], func(d string) bool { return strings.HasPrefix(d, "(declare-const ") })
	if ownConst || len(t.defs)-defMark != len(t.defRecs)-recMark {
		return "", unsup("the function given to filter of the keys of a dict uses map, filter or fold, or what is not said of one key alone, which is not supported there")
	}
	// What was said of this key: facts, and what callees ensure of it.
	said := slices.Clone(t.assumptions[assumeMark:])
	for i := pendMark; i < len(t.pendings); i++ {
		pd := &t.pendings[i]
		hyps := append(slices.Clone(said), t.reached[reachedMark:pd.reached]...)
		pd.goal = and(append(hyps, pd.goal)...)
		pd.reached = reachedMark
	}
	met := slices.Clone(t.reached[reachedMark:])
	t.reached = t.reached[:reachedMark]
	forall := func(body string) string {
		return fmt.Sprintf("(forall ((%s String)) %s)", k.term, t.letIn(recMark, body))
	}
	if len(met) > 0 {
		// The filter went through every key, so what stops a run did not
		// stop it for any: that is said of them all.
		t.reached = append(t.reached, t.guard(forall(fmt.Sprintf("(=> %s %s)", present, and(met...)))))
	}
	hyps := append(append([]string{present}, said...), met...)
	return forall(fmt.Sprintf("(=> %s (not %s))", and(hyps...), out.term)), nil
}

// translateClauses is translate for the clauses of a type: its fields are the
// parameters and the clauses the requires, and the only questions are what
// stops one.
func (t *translator) translateClauses() (*Verification, error) {
	fn, s := t.fn, *t.clauseOf
	v := &Verification{Func: fn.Name}
	defer t.finishVerification(v)
	t.need(s)
	env := scope{}
	for i, f := range s.data.variants[0].fields {
		if f.sort.hasGoStruct() {
			return nil, unsup("the field %s: a value of a Go struct may be a nil pointer from Go, which is not read", f.name)
		}
		name := sym(fn.Params[i].Name)
		if t.used[name] {
			name = t.fresh(fn.Params[i].Name)
		}
		pv := t.param(f.name, name, f.sort, nil, &v.Params)
		pv.param = f.name
		env[f.name] = pv
		t.params = append(t.params, pv)
	}
	if err := t.sayInputs(); err != nil {
		return nil, err
	}
	var requires []string
	for i, e := range fn.Requires {
		t.assume = i
		r, err := t.expr(e, env, &boolSort)
		if err != nil {
			return nil, err
		}
		requires = append(requires, r.term)
	}
	t.assume = -1
	t.obligations(v, requires)
	return v, nil
}

// inputValue is a value of a struct with clauses that a parameter holds: the
// term that reads it, and the condition under which it is there.
type inputValue struct {
	term, exists string
	sort         sort
}

// sayInputs says the clauses of the values of t.inputs, which the parameters
// hold: they were made before the function was called.
func (t *translator) sayInputs() error {
	for _, in := range t.inputs {
		t.need(in.sort)
		if err := t.read(val{term: in.term, sort: in.sort, exists: in.exists}); err != nil {
			return err
		}
	}
	return nil
}

// inputValues adds to known the values of structs with clauses that the
// parameters hold in the model, and reports whether any is new.
func (v *Verification) inputValues(model map[string]sexp, known *[]inputValue) bool {
	t := &translator{info: v.info}
	added := false
	var walk func(x sexp, s sort, term string, guards []string)
	walk = func(x sexp, s sort, term string, guards []string) {
		if !t.holdsClauses(s, map[*dataSort]bool{}) {
			return
		}
		x = unwrapAs(x)
		switch {
		case s.isList():
			list := s.smt()
			for !x.isAtom() && len(x.list) == 3 && strings.HasPrefix(x.list[0].atom, "cons_") {
				here := append(slices.Clone(guards), isCons(s, term))
				walk(x.list[1], *s.elem, fmt.Sprintf("(hd_%s %s)", list, term), here)
				guards = here
				term = tl(s, term)
				x = unwrapAs(x.list[2])
			}
		case s.isTuple():
			if x.isAtom() || len(x.list) != len(s.elems)+1 {
				return
			}
			for i, e := range s.elems {
				walk(x.list[i+1], e, fmt.Sprintf("(f%d_%s %s)", i, s.smt(), term), guards)
			}
		case s.isDict():
			_, stores, ok := dictModel(x)
			if !ok {
				return
			}
			some, _ := dictParts(s)
			for _, st := range stores {
				held := unwrapAs(st[1])
				if held.isAtom() || len(held.list) != 2 {
					continue
				}
				entry := fmt.Sprintf("(select %s %s)", term, st[0].atom)
				here := append(slices.Clone(guards), s.dict.data.tester(some, entry))
				walk(held.list[1], dictValue(s), fmt.Sprintf("(%s %s)", some.fields[0].sel, entry), here)
			}
		case s.data != nil:
			if t.hasClauses(s) {
				exists := and(guards...)
				if !slices.ContainsFunc(*known, func(k inputValue) bool { return k.term == term && k.exists == exists }) {
					*known = append(*known, inputValue{term: term, exists: exists, sort: s})
					added = true
				}
			}
			ctor, args := x.atom, []sexp(nil)
			if !x.isAtom() && len(x.list) > 0 {
				ctor, args = x.list[0].atom, x.list[1:]
			}
			for _, vr := range s.data.variants {
				if vr.ctor != ctor || len(vr.fields) != len(args) {
					continue
				}
				here := guards
				if len(s.data.variants) > 1 {
					here = append(slices.Clone(guards), s.data.tester(vr, term))
				}
				for i, f := range vr.fields {
					walk(args[i], f.sort, fmt.Sprintf("(%s %s)", f.sel, term), here)
				}
			}
		}
	}
	for i, p := range v.Params {
		if i < len(v.paramSorts) {
			walk(valueOf(model, p), v.paramSorts[i], p.Sym, nil)
		}
	}
	return added
}

// takesClauses reports whether a parameter is, or holds, a value of a struct
// with clauses.
func (v *Verification) takesClauses() bool {
	t := &translator{info: v.info}
	return v.info != nil && slices.ContainsFunc(v.paramSorts, func(s sort) bool {
		return t.holdsClauses(s, map[*dataSort]bool{})
	})
}

// inputAnswer is what became of a counterexample on parameters that hold
// values of structs with clauses.
type inputAnswer int

const (
	inputUnknown inputAnswer = iota
	// inputReal: the input is one a program can make, and the function breaks
	// on it.
	inputReal
	// inputProved: no input a program can make breaks the obligation.
	inputProved
)

// checkInput asks whether the counterexample model is one a program can make:
// every value of a struct with clauses that its parameters hold meets them,
// the ones the function never reads too. It is asked with the callees' bodies
// in place of their contracts, as confirm does. When it is not so, the
// obligation is asked again with the clauses of those values said, which are
// true of any input: unsat then proves it.
func (v *Verification) checkInput(z3 string, o Obligation, model map[string]sexp, timeout time.Duration) (answer inputAnswer, found map[string]sexp, inGo []string) {
	var known []inputValue
	v.inputValues(model, &known)
	for range maxInputRounds {
		if inGo, ok := v.confirm(z3, o, model, timeout, known); ok {
			return inputReal, model, inGo
		}
		t := newTranslator(v.prog, v.info, v.fn, false, 0, nil, -1, false)
		t.property, t.clauseOf, t.inputs = v.property, v.clauseOf, known
		x, err := t.run()
		if err != nil {
			break
		}
		var next map[string]sexp
		proved, asked := true, false
		for _, xo := range x.Obligations {
			if xo.Kind != o.Kind || xo.Description != o.Description {
				continue
			}
			asked = true
			verdict, m, agree, err := solve(z3, xo.Script, withTraces(x.Params, xo.traces), x.bytesArgs, timeout)
			if err != nil || verdict != "unsat" {
				proved = false
			}
			if err == nil && verdict == "sat" && agree {
				if isFinite, ok := finite(x.Params, m); !ok || !isFinite {
					m, _ = x.finiteModel(z3, xo, timeout)
				}
				next = m
				break
			}
		}
		if asked && proved {
			return inputProved, nil, nil
		}
		if next == nil {
			break
		}
		added := v.inputValues(next, &known)
		model = next
		if !added {
			if inGo, ok := v.confirm(z3, o, model, timeout, known); ok {
				return inputReal, model, inGo
			}
			break
		}
	}
	return inputUnknown, nil, nil
}

// orTrue is the condition under which a value is there, which is always when
// none was noted.
func orTrue(exists string) string {
	if exists == "" {
		return "true"
	}
	return exists
}

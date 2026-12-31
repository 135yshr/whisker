package goeffect

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// A second, wider question than that of Func: may a call reach anything but
// the memory of the program? `whisker compare` asks it, and runs what may not in
// a program it throws away. A function that writes a package variable, keeps a
// cache, takes a lock or starts a goroutine is answered for, and nothing that
// reads or changes a file, the network or a process, that reads standard input,
// or that is not known. The program is given an environment of its own, and what
// it writes to its standard output and error is taken, so these may be used; so
// may the clock and random numbers, which is told (see Judgment.Varies).
//
// The answer holds for the program and not only for one call, since what a call
// leaves behind may be used by the next: every call the program makes, and all
// that its packages do when it starts, is to be answered for. It then rests on
// this. A function value is made by code that names the function, so all that a
// function names is taken to be called; a method called through an interface may
// be that of any type the packages declare (see types, and reached.go), or of
// one of the standard library that a value is used of, which is refused where the
// method is not known. A value of such a type that nothing calls is no reason to
// refuse.
//
// Package unsafe can break each of these. What it is used for by libraries that
// are written in good faith, to read or make a value of memory another way, does
// not: the types it makes a value of are those the packages write. What would
// make a function of something else is refused, and so is C, and a linkname or
// assembly that is not known to stay in memory (see linkname.go, assembly.go). It is a guard against accidents (see
// docs/threat-model.md).

// Extent is how far what a function does may reach.
type Extent int

// The extents.
const (
	// NoEffect is a function Generic answers for.
	NoEffect Extent = iota + 1
	// MemoryOnly is one that has effects, on the memory of the program alone.
	MemoryOnly
	// Outside is one that may reach outside it, or of which it is not known.
	Outside
)

// Reach answers how far a call of the function name of the package path, made
// by a program that calls those of root, which is path or imports it, reaches, and with what effect: the first found that is not on memory for
// Outside, and for MemoryOnly a package variable that is changed, or what Generic
// names. The judgment is nil for
// Outside, and has no Source for MemoryOnly: what a call does then depends on
// more than its own code.
//
// Generic alone is not enough to answer NoEffect: other calls the program makes may
// have changed what it takes to stay as it is.
func (a *Analyzer) Reach(root, path, name string) (Extent, *Judgment, *Effect) {
	a = a.wide(root)
	r, p := a.load(root), a.load(path)
	for _, x := range []*pkg{r, p} {
		if x.err != nil {
			return Outside, nil, &Effect{What: x.err.Error()}
		}
	}
	fn, err := p.lookup(name)
	if err != nil {
		return Outside, nil, &Effect{What: err.Error()}
	}
	// What it gives is asked for its text where it is an error.
	in := a.within(r)
	run := in.follow(nil, []*types.Func{fn}, []dynamic{asksError})
	if effect := cmp.Or(run.effect, in.behindAny(run)); effect != nil {
		return Outside, nil, effect
	}
	seeded := in.started().varies
	j, narrow := a.Generic(path, name)
	if narrow == nil {
		// Generic knows nothing of what is tied.
		if narrow = in.tie(); narrow == nil {
			known := *j
			known.Seeded = seeded
			return NoEffect, &known, nil
		}
	}
	return MemoryOnly, &Judgment{Strings: sortedKeys(run.strings), Runes: sortedKeys(run.runes), Ints: sortedKeys(run.ints),
		Unsafe: run.unsafe, Varies: run.varies, Seeded: seeded, Prints: run.prints}, cmp.Or(run.keeps, narrow)
}

// StartReach is Reach of what the package path does when a program that links it
// and the package root starts, root being the one that imports it.
func (a *Analyzer) StartReach(root, path string) *Effect {
	a = a.wide(root)
	r, p := a.load(root), a.load(path)
	for _, x := range []*pkg{r, p} {
		if x.err != nil {
			return &Effect{What: x.err.Error()}
		}
	}
	in := a.within(r)
	run := in.follow(in.starts(p), nil, nil)
	return cmp.Or(run.effect, in.behind(run.asked, in.started().stds))
}

// within are the packages a root and what it imports are, and what was found of
// them.
type within struct {
	a *Analyzer
	// types answers which types there are.
	types *walk
	facts map[factsKey]*facts
	// callees are what methodsOf answered, by what the interface is written as.
	callees map[string][]*callees
	// kept are the types of the standard library that are not known which the
	// fields of the types of the packages hold: a value may be made of one
	// without naming it.
	kept      []stdUsed
	keptAsked bool
	// passes is what passed answered.
	passes      []stdUsed
	passedAsked bool
	// begun is what started answered, and every what everyCall did.
	begun *run
	every []*callees
	// parts are what partsOf answered.
	parts map[*types.Named][]*types.Named
}

// callees are the methods a call through an interface may be of.
type callees struct {
	of  dynamic
	fns []*types.Func
}

// asksError is what may be asked of any error a function gives: what it says, and
// what it is and what is in it, as errors.Is and errors.As ask.
var asksError = dynamic{errorType.Underlying().(*types.Interface), []string{"Error", "Is", "As", "Unwrap"}}

// starts are what p does as a program starts.
func (in *within) starts(p *pkg) []*facts {
	var starts []*facts
	for _, f := range p.files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
				starts = append(starts, in.of(p, g, true))
			}
		}
	}
	for _, d := range p.inits {
		starts = append(starts, in.of(p, d, false))
	}
	return starts
}

// started is what all the packages do as the program starts. Where that has an
// effect the program is not run.
func (in *within) started() *run {
	if in.begun == nil {
		var starts []*facts
		for _, p := range in.types.reachedPackages() {
			starts = append(starts, in.starts(p)...)
		}
		in.begun = in.follow(starts, nil, nil)
	}
	return in.begun
}

// everyCall are the methods that any code of the packages may call through an
// interface.
func (in *within) everyCall() []*callees {
	if in.every == nil {
		in.every = []*callees{in.methodsOf(asksError)}
		note := func(f *facts) {
			for _, d := range f.calls {
				if c := in.methodsOf(d); !slices.Contains(in.every, c) {
					in.every = append(in.every, c)
				}
			}
		}
		for _, p := range in.types.reachedPackages() {
			for _, file := range p.files {
				for _, d := range file.Decls {
					switch d := d.(type) {
					case *ast.FuncDecl:
						if d.Body != nil {
							note(in.of(p, d, false))
						}
					case *ast.GenDecl:
						if d.Tok == token.VAR {
							note(in.of(p, d, false))
						}
					}
				}
			}
		}
	}
	return in.every
}

// behindAny is behind of a function: what it calls may be of a value the program
// was started with, and what it makes a value of may be kept, and called by
// another.
func (in *within) behindAny(r *run) *Effect {
	begun := in.started().stds
	if effect := in.behind(r.asked, slices.Concat(r.stds, begun)); effect != nil {
		return effect
	}
	made := slices.DeleteFunc(slices.Clone(r.stds), func(s stdUsed) bool {
		return slices.ContainsFunc(begun, func(b stdUsed) bool { return b.t == s.t })
	})
	if len(made) == 0 {
		return nil
	}
	return in.behind(in.everyCall(), made)
}

// run is what follow found.
type run struct {
	*walk
	// keeps is the first change of a package variable.
	keeps *Effect
	// varies is the first use of the clock or of a random number.
	varies *Effect
	prints bool
	asked  []*callees
	stds   []stdUsed
}

// facts are what a function, or the value of a package variable, names.
type facts struct {
	effect *Effect
	// keeps is the first change of a package variable.
	keeps *Effect
	funcs []*types.Func
	vars  []*types.Var
	calls []dynamic
	// stds are the types of the standard library that are not known of which a
	// value is used.
	stds []stdUsed
	// unsafe is the first use of package unsafe.
	unsafe *Effect
	// varies is the first use of the clock or of a random number, and prints
	// says that a standard stream is written to.
	varies  *Effect
	prints  bool
	strings map[string]bool
	runes   map[rune]bool
	ints    map[int64]bool
}

type factsKey struct {
	node  ast.Node
	start bool
}

func (a *Analyzer) within(root *pkg) *within {
	if a.roots == nil {
		a.roots = map[*pkg]*within{}
	}
	in := a.roots[root]
	if in == nil {
		in = &within{a: a, types: newWalk(a, root), facts: map[factsKey]*facts{}, callees: map[string][]*callees{}, parts: map[*types.Named][]*types.Named{}}
		a.roots[root] = in
	}
	return in
}

// follow goes over starts and fns, and all that they may lead to, until one has
// an effect outside the memory.
func (in *within) follow(starts []*facts, fns []*types.Func, calls []dynamic) *run {
	out := &run{walk: newWalk(in.a, in.types.p)}
	work := slices.Clone(starts)
	reach := func(fns []*types.Func) {
		for _, fn := range fns {
			fn = fn.Origin()
			if !out.funcs[fn] {
				out.funcs[fn] = true
				work = append(work, in.ofFunc(fn))
			}
		}
	}
	reach(fns)
	call := func(calls []dynamic) {
		for _, d := range calls {
			if c := in.methodsOf(d); !slices.Contains(out.asked, c) {
				out.asked = append(out.asked, c)
				reach(c.fns)
			}
		}
	}
	seen := map[types.Type]bool{}
	call(calls)
	for len(work) > 0 {
		f := work[0]
		work = work[1:]
		if f.effect != nil {
			out.effect = f.effect
			return out
		}
		out.keeps = cmp.Or(out.keeps, f.keeps)
		for s := range f.strings {
			out.strings[s] = true
		}
		for r := range f.runes {
			out.runes[r] = true
		}
		for i := range f.ints {
			out.ints[i] = true
		}
		out.unsafe, out.varies, out.prints = cmp.Or(out.unsafe, f.unsafe), cmp.Or(out.varies, f.varies), out.prints || f.prints
		for _, s := range f.stds {
			if !seen[s.t] {
				seen[s.t] = true
				out.stds = append(out.stds, s)
			}
		}
		reach(f.funcs)
		call(f.calls)
		for _, v := range f.vars {
			if out.vars[v] {
				continue
			}
			out.vars[v] = true
			// What it was given at the start may be called now.
			if p := in.a.pkgs[v.Pkg().Path()]; p.values[v] != nil {
				work = append(work, in.of(p, p.values[v], false))
			}
		}
	}
	return out
}

// behind is a method that is not known of one of stds, or of a part of it, that
// one of the calls asked may be of, or nil.
func (in *within) behind(asked []*callees, stds []stdUsed) *Effect {
	for _, s := range stds {
		for _, n := range in.partsOf(s.t) {
			for _, c := range asked {
				if fn := unknownOf(n, c.of); fn != nil {
					return &Effect{At: s.at, What: fmt.Sprintf("uses %s, whose method %s may be called through an interface and is not known to stay in the memory of the program",
						s.name(), fn.Name())}
				}
			}
		}
	}
	return nil
}

// unknownOf is a method of n that is not known and that d may be a call of.
func unknownOf(n *types.Named, d dynamic) *types.Func {
	if iface, ok := n.Underlying().(*types.Interface); ok {
		// The type of a variable of the standard library that has no other
		// methods than these (see hiddenVars).
		for m := range d.iface.Methods() {
			if !slices.ContainsFunc(slices.Collect(iface.Methods()), func(of *types.Func) bool { return of.Name() == m.Name() }) {
				return nil
			}
		}
		for m := range iface.Methods() {
			if names(d.names, m) {
				return m
			}
		}
		return nil
	}
	for _, fn := range methodsNamed(n, d.names) {
		if fn.Pkg() != nil && !containedFunc(fn) && d.maybe(n) {
			return fn
		}
	}
	return nil
}

// partsOf are n, of the standard library, and the types that its exported
// fields lead to, which what reads a value by package reflect finds.
func (in *within) partsOf(n *types.Named) []*types.Named {
	if out := in.parts[n]; out != nil {
		return out
	}
	var out []*types.Named
	var add func(n *types.Named)
	add = func(n *types.Named) {
		if slices.Contains(out, n) {
			return
		}
		out = append(out, n)
		st, ok := n.Underlying().(*types.Struct)
		if !ok {
			return
		}
		for f := range st.Fields() {
			if !f.Exported() {
				continue
			}
			walkTypes(f.Type(), func(t types.Type) bool {
				if _, isFunc := t.(*types.Signature); isFunc || types.IsInterface(t) {
					return false
				}
				if held, ok := types.Unalias(t).(*types.Named); ok && !containedType(held) && !isFile(held) {
					add(held)
				}
				return true
			})
		}
	}
	add(n)
	in.parts[n] = out
	return out
}

// anyMethod stands for all the exported methods of a type, as a template calls.
const anyMethod = "*"

// names reports whether names has the method fn.
func names(names []string, fn *types.Func) bool {
	return slices.Contains(names, fn.Name()) || fn.Exported() && slices.Contains(names, anyMethod)
}

// methodsOf are the methods a call of d may be of.
func (in *within) methodsOf(d dynamic) *callees {
	key := types.TypeString(d.iface, (*types.Package).Path) + " " + strings.Join(d.names, " ")
	for _, c := range in.callees[key] {
		if types.Identical(c.of.iface, d.iface) {
			return c
		}
	}
	c := &callees{of: d}
	add := func(t types.Type) {
		if d.maybe(t) {
			c.fns = append(c.fns, methodsNamed(t, d.names)...)
		}
	}
	for _, t := range in.types.namedTypes() {
		add(t)
	}
	for _, p := range in.types.reachedPackages() {
		typed := p.wrote()
		for i, t := range typed.structs {
			// What a type of the standard library is made of is no type of a
			// value unless it is written too.
			if of := typed.structsOf[i]; of == nil || !in.types.isStd(of) {
				add(t)
			}
		}
	}
	in.callees[key] = append(in.callees[key], c)
	return c
}

// methodsNamed are the methods of t, or of a pointer to it, that are named so.
func methodsNamed(t types.Type, named []string) (fns []*types.Func) {
	for sel := range types.NewMethodSet(types.NewPointer(t)).Methods() {
		if fn := sel.Obj().(*types.Func); names(named, fn) {
			fns = append(fns, fn)
		}
	}
	return fns
}

// ofFunc is of of a function by its object.
func (in *within) ofFunc(fn *types.Func) *facts {
	refuse := func(at, format string, args ...any) *facts {
		return &facts{effect: &Effect{At: at, What: fmt.Sprintf(format, args...)}}
	}
	// A type of a module has the methods of what it embeds: those of an
	// interface are of whatever is in it.
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		f := &facts{calls: []dynamic{{recv.Type().Underlying().(*types.Interface), []string{fn.Name()}}}}
		if findsMethod(fn) {
			in.find(f, fn)
		}
		return f
	}
	if in.types.isStd(fn.Pkg()) {
		if _, shown := stdName(fn); !containedFunc(fn) {
			return refuse("", "a type has the method %s, which is not known to stay in the memory of the program", shown)
		}
		f := &facts{}
		if findsMethod(fn) {
			in.find(f, fn)
		}
		return f
	}
	p := in.a.pkgs[fn.Pkg().Path()]
	d := p.decls[fn]
	switch {
	case d == nil:
		return refuse(p.at(fn.Pos()), "%s has no body that is read", fn.Name())
	case d.Body == nil:
		return in.noBody(p, fn, d)
	}
	return in.of(p, d, false)
}

// scan is the reading of one node.
type scan struct {
	*facts
	in *within
	p  *pkg
	// name is what the code is a part of.
	name string
	// seen are the types value has looked at.
	seen map[types.Type]bool
}

// of reads node, of p, once. At the start, the functions that the value of a
// package variable names and that nothing calls there are left out: only what
// names the variable reaches them.
func (in *within) of(p *pkg, node ast.Node, start bool) *facts {
	key := factsKey{node, start}
	if f := in.facts[key]; f != nil {
		return f
	}
	f := &facts{strings: map[string]bool{}, runes: map[rune]bool{}, ints: map[int64]bool{}}
	in.facts[key] = f
	s := &scan{facts: f, in: in, p: p, name: "the start of " + p.types.Name(), seen: map[types.Type]bool{}}
	if d, ok := node.(*ast.FuncDecl); ok && (d.Recv != nil || d.Name.Name != "init") {
		if fn, ok := p.info.Defs[d.Name].(*types.Func); ok {
			s.name = shownFunc(fn)
		}
	}
	var resting map[ast.Node]bool
	if start {
		resting = restingFuncs(node)
	}
	lits := newWalk(in.a, p) // for what it reads of literals
	ints := map[int64]bool{}
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil || s.effect != nil {
			return false
		}
		if resting[n] {
			if _, isLit := n.(*ast.FuncLit); isLit || s.namesFunc(n) {
				return false
			}
		}
		s.look(n)
		if lit, ok := n.(*ast.BasicLit); ok {
			lits.literal(lit, ints)
		}
		return s.effect == nil
	})
	if s.effect == nil {
		s.boxes(node)
	}
	f.strings, f.runes = lits.strings, lits.runes
	if len(ints) <= maxInts {
		f.ints = ints
	}
	return f
}

func shownFunc(fn *types.Func) string {
	if recv := fn.Signature().Recv(); recv != nil {
		if n, ok := types.Unalias(deref(recv.Type())).(*types.Named); ok {
			return n.Obj().Name() + "." + fn.Name()
		}
	}
	return fn.Name()
}

// restingFuncs are the parts of the values of the package variables d declares
// that the variable holds as they are written: each value itself, and the
// elements of a literal that is one.
func restingFuncs(d ast.Node) map[ast.Node]bool {
	out := map[ast.Node]bool{}
	var rest func(e ast.Expr)
	rest = func(e ast.Expr) {
		switch x := e.(type) {
		case *ast.ParenExpr:
			rest(x.X)
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				rest(x.X)
			}
		case *ast.CompositeLit:
			for _, el := range x.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				rest(el)
			}
		case *ast.FuncLit, *ast.Ident, *ast.SelectorExpr:
			out[e] = true
		}
	}
	for _, spec := range d.(*ast.GenDecl).Specs {
		for _, v := range spec.(*ast.ValueSpec).Values {
			rest(v)
		}
	}
	return out
}

// namesFunc reports whether n is the name of a function, not of a method of a
// value, which is worked out where it is written.
func (s *scan) namesFunc(n ast.Node) bool {
	id, ok := n.(*ast.Ident)
	if sel, isSel := n.(*ast.SelectorExpr); isSel && s.p.info.Selections[sel] == nil {
		id, ok = sel.Sel, true
	}
	if !ok {
		return false
	}
	_, isFunc := s.p.info.Uses[id].(*types.Func)
	return isFunc
}

func (s *scan) refuse(n ast.Node, format string, args ...any) {
	if s.effect == nil {
		s.effect = &Effect{At: s.p.at(n.Pos()), What: s.name + " " + fmt.Sprintf(format, args...)}
	}
}

const unknownReach = "which is not known to stay in the memory of the program"

// look notes what one node names, or refuses it.
func (s *scan) look(n ast.Node) {
	if e, ok := n.(ast.Expr); ok {
		if tv, ok := s.p.info.Types[e]; ok && tv.IsValue() {
			s.value(e, tv.Type)
		}
	}
	switch n := n.(type) {
	case *ast.Ident:
		s.ident(n)
	case *ast.SelectorExpr:
		s.selector(n)
	case *ast.CallExpr:
		s.call(n)
	case *ast.AssignStmt:
		if n.Tok != token.DEFINE {
			for _, l := range n.Lhs {
				s.writes(l)
			}
		}
	case *ast.IncDecStmt:
		s.writes(n.X)
	case *ast.RangeStmt:
		if n.Tok == token.ASSIGN {
			s.writes(n.Key)
			if n.Value != nil {
				s.writes(n.Value)
			}
		}
	case *ast.UnaryExpr:
		if n.Op == token.AND {
			s.writes(n.X)
		}
	}
}

// writes looks at what e, which is changed or whose address is taken, is a part
// of. It refuses a variable of the standard library, which what is not looked at
// reads.
func (s *scan) writes(e ast.Expr) {
	switch v := s.p.rootVar(e); {
	case !isPackageVar(v):
	case s.in.types.isStd(v.Pkg()):
		s.refuse(e, "changes the variable %s.%s, or takes its address", v.Pkg().Name(), v.Name())
	case s.keeps == nil:
		s.keeps = &Effect{At: s.p.at(e.Pos()), What: fmt.Sprintf("%s changes the package variable %s, or takes its address", s.name, v.Name())}
	}
}

// value looks at the type of a value that is used, which may be put in an
// interface: what one of the standard library that is not known has is asked once
// all calls are known (see behind), and what an interface in a struct of one that
// is known holds may be called by its methods.
func (s *scan) value(e ast.Expr, t types.Type) {
	if t == nil || s.seen[t] {
		return
	}
	s.seen[t] = true
	s.in.types.walkValue(t, func(t types.Type) bool {
		if _, isFunc := t.(*types.Signature); isFunc || types.IsInterface(t) {
			return false
		}
		n, ok := types.Unalias(t).(*types.Named)
		if !ok || !s.in.types.isStd(n.Obj().Pkg()) {
			return true
		}
		if isFile(n) {
			return true // see ident
		}
		if !containedType(n) {
			s.stds = append(s.stds, stdUsed{at: s.p.at(e.Pos()), t: n})
			return true
		}
		if st, ok := n.Underlying().(*types.Struct); ok {
			for f := range st.Fields() {
				if iface, ok := f.Type().Underlying().(*types.Interface); ok && f.Exported() {
					s.asks(iface, askedBy(pkgPath(n)))
				}
			}
		}
		return true
	})
}

// usesUnsafe notes a use of package unsafe at n. What reads a value as one of
// another type may give one of a type that is not named there.
func (s *scan) usesUnsafe(n ast.Node) {
	if s.unsafe == nil {
		s.unsafe = &Effect{At: s.p.at(n.Pos()), What: s.name + " uses unsafe"}
		s.stds = append(s.stds, s.in.keeps()...)
	}
}

// leadsToFunc reports whether t is a pointer to a function, or to what is one
// after another, or a struct with no name, of them.
func leadsToFunc(t types.Type) bool {
	ptr, ok := t.Underlying().(*types.Pointer)
	if !ok {
		return false
	}
	found := false
	walkTypes(ptr.Elem(), func(t types.Type) bool {
		_, isFunc := t.Underlying().(*types.Signature)
		found = found || isFunc
		_, isNamed := types.Unalias(t).(*types.Named)
		return !found && !isNamed && !types.IsInterface(t)
	})
	return found
}

// unsafely refuses a conversion by which a function would be made of what is
// none, or be written over: which one is then called is told by nothing here.
func (s *scan) unsafely(n *ast.CallExpr, to types.Type) {
	if len(n.Args) != 1 {
		return
	}
	from := typeOf(s.p, n.Args[0])
	isUnsafe := func(t types.Type) bool {
		b, ok := t.Underlying().(*types.Basic)
		return ok && b.Kind() == types.UnsafePointer
	}
	if isUnsafe(from) && leadsToFunc(to) || isUnsafe(to) && leadsToFunc(from) {
		s.refuse(n, "reads or writes a function through unsafe")
	}
}

func (s *scan) ident(id *ast.Ident) {
	// A generic function may make a value of the types it is given.
	for arg := range s.p.info.Instances[id].TypeArgs.Types() {
		s.value(id, arg)
	}
	switch obj := s.p.info.Uses[id].(type) {
	case *types.Var:
		switch {
		case !isPackageVar(obj):
		case !s.in.types.isStd(obj.Pkg()):
			if target, ok := s.in.a.pkgs[obj.Pkg().Path()].links[obj]; ok {
				s.refuse(id, "uses %s, tied by go:linkname to %s, %s", obj.Name(), target, unknownReach)
			}
			s.vars = append(s.vars, obj)
		case !containedPackages[obj.Pkg().Path()].knows(obj.Name()) && !s.held(id, obj):
			s.refuse(id, "uses %s.%s, %s", obj.Pkg().Name(), obj.Name(), unknownReach)
		default:
			s.told(id, obj.Pkg(), obj.Name())
		}
	case *types.Func:
		if obj.Signature().Recv() == nil {
			s.function(id, obj)
		}
	case *types.Builtin:
		switch name := obj.Name(); {
		case obj.Pkg() == types.Unsafe:
			if name != "Sizeof" && name != "Alignof" && name != "Offsetof" {
				s.usesUnsafe(id)
			}
		case name == "print" || name == "println":
			s.prints = true
		}
	case *types.TypeName:
		if obj.Pkg() == types.Unsafe {
			s.usesUnsafe(id)
		}
	}
}

// told notes what is known of name, of the package std of the standard library,
// which may be used.
func (s *scan) told(n ast.Node, std *types.Package, name string) {
	names, ok := varying[std.Path()]
	if names == nil {
		// A method is of a value that was made of a seed.
		ok = ok && !slices.Contains(steady, name) && !strings.Contains(name, ".")
	} else {
		ok = slices.Contains(names, name)
	}
	if ok && s.varies == nil {
		s.varies = &Effect{At: s.p.at(n.Pos()), What: s.name + " uses " + std.Name() + "." + name}
	}
	s.prints = s.prints || slices.Contains(printing[std.Path()], name)
}

// isFile reports whether n is os.File. The only values there are of it are those
// of os.Stdin, os.Stdout and os.Stderr, since nothing that opens a file is known:
// a call of any method of the last two stays in the program, whatever it is, and
// what holds the first is looked at where that is named.
func isFile(n *types.Named) bool { return pkgPath(n) == "os" && n.Obj().Name() == "File" }

// held reports whether v, a variable of the standard library that is not known,
// only holds a value of a type that is told, which is then looked at as any other
// value of it.
func (s *scan) held(id *ast.Ident, v *types.Var) bool {
	if ptr, ok := v.Type().(*types.Pointer); ok {
		n, ok := ptr.Elem().(*types.Named)
		if ok && isFile(n) {
			s.stds = append(s.stds, stdUsed{at: s.p.at(id.Pos()), t: n, of: "os." + v.Name()})
		}
		return ok && s.in.types.isStd(n.Obj().Pkg()) // value looks at it
	}
	of, ok := hiddenVars[v.Pkg().Path()+"."+v.Name()]
	if !ok {
		return false
	}
	t := v.Type()
	if of != "" {
		t = v.Pkg().Scope().Lookup(of).Type()
	}
	s.stds = append(s.stds, stdUsed{at: s.p.at(id.Pos()), t: t.(*types.Named), of: v.Pkg().Name() + "." + v.Name()})
	return true
}

// function notes that fn is named, and refuses one of the standard library that
// is not known.
func (s *scan) function(n ast.Node, fn *types.Func) {
	if fn.Pkg() == nil {
		return
	}
	if !s.in.types.isStd(fn.Pkg()) {
		s.funcs = append(s.funcs, fn)
		return
	}
	name, shown := stdName(fn)
	if !containedFunc(fn) {
		s.refuse(n, "uses %s, %s", shown, unknownReach)
		return
	}
	s.told(n, fn.Pkg(), name)
	path := fn.Pkg().Path()
	if slices.Contains(containedPackages[path].gives, name) {
		// It may give a value of a type that is not named.
		s.stds = append(s.stds, s.in.keeps()...)
	}
	switch {
	case path == "reflect" && name == "NewAt":
		s.usesUnsafe(n)
	case path == "reflect" && findsMethod(fn):
		s.in.find(s.facts, fn)
	case executes(fn):
		s.calls = append(s.calls, dynamic{anyInterface, []string{anyMethod}})
	}
	// What it is given may be used later, or by another function of the package,
	// so this is asked where it is named and not only where it is called.
	for v := range fn.Signature().Params().Variables() {
		t := v.Type()
		if sl, ok := t.Underlying().(*types.Slice); ok {
			t = sl.Elem()
		}
		// An any is looked at with the call.
		if iface, ok := t.Underlying().(*types.Interface); ok && iface.NumMethods() > 0 {
			s.asks(iface, askedBy(path))
		}
	}
}

// asks notes that the standard library may call the methods names of a value of
// iface, as well as those of the interface itself.
func (s *scan) asks(iface *types.Interface, names []string) {
	names = slices.Clone(names)
	for m := range iface.Methods() {
		names = append(names, m.Name())
	}
	slices.Sort(names)
	s.calls = append(s.calls, dynamic{iface, slices.Compact(names)})
}

func (s *scan) selector(x *ast.SelectorExpr) {
	sel := s.p.info.Selections[x]
	if sel == nil || sel.Kind() == types.FieldVal {
		return
	}
	fn := sel.Obj().(*types.Func)
	recv := fn.Signature().Recv()
	if !types.IsInterface(recv.Type()) {
		s.function(x.Sel, fn)
		return
	}
	iface, ok := recv.Type().Underlying().(*types.Interface)
	if !ok {
		s.refuse(x.Sel, "calls %s of a type that is not known", fn.Name())
		return
	}
	if findsMethod(fn) {
		s.in.find(s.facts, fn)
	}
	if barred(fn) {
		s.refuse(x.Sel, "calls %s of an interface, which may be a method of the standard library %s", fn.Name(), unknownReach)
		return
	}
	s.calls = append(s.calls, dynamic{iface, []string{fn.Name()}})
	if executes(fn) {
		s.calls = append(s.calls, dynamic{anyInterface, []string{anyMethod}})
	}
	// A value of the standard library may be behind the interface, which asks
	// more of what it is given.
	for v := range fn.Signature().Params().Variables() {
		if in, ok := v.Type().Underlying().(*types.Interface); ok && in.NumMethods() > 0 {
			s.asks(in, asked)
		}
	}
}

// call looks at what a function of the standard library is given as an any, and
// at what a panic is given, which is written out.
func (s *scan) call(n *ast.CallExpr) {
	written := []string{"Error", "Format", "GoString", "String"}
	if s.p.builtin(n) == "panic" {
		s.hands(n, typeOf(s.p, n.Args[0]), written)
		return
	}
	var id *ast.Ident
	fun := ast.Unparen(n.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(x.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(x.X)
	}
	switch x := fun.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	}
	if tv := s.p.info.Types[n.Fun]; tv.IsType() {
		s.unsafely(n, tv.Type)
		return
	}
	names := asked
	sig, _ := typeOf(s.p, n.Fun).Underlying().(*types.Signature)
	if sig == nil {
		return // a builtin
	}
	if fn, ok := s.p.info.Uses[id].(*types.Func); id != nil && ok && fn.Pkg() != nil {
		sig = fn.Signature()
		if s.in.types.isStd(fn.Pkg()) {
			names = askedBy(fn.Pkg().Path())
		} else if recv := sig.Recv(); recv == nil || !types.IsInterface(recv.Type()) {
			return // its own code says what it does with them
		}
	}
	// A function value may be one of the standard library too.
	var given []types.Type
	for _, arg := range n.Args {
		given = append(given, typesOf(s.p, arg)...)
	}
	for i, t := range given {
		last := sig.Params().Len() - 1
		if last < 0 {
			return
		}
		param := sig.Params().At(min(i, last)).Type()
		if sl, ok := param.Underlying().(*types.Slice); ok && sig.Variadic() && i >= last {
			param = sl.Elem()
		}
		if isOpen(param) {
			s.hands(n, t, names)
		}
	}
}

// isOpen reports whether t is an interface with no method, or a type parameter
// that asks for none.
func isOpen(t types.Type) bool {
	iface, ok := t.Underlying().(*types.Interface)
	return ok && iface.NumMethods() == 0
}

// hands notes that the methods names of a value of type t, and of what it holds,
// may be called.
func (s *scan) hands(at ast.Node, t types.Type, names []string) {
	seen := map[types.Type]bool{}
	var hand func(t types.Type)
	hand = func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		n, isNamed := types.Unalias(t).(*types.Named)
		if isNamed {
			for arg := range n.TypeArgs().Types() {
				hand(arg)
			}
		}
		if iface, ok := t.Underlying().(*types.Interface); ok {
			// What is in it may be a list or a struct, of values of any type.
			s.asks(iface, nil)
			s.asks(anyInterface, names)
			return
		}
		if isNamed && n.Obj().Pkg() != nil {
			if s.in.types.isStd(n.Obj().Pkg()) {
				if containedType(n) {
					// What it holds was handed to it, or is in a field that is
					// looked at where it is used.
					return
				}
				for _, part := range s.in.partsOf(n) {
					if fn := unknownOf(part, dynamic{anyInterface, names}); fn != nil {
						s.refuse(at, "gives a %s to what may call its method %s, %s", types.TypeString(n, (*types.Package).Name), fn.Name(), unknownReach)
						return
					}
				}
			} else {
				s.funcs = append(s.funcs, methodsNamed(n, names)...)
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			hand(u.Elem())
		case *types.Slice:
			hand(u.Elem())
		case *types.Array:
			hand(u.Elem())
		case *types.Chan:
			hand(u.Elem())
		case *types.Map:
			hand(u.Key())
			hand(u.Elem())
		case *types.Struct:
			s.funcs = append(s.funcs, methodsNamed(u, names)...)
			for f := range u.Fields() {
				hand(f.Type())
			}
		}
	}
	hand(t)
}

// keeps are the types of the standard library that are not known which a type a
// package declares holds: package reflect gives a hold of one that nothing names.
func (in *within) keeps() []stdUsed {
	if in.keptAsked {
		return in.kept
	}
	in.keptAsked = true
	// used are the types of the standard library that are known, and where each
	// is first used.
	used := map[*types.Named]string{}
	use := func(n *types.Named, at string) {
		if was, ok := used[n]; !ok || at < was {
			used[n] = at
		}
	}
	for _, p := range in.types.reachedPackages() {
		for e, tv := range p.info.Types {
			if tv.Type != nil {
				walkTypes(tv.Type, func(t types.Type) bool {
					if n, ok := types.Unalias(t).(*types.Named); ok && in.types.isStd(n.Obj().Pkg()) && containedType(n) {
						use(n, p.at(e.Pos()))
					}
					return true
				})
			}
		}
		for _, n := range p.wrote().named {
			walkTypes(n.Underlying(), func(t types.Type) bool {
				if _, isFunc := t.(*types.Signature); isFunc || types.IsInterface(t) {
					return false
				}
				held, ok := types.Unalias(t).(*types.Named)
				if ok && in.types.isStd(held.Obj().Pkg()) && !containedType(held) && !isFile(held) {
					in.kept = append(in.kept, stdUsed{at: p.at(n.Obj().Pos()), t: held})
				} else if ok && in.types.isStd(held.Obj().Pkg()) {
					use(held, p.at(n.Obj().Pos()))
				}
				return true
			})
		}
	}
	// reflect gives a hold too of what an exported field of a type that is
	// known holds.
	for _, n := range slices.SortedFunc(maps.Keys(used), func(a, b *types.Named) int {
		return cmp.Compare(types.TypeString(a, (*types.Package).Path), types.TypeString(b, (*types.Package).Path))
	}) {
		for _, part := range in.partsOf(n)[1:] {
			in.kept = append(in.kept, stdUsed{at: used[n], t: part})
		}
	}
	return in.kept
}

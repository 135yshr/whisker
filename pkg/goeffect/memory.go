package goeffect

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// A second, wider question than that of Func: may a call reach anything but
// the memory of the program? `whisker compare` asks it, and runs what may not in
// a program it throws away. A function that writes a package variable, keeps a
// cache, takes a lock or starts a goroutine is answered for, and nothing that
// reads or changes a file, the network, a process, the environment, a standard
// stream, the clock or a random number, that uses unsafe, or that is not known.
//
// The answer holds for the program and not only for one call, since what a call
// leaves behind may be used by the next: every call the program makes, and all
// that its packages do when it starts, is to be answered for. It then rests on
// this. A function value is made by code that names the function, so all that a
// function names is taken to be called; a method called through an interface may
// be that of any type the packages declare (see types, and reached.go); and a
// type of the standard library whose methods are not known is refused where a
// value of it is used.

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
	run, keeps := a.within(r).follow(nil, []*types.Func{fn}, []dynamic{{errorType.Underlying().(*types.Interface), []string{"Error"}}})
	if run.effect != nil {
		return Outside, nil, run.effect
	}
	j, narrow := a.Generic(path, name)
	if narrow == nil {
		return NoEffect, j, nil
	}
	return MemoryOnly, &Judgment{Strings: sortedKeys(run.strings), Runes: sortedKeys(run.runes), Ints: sortedKeys(run.ints)}, cmp.Or(keeps, narrow)
}

// StartReach is Reach of what the package path does when a program that links it
// and the package root starts, root being the one that imports it.
func (a *Analyzer) StartReach(root, path string) *Effect {
	r, p := a.load(root), a.load(path)
	for _, x := range []*pkg{r, p} {
		if x.err != nil {
			return &Effect{What: x.err.Error()}
		}
	}
	in := a.within(r)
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
	run, _ := in.follow(starts, nil, nil)
	return run.effect
}

// facts are what a function, or the value of a package variable, names.
type facts struct {
	effect *Effect
	// keeps is the first change of a package variable.
	keeps   *Effect
	funcs   []*types.Func
	vars    []*types.Var
	calls   []dynamic
	strings map[string]bool
	runes   map[rune]bool
	ints    map[int64]bool
}

type factsKey struct {
	node  ast.Node
	start bool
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
	// kept is a field that holds a type of the standard library that is not
	// known, which a value may be made of without naming it.
	kept      *Effect
	keptAsked bool
}

// callees are the methods a call through an interface may be of.
type callees struct {
	of  dynamic
	fns []*types.Func
}

func (a *Analyzer) within(root *pkg) *within {
	if a.roots == nil {
		a.roots = map[*pkg]*within{}
	}
	in := a.roots[root]
	if in == nil {
		in = &within{a: a, types: newWalk(a, root), facts: map[factsKey]*facts{}, callees: map[string][]*callees{}}
		a.roots[root] = in
	}
	return in
}

// follow goes over starts and fns, and all that they may lead to, until one has
// an effect outside the memory.
func (in *within) follow(starts []*facts, fns []*types.Func, calls []dynamic) (out *walk, keeps *Effect) {
	out = newWalk(in.a, in.types.p)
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
	asked := map[*callees]bool{}
	call := func(calls []dynamic) {
		for _, d := range calls {
			if c := in.methodsOf(d); !asked[c] {
				asked[c] = true
				reach(c.fns)
			}
		}
	}
	call(calls)
	for len(work) > 0 {
		f := work[0]
		work = work[1:]
		if f.effect != nil {
			out.effect = f.effect
			return out, nil
		}
		keeps = cmp.Or(keeps, f.keeps)
		for s := range f.strings {
			out.strings[s] = true
		}
		for r := range f.runes {
			out.runes[r] = true
		}
		for i := range f.ints {
			out.ints[i] = true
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
	return out, keeps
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
		if in.mayBe(t, d.iface) {
			c.fns = append(c.fns, methodsNamed(t, d.names)...)
		}
	}
	for _, t := range in.types.namedTypes() {
		add(t)
	}
	for _, t := range in.types.unnamedTypes() {
		add(t)
	}
	in.callees[key] = append(in.callees[key], c)
	return c
}

// methodsNamed are the methods of t, or of a pointer to it, that are named so.
func methodsNamed(t types.Type, names []string) (fns []*types.Func) {
	for sel := range types.NewMethodSet(types.NewPointer(t)).Methods() {
		if fn := sel.Obj().(*types.Func); slices.Contains(names, fn.Name()) {
			fns = append(fns, fn)
		}
	}
	return fns
}

// mayBe reports whether a value of iface may be a t or a pointer to one. Where a
// type is not told, as in a generic function, the names of the methods decide.
func (in *within) mayBe(t types.Type, iface *types.Interface) bool {
	named, _ := t.(*types.Named)
	open := named != nil && named.TypeParams().Len() > 0
	for m := range iface.Methods() {
		walkTypes(m.Type(), func(t types.Type) bool {
			_, isParam := types.Unalias(t).(*types.TypeParam)
			open = open || isParam
			return !open
		})
	}
	for e := range iface.EmbeddedTypes() {
		walkTypes(e, func(t types.Type) bool {
			_, isParam := types.Unalias(t).(*types.TypeParam)
			open = open || isParam
			return !open
		})
	}
	if !open {
		return types.Implements(t, iface) || types.Implements(types.NewPointer(t), iface)
	}
	for m := range iface.Methods() {
		if obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, m.Pkg(), m.Name()); obj == nil {
			return false
		}
	}
	return true
}

// walkTypes gives each type t is written with to visit, until that answers false
// for one, whose parts are then left out.
func walkTypes(t types.Type, visit func(types.Type) bool) {
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		if !visit(t) {
			return
		}
		switch u := types.Unalias(t).(type) {
		case *types.Named:
			for arg := range u.TypeArgs().Types() {
				walk(arg)
			}
		case *types.Pointer:
			walk(u.Elem())
		case *types.Slice:
			walk(u.Elem())
		case *types.Array:
			walk(u.Elem())
		case *types.Chan:
			walk(u.Elem())
		case *types.Map:
			walk(u.Key())
			walk(u.Elem())
		case *types.Union:
			for term := range u.Terms() {
				walk(term.Type())
			}
		case *types.Struct:
			for f := range u.Fields() {
				walk(f.Type())
			}
		case *types.Interface:
			for m := range u.Methods() {
				walk(m.Type())
			}
			for e := range u.EmbeddedTypes() {
				walk(e)
			}
		case *types.Tuple:
			for v := range u.Variables() {
				walk(v.Type())
			}
		case *types.Signature:
			walk(u.Params())
			walk(u.Results())
		}
	}
	walk(t)
}

// ofFunc is of of a function by its object.
func (in *within) ofFunc(fn *types.Func) *facts {
	refuse := func(at, format string, args ...any) *facts {
		return &facts{effect: &Effect{At: at, What: fmt.Sprintf(format, args...)}}
	}
	// A type of a module has the methods of what it embeds: those of an
	// interface are of whatever is in it.
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		if findsMethod(fn) {
			return refuse("", "a type embeds an interface with the method %s, which finds a method or a type through reflect", fn.Name())
		}
		return &facts{calls: []dynamic{{recv.Type().Underlying().(*types.Interface), []string{fn.Name()}}}}
	}
	if in.types.isStd(fn.Pkg()) {
		if _, shown := stdName(fn); !containedFunc(fn) {
			return refuse("", "a type has the method %s, which is not known to stay in the memory of the program", shown)
		}
		return &facts{}
	}
	p := in.a.pkgs[fn.Pkg().Path()]
	d := p.decls[fn]
	switch {
	case d == nil:
		return refuse(p.at(fn.Pos()), "%s has no body that is read", fn.Name())
	case d.Body == nil:
		return refuse(p.at(fn.Pos()), "%s is not written in Go", fn.Name())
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
	s := &scan{facts: f, in: in, p: p, name: "the start of " + p.types.Name()}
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

// value looks at the type of a value that is used: one of the standard library
// must be known, and what an interface in a struct of it holds may be called
// by its methods.
func (s *scan) value(e ast.Expr, t types.Type) {
	if tuple, ok := t.(*types.Tuple); ok {
		for v := range tuple.Variables() {
			s.value(e, v.Type())
		}
		return
	}
	for t != nil {
		if b, ok := t.Underlying().(*types.Basic); ok && b.Kind() == types.UnsafePointer {
			s.refuse(e, "uses unsafe")
			return
		}
		if n, ok := types.Unalias(t).(*types.Named); ok {
			for arg := range n.TypeArgs().Types() {
				s.value(e, arg)
			}
			if n.Obj().Pkg() == nil || !s.in.types.isStd(n.Obj().Pkg()) {
				return
			}
			if !containedType(n) {
				s.refuse(e, "uses a %s, %s", types.TypeString(n, (*types.Package).Name), unknownReach)
				return
			}
			if st, ok := n.Underlying().(*types.Struct); ok {
				for f := range st.Fields() {
					if iface, ok := f.Type().Underlying().(*types.Interface); ok && f.Exported() {
						s.asks(iface, askedBy(pkgPath(n)))
					}
				}
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			t = u.Elem()
		case *types.Slice:
			t = u.Elem()
		case *types.Array:
			t = u.Elem()
		case *types.Chan:
			t = u.Elem()
		case *types.Map:
			s.value(e, u.Key())
			t = u.Elem()
		case *types.Struct:
			if _, isNamed := types.Unalias(t).(*types.Named); !isNamed {
				for f := range u.Fields() {
					s.value(e, f.Type())
				}
			}
			return
		default:
			return
		}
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
			s.vars = append(s.vars, obj)
		case !containedPackages[obj.Pkg().Path()].knows(obj.Name()):
			s.refuse(id, "uses %s.%s, %s", obj.Pkg().Name(), obj.Name(), unknownReach)
		}
	case *types.Func:
		if obj.Signature().Recv() == nil {
			s.function(id, obj)
		}
	case *types.Builtin:
		switch name := obj.Name(); {
		case obj.Pkg() == types.Unsafe:
			if name != "Sizeof" && name != "Alignof" && name != "Offsetof" {
				s.refuse(id, "uses unsafe")
			}
		case name == "print" || name == "println":
			s.refuse(id, "prints")
		}
	}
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
	path := fn.Pkg().Path()
	if slices.Contains(containedPackages[path].gives, name) {
		if kept := s.in.keeps(); kept != nil {
			s.refuse(n, "uses %s, which may give a value of a type that is not named, and %s %s", shown, kept.At, kept.What)
			return
		}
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
		s.refuse(x.Sel, "finds a method or a type through reflect (%s)", fn.Name())
		return
	}
	s.calls = append(s.calls, dynamic{iface, []string{fn.Name()}})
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
		s.hands(typeOf(s.p, n.Args[0]), written)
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
	names := asked
	sig, _ := typeOf(s.p, n.Fun).Underlying().(*types.Signature)
	if sig == nil {
		return // a conversion or a builtin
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
			s.hands(t, names)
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
func (s *scan) hands(t types.Type, names []string) {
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
				// What it holds was handed to it, or is in a field that is
				// looked at where it is used.
				return
			}
			s.funcs = append(s.funcs, methodsNamed(n, names)...)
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

// keeps is a type a package declares that holds one of the standard library
// that is not known and has methods: package reflect gives a hold of it that
// nothing names.
func (in *within) keeps() *Effect {
	if in.keptAsked {
		return in.kept
	}
	in.keptAsked = true
	for _, p := range in.types.reachedPackages() {
		for _, n := range p.wrote().named {
			walkTypes(n.Underlying(), func(t types.Type) bool {
				if _, isFunc := t.(*types.Signature); isFunc || types.IsInterface(t) {
					return false
				}
				held, ok := types.Unalias(t).(*types.Named)
				if ok && in.kept == nil && in.types.isStd(held.Obj().Pkg()) && !containedType(held) &&
					types.NewMethodSet(types.NewPointer(held)).Len() > 0 {
					in.kept = &Effect{At: p.at(n.Obj().Pos()), What: fmt.Sprintf("holds a %s, %s", types.TypeString(held, (*types.Package).Name), unknownReach)}
				}
				return in.kept == nil
			})
		}
	}
	return in.kept
}

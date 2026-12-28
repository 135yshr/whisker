package goeffect

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
)

// walk judges one function: it follows what the function calls, and keeps what
// can only be judged once all of it is known.
//
// Whether a write reaches memory that outlives the call is told by types. The
// memory a package variable that is read, or an argument, leads to is a set of
// types (roots), and a write through a slice, a map or a pointer that was not
// made in the function that writes is one of a type (writes): Go has no other
// name for memory of one type than a reference to it or to what holds it, so a
// write and a root whose types do not meet are of different memory.
type walk struct {
	a *Analyzer
	p *pkg
	// starting says that what runs when a program starts is judged, which may
	// change package variables.
	starting bool
	effect   *Effect
	work     []*item
	funcs    map[*types.Func]bool
	vars     map[*types.Var]bool
	inits    map[*pkg]bool
	dynamics []dynamic
	writes   []write
	roots    memory
	// opaque is where a method of an unknown type of the standard library is
	// called that may change what it is called on.
	opaque *Effect

	strings map[string]bool
	runes   map[rune]bool
	ints    map[int64]bool
}

// item is a function, or the value of a package variable, to walk.
type item struct {
	p    *pkg
	node ast.Node
	// init says that the node runs when the program starts.
	init bool
	// given are the values each local variable is given, and unknown those that
	// are given one that is not told: a parameter, say.
	given   map[*types.Var][]ast.Expr
	unknown map[*types.Var]bool
	judging map[*types.Var]bool
	// called are the names of functions that are called where they are
	// written, whose call is judged with its arguments.
	called map[*ast.Ident]bool
}

// dynamic is a value of an interface whose methods may be called: those named,
// or all when names is nil.
type dynamic struct {
	iface *types.Interface
	names []string
}

// write is a write of memory reached through a reference: path are the types
// of what is written and of what holds it, up to what the reference leads to,
// the last.
type write struct {
	at      string
	path    []types.Type
	isSlice bool
}

func newWalk(a *Analyzer, p *pkg) *walk {
	return &walk{a: a, p: p, funcs: map[*types.Func]bool{}, vars: map[*types.Var]bool{}, inits: map[*pkg]bool{},
		strings: map[string]bool{}, runes: map[rune]bool{}, ints: map[int64]bool{}}
}

func (w *walk) fail(at, format string, args ...any) {
	if w.effect == nil {
		w.effect = &Effect{At: at, What: fmt.Sprintf(format, args...)}
	}
}

func (w *walk) judgment() *Judgment {
	return &Judgment{Strings: sortedKeys(w.strings), Runes: sortedKeys(w.runes), Ints: sortedKeys(w.ints)}
}

// taken notes a parameter of type t: what it leads to is the caller's.
func (w *walk) taken(t types.Type, what string) {
	if foreign := foreignType(t); foreign != "" {
		w.fail("", "%s a value of %s, and what that does is not known", what, foreign)
		return
	}
	w.roots.add(t)
}

func (w *walk) queue(p *pkg, n ast.Node) {
	w.work = append(w.work, &item{p: p, node: n, init: w.starting})
}

// reach walks fn, once.
func (w *walk) reach(fn *types.Func) {
	fn = fn.Origin()
	if w.funcs[fn] {
		return
	}
	w.funcs[fn] = true
	if fn.Pkg() == nil {
		return // Error of error
	}
	p, ok := w.a.pkgs[fn.Pkg().Path()]
	if !ok || p.types != fn.Pkg() {
		w.stdValue(fn, "")
		return
	}
	d := p.decls[fn]
	switch {
	case d == nil:
		w.fail(p.at(fn.Pos()), "%s has no body that is read", fn.Name())
	case d.Body == nil:
		w.fail(p.at(fn.Pos()), "%s is not written in Go", fn.Name())
	default:
		w.queue(p, d)
	}
}

// finish walks what is left, follows the interfaces to a fixed point, and
// compares the writes with what outlives the call.
func (w *walk) finish() {
	named := w.namedTypes()
	for done := 0; ; {
		for len(w.work) > 0 && w.effect == nil {
			it := w.work[0]
			w.work = w.work[1:]
			w.visit(it)
		}
		if w.effect != nil {
			return
		}
		if done == len(w.dynamics) {
			break
		}
		for ; done < len(w.dynamics); done++ {
			d := w.dynamics[done]
			for _, t := range named {
				if d.maybe(t) {
					w.reachMethods(t, d.names)
				}
			}
		}
	}
	if w.starting {
		return
	}
	for _, wr := range w.writes {
		if t := w.roots.meets(wr); t != nil {
			w.fail(wr.at, "it changes a %s, which may be one that outlives the call", types.TypeString(t, (*types.Package).Name))
			return
		}
	}
	if t := w.roots.changeable(); w.opaque != nil && t != nil {
		w.fail(w.opaque.At, "%s, which may change a %s that outlives the call", w.opaque.What, types.TypeString(t, (*types.Package).Name))
	}
}

// namedTypes are the types declared in the package judged and in those of the
// modules it imports, in order.
func (w *walk) namedTypes() []*types.Named {
	seen := map[*types.Package]bool{}
	var out []*types.Named
	var add func(tp *types.Package)
	add = func(tp *types.Package) {
		if seen[tp] {
			return
		}
		seen[tp] = true
		p := w.a.pkgs[tp.Path()]
		if p == nil || p.types != tp {
			return
		}
		var ids []*ast.Ident
		for id, obj := range p.info.Defs {
			if tn, ok := obj.(*types.TypeName); ok && !tn.IsAlias() {
				ids = append(ids, id)
			}
		}
		slices.SortFunc(ids, func(a, b *ast.Ident) int { return int(a.Pos() - b.Pos()) })
		for _, id := range ids {
			if n, ok := p.info.Defs[id].Type().(*types.Named); ok && !types.IsInterface(n) {
				out = append(out, n)
			}
		}
		for _, imp := range tp.Imports() {
			add(imp)
		}
	}
	add(w.p.types)
	return out
}

// maybe reports whether a value of d may be of the type t, or a pointer to it.
func (d dynamic) maybe(t *types.Named) bool {
	if t.TypeParams().Len() > 0 {
		for m := range d.iface.Methods() {
			if obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, m.Pkg(), m.Name()); obj == nil {
				return false
			}
		}
		return true
	}
	return types.Implements(t, d.iface) || types.Implements(types.NewPointer(t), d.iface)
}

// reachMethods walks the methods of t named in names, or all of them.
func (w *walk) reachMethods(t *types.Named, names []string) {
	set := types.NewMethodSet(types.NewPointer(t))
	for sel := range set.Methods() {
		fn := sel.Obj().(*types.Func)
		if names != nil && !slices.Contains(names, fn.Name()) {
			continue
		}
		if recv := fn.Type().(*types.Signature).Recv(); recv != nil && types.IsInterface(recv.Type()) {
			w.dynamics = append(w.dynamics, dynamic{recv.Type().Underlying().(*types.Interface), []string{fn.Name()}})
			continue
		}
		w.reach(fn)
	}
}

// visit walks one item.
func (w *walk) visit(it *item) {
	it.prepare()
	p := it.p
	var parents []ast.Node
	ints := map[int64]bool{}
	ast.Inspect(it.node, func(n ast.Node) bool {
		if n == nil {
			parents = parents[:len(parents)-1]
			return true
		}
		if w.effect != nil {
			return false
		}
		if e, ok := n.(ast.Expr); ok {
			if b, ok := typeOf(p, e).(*types.Basic); ok && b.Kind() == types.UnsafePointer {
				w.fail(p.at(n.Pos()), "it uses unsafe")
				return false
			}
		}
		if lit, ok := n.(*ast.FuncLit); ok && it.init && !w.starting && n != it.node {
			// It runs when it is called, not when the program starts.
			w.work = append(w.work, &item{p: p, node: lit})
			return false
		}
		switch n := n.(type) {
		case *ast.GoStmt:
			w.fail(p.at(n.Pos()), "it starts a goroutine")
		case *ast.SelectStmt, *ast.SendStmt:
			w.fail(p.at(n.Pos()), "it uses a channel")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				w.fail(p.at(n.Pos()), "it uses a channel")
			}
		case *ast.RangeStmt:
			switch underlying(p, n.X).(type) {
			case *types.Map:
				if w.starting {
					break // only what is read later may differ, and is judged then
				}
				w.fail(p.at(n.Pos()), "it ranges over a map, whose order differs from run to run")
			case *types.Chan:
				w.fail(p.at(n.Pos()), "it uses a channel")
			}
			if n.Tok == token.ASSIGN {
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if e != nil {
						w.write(it, e)
					}
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					w.write(it, l)
				}
			}
		case *ast.IncDecStmt:
			w.write(it, n.X)
		case *ast.CallExpr:
			w.call(it, n)
		case *ast.SelectorExpr:
			w.selector(it, n)
		case *ast.Ident:
			w.ident(it, n, parents)
		case *ast.BasicLit:
			w.literal(n, ints)
		}
		if w.effect != nil {
			return false
		}
		parents = append(parents, n)
		return true
	})
	// A table of numbers says nothing of what a branch turns on.
	if len(ints) <= maxInts {
		for i := range ints {
			w.ints[i] = true
		}
	}
}

// maxInts is how many numbers one function or variable may name for them to be
// taken for the values its branches turn on.
const maxInts = 64

func (w *walk) literal(n *ast.BasicLit, ints map[int64]bool) {
	switch n.Kind {
	case token.STRING:
		if s, err := strconv.Unquote(n.Value); err == nil {
			w.strings[s] = true
		}
	case token.CHAR:
		if r, _, _, err := strconv.UnquoteChar(n.Value[1:len(n.Value)-1], '\''); err == nil {
			w.runes[r] = true
		}
	case token.INT:
		if i, ok := constant.Int64Val(constant.MakeFromLiteral(n.Value, n.Kind, 0)); ok {
			ints[i] = true
		}
	}
}

func typeOf(p *pkg, e ast.Expr) types.Type {
	t := p.info.TypeOf(e)
	if t == nil {
		return types.Typ[types.Invalid]
	}
	return t
}

// underlying is the type e has at its core.
func underlying(p *pkg, e ast.Expr) types.Type { return typeOf(p, e).Underlying() }

// ident looks at a name where it is used: a package variable, a function, or
// what only package unsafe and the builtins have.
func (w *walk) ident(it *item, id *ast.Ident, parents []ast.Node) {
	p := it.p
	switch obj := p.info.Uses[id].(type) {
	case *types.Var:
		if isPackageVar(obj) {
			w.packageVar(it, id, obj, parents)
		}
	case *types.Func:
		if it.called[id] {
			return
		}
		if recv := obj.Type().(*types.Signature).Recv(); recv != nil {
			return // looked at with its selector
		}
		if w.isStd(obj.Pkg()) {
			w.stdValue(obj, p.at(id.Pos()))
			return
		}
		w.reach(obj)
	case *types.Builtin:
		switch {
		case obj.Pkg() == types.Unsafe:
			w.fail(p.at(id.Pos()), "it uses unsafe")
		case obj.Name() == "print" || obj.Name() == "println":
			w.fail(p.at(id.Pos()), "it prints")
		case obj.Name() == "close":
			w.fail(p.at(id.Pos()), "it uses a channel")
		}
	case *types.TypeName:
		if obj.Pkg() == types.Unsafe {
			w.fail(p.at(id.Pos()), "it uses unsafe")
		}
	}
}

func (w *walk) isStd(tp *types.Package) bool {
	if tp == nil {
		return true
	}
	p, ok := w.a.pkgs[tp.Path()]
	return !ok || p.types != tp
}

// selector looks at x.M where M is a method: which functions it may be.
func (w *walk) selector(it *item, x *ast.SelectorExpr) {
	s := it.p.info.Selections[x]
	if s == nil || s.Kind() == types.FieldVal {
		return
	}
	fn := s.Obj().(*types.Func)
	at := it.p.at(x.Sel.Pos())
	if recv := fn.Type().(*types.Signature).Recv(); types.IsInterface(recv.Type()) {
		iface, ok := recv.Type().Underlying().(*types.Interface)
		if !ok {
			w.fail(at, "it calls %s of a type that is not known", fn.Name())
			return
		}
		w.dynamics = append(w.dynamics, dynamic{iface, []string{fn.Name()}})
		if !slices.Contains(stillMethods, fn.Name()) && w.opaque == nil {
			w.opaque = &Effect{At: at, What: "it calls " + fn.Name() + " of an interface"}
		}
		return
	}
	if !w.isStd(fn.Pkg()) {
		w.reach(fn)
		return
	}
	if !it.called[x.Sel] {
		w.stdValue(fn, at)
	}
	if takesPointer(s) && s.Kind() == types.MethodVal && !stdKeeps(fn) {
		w.through(it, x, s, []types.Type{deref(fn.Type().(*types.Signature).Recv().Type())})
	}
}

func deref(t types.Type) types.Type {
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		return ptr.Elem()
	}
	return t
}

// packageVar looks at a package variable that is read: it must be one nothing
// changes, and what it holds is memory that outlives the call.
func (w *walk) packageVar(it *item, id *ast.Ident, v *types.Var, parents []ast.Node) {
	at := it.p.at(id.Pos())
	if w.isStd(v.Pkg()) {
		if !stdVarKnown(v) {
			w.fail(at, "it uses %s.%s, which is not known to stay as it is", v.Pkg().Name(), v.Name())
		}
		return
	}
	p := w.a.pkgs[v.Pkg().Path()]
	if by := p.written[v]; by != nil && !w.starting && !it.init {
		w.fail(at, "it uses the package variable %s, and %s %s", v.Name(), by.At, by.What)
		return
	}
	if !w.starting && !it.init {
		w.leadsTo(it, at, id, v, p, parents)
	}
	if w.vars[v] || w.effect != nil {
		return
	}
	w.vars[v] = true
	if vs := p.values[v]; vs != nil {
		for _, e := range vs.Values {
			_, isLit := ast.Unparen(e).(*ast.FuncLit)
			w.work = append(w.work, &item{p: p, node: e, init: !isLit})
		}
	}
	if p.byInit[v] && !w.inits[p] {
		w.inits[p] = true
		for _, d := range p.inits {
			w.work = append(w.work, &item{p: p, node: d, init: true})
		}
	}
}

// leadsTo notes what the package variable v, read at id, gives the function a
// hold of. A use that takes only a number or a text out of it gives none.
func (w *walk) leadsTo(it *item, at string, id *ast.Ident, v *types.Var, p *pkg, parents []ast.Node) {
	var e ast.Expr = id
	i := len(parents) - 1
	if i >= 0 {
		if sel, ok := parents[i].(*ast.SelectorExpr); ok && sel.Sel == id {
			e = sel // written pkg.Var
			i--
		}
	}
	whole := true
	for ; i >= 0; i-- {
		switch up := parents[i].(type) {
		case *ast.ParenExpr:
			e = up
			continue
		case *ast.StarExpr:
			e, whole = up, false
			continue
		case *ast.IndexExpr:
			if up.X == e {
				e, whole = up, false
				continue
			}
		case *ast.SelectorExpr:
			if s := it.p.info.Selections[up]; s != nil && s.Kind() == types.FieldVal {
				e, whole = up, false
				continue
			}
		case *ast.BinaryExpr:
			return // a comparison
		case *ast.CallExpr:
			if up.Fun == e {
				break
			}
			if b := it.p.builtin(up); b == "len" || b == "cap" {
				return
			}
		case *ast.RangeStmt:
			if up.X == e {
				if el := elem(typeOf(it.p, e)); el != nil && !holds(el, isReference) {
					return
				}
			}
		}
		break
	}
	t := typeOf(it.p, e)
	if !holds(t, isReference) {
		return
	}
	if holds(v.Type(), isFuncOrChan) && (p.byInit[v] || makesFunc(p, v)) {
		w.fail(at, "it uses the package variable %s, which holds a function that may keep something between calls", v.Name())
		return
	}
	if whole && types.IsInterface(t) {
		// What an interface leads to is told by what it was given.
		vs := p.values[v]
		if p.byInit[v] || vs == nil || len(vs.Values) != len(vs.Names) {
			w.fail(at, "it uses the package variable %s, and what it holds is not told by its type", v.Name())
			return
		}
		for j, name := range vs.Names {
			if p.info.Defs[name] == v {
				t = typeOf(p, vs.Values[j])
			}
		}
	}
	if holds(t, isOpenInterface) {
		w.fail(at, "it uses the package variable %s, and what it holds is not told by its type", v.Name())
		return
	}
	w.roots.add(t)
}

// makesFunc reports whether the value of v is made by a call that gives a
// function, which may hold variables of its own.
func makesFunc(p *pkg, v *types.Var) bool {
	made := false
	if vs := p.values[v]; vs != nil {
		for _, e := range vs.Values {
			ast.Inspect(e, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.CallExpr:
					if !p.info.Types[n.Fun].IsType() && holds(typeOf(p, n), isFuncOrChan) {
						made = true
					}
				}
				return true
			})
		}
	}
	return made
}

// call looks at a call for what it does with its arguments: a builtin that
// changes one, or a function of the standard library. What a function of a
// module does is looked at where it is named.
func (w *walk) call(it *item, n *ast.CallExpr) {
	p := it.p
	fun := ast.Unparen(n.Fun)
	if tv := p.info.Types[fun]; tv.IsType() {
		return
	}
	switch p.builtin(n) {
	case "copy", "append", "clear", "delete":
		if len(n.Args) > 0 {
			w.changes(it, n.Args[0])
		}
		return
	case "":
	default:
		return
	}
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(x.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(x.X)
	}
	var id *ast.Ident
	switch x := fun.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		if s := p.info.Selections[x]; s != nil && s.Kind() != types.MethodVal {
			return
		}
		id = x.Sel
	default:
		return
	}
	fn, ok := p.info.Uses[id].(*types.Func)
	if !ok || !w.isStd(fn.Pkg()) {
		return
	}
	if recv := fn.Type().(*types.Signature).Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return
	}
	it.called[id] = true
	w.stdCall(it, fn, n)
}

// changes notes that what the reference e leads to is changed.
func (w *walk) changes(it *item, e ast.Expr) {
	t := typeOf(it.p, e)
	switch u := t.Underlying().(type) {
	case *types.Slice:
		w.byReference(it, e, []types.Type{u.Elem()}, true)
	case *types.Map:
		w.byReference(it, e, []types.Type{t}, false)
	case *types.Pointer:
		w.byReference(it, e, []types.Type{u.Elem()}, false)
	case *types.TypeParam, *types.Interface:
		w.fail(it.p.at(e.Pos()), "it changes a value whose type is not told")
	}
}

// write notes that e is given a value.
func (w *walk) write(it *item, e ast.Expr) {
	p := it.p
	path := []types.Type{typeOf(p, e)}
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			w.writeVar(it, x)
			return
		case *ast.SelectorExpr:
			s := p.info.Selections[x]
			if s == nil {
				w.writeVar(it, x.Sel)
				return
			}
			w.through(it, x, s, path)
			return
		case *ast.IndexExpr:
			t := typeOf(p, x.X)
			switch u := t.Underlying().(type) {
			case *types.Array:
				path = append(path, t)
				e = x.X
				continue
			case *types.Slice:
				w.byReference(it, x.X, path, true)
			case *types.Pointer:
				w.byReference(it, x.X, append(path, u.Elem()), false)
			case *types.Map:
				w.byReference(it, x.X, []types.Type{t}, false)
			default:
				w.fail(p.at(e.Pos()), "it changes a value whose type is not told")
			}
			return
		case *ast.StarExpr:
			w.byReference(it, x.X, path, false)
			return
		default:
			return
		}
	}
}

func (w *walk) writeVar(it *item, id *ast.Ident) {
	v, _ := it.p.info.ObjectOf(id).(*types.Var)
	if !isPackageVar(v) || (it.init || w.starting) && !w.isStd(v.Pkg()) {
		return
	}
	if w.isStd(v.Pkg()) {
		w.fail(it.p.at(id.Pos()), "it changes the variable %s.%s", v.Pkg().Name(), v.Name())
		return
	}
	w.fail(it.p.at(id.Pos()), "it changes the package variable %s", v.Name())
}

// through notes a write of path, which is in the field x names or in what the
// method x names is called on, with the fields embedded on the way there.
func (w *walk) through(it *item, x *ast.SelectorExpr, s *types.Selection, path []types.Type) {
	cur := s.Recv()
	pointer, embedded := isPointer(cur), false
	cur = deref(cur)
	holders := []types.Type{cur}
	for _, i := range s.Index()[:len(s.Index())-1] {
		st, ok := cur.Underlying().(*types.Struct)
		if !ok {
			break
		}
		cur = st.Field(i).Type()
		if isPointer(cur) {
			cur, holders, embedded = deref(cur), nil, true
		}
		holders = append(holders, cur)
	}
	slices.Reverse(holders)
	path = append(path, holders...)
	switch {
	case embedded:
		w.note(write{at: it.p.at(x.Pos()), path: path})
	case pointer:
		w.byReference(it, x.X, path, false)
	default:
		w.writeWithin(it, x.X, path)
	}
}

// writeWithin is write of a part of e, whose types are path.
func (w *walk) writeWithin(it *item, e ast.Expr, path []types.Type) {
	n := len(w.writes)
	w.write(it, e)
	for i := n; i < len(w.writes); i++ {
		w.writes[i].path = append(slices.Clone(path), w.writes[i].path...)
	}
}

// byReference notes a write through the reference e, unless what e leads to was
// made here.
func (w *walk) byReference(it *item, e ast.Expr, path []types.Type, isSlice bool) {
	if it.init && isPackageVar(it.p.rootVar(e)) || it.fresh(e) {
		return
	}
	w.note(write{at: it.p.at(e.Pos()), path: path, isSlice: isSlice})
}

func (w *walk) note(wr write) {
	if !w.starting {
		w.writes = append(w.writes, wr)
	}
}

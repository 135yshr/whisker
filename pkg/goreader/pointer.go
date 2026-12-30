package goreader

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// A function writes through a parameter that is a pointer, or through its
// pointer receiver, where it assigns *p or a field of p, hands p on to a
// parameter that is written through, or calls on p a method that writes. A
// pointer to a strings.Builder or a bytes.Buffer counts as written whatever is
// done with it. Such a parameter is read as taking what the pointer points at,
// and giving it back as one more result (see Func.InOut), before the results Go
// declares.
//
// What makes that exact is that nothing but the call reaches what the pointer
// points at while the function runs, and nothing keeps the pointer after it:
//
//   - the pointer is only read and written as *p and p.F, has methods called on
//     it, and is handed to functions of the module: it is not stored, returned,
//     compared (with nil either) or captured;
//   - what is handed to such a parameter is &x of a local variable, a pointer of
//     the caller's own (p := &T{...}, new(T), or &v of a variable not used
//     after), or a parameter the caller writes through itself. None of them is
//     nil;
//   - two arguments of one call are not the same variable, and no other
//     argument or receiver that could hold a pointer names one of them;
//   - the call is a statement, the value of an assignment or of a var
//     declaration, or what a return gives, so that the order of what else is
//     read and written around it is certain. It may be the only operand of
//     conversions there, x := T(f(&s)), which is assigned to a variable.
//
// Only Go calls such a function: a Whisker value is not written, so Read
// refuses it.

const pointerIs = "a pointer that is written through is read only as *p and p.F, with methods called on it, and handed to a function of the module: it is not copied, stored, returned (but one of the function's own), compared or captured"

const handedIs = "what a parameter that is written through is given is read only as &x of a local variable, a pointer of the function's own (p := &T{...}, new(T), or &v of a variable not used after), or a parameter that the function writes through itself"

const statementOnly = "which writes through a pointer it is given, is read only as a statement, as the value of an assignment or a var declaration, or in a return"

// ptrFlow is the variable v handed to the parameter at, the receiver counted
// first, of the function to.
type ptrFlow struct {
	v  *types.Var
	to *types.Func
	at int
}

// scanPointers finds what of decl is assigned through a pointer variable, and
// which variables are handed to which parameters.
func scanPointers(info *types.Info, decl *ast.FuncDecl) (assigned map[*types.Var]bool, flows []ptrFlow) {
	assigned = map[*types.Var]bool{}
	use := func(e ast.Expr) *types.Var {
		id, ok := e.(*ast.Ident)
		if !ok {
			return nil
		}
		v, _ := info.Uses[id].(*types.Var)
		return v
	}
	through := func(e ast.Expr) {
		if e == nil {
			return
		}
		e = ast.Unparen(e)
		if _, plain := e.(*ast.Ident); plain {
			return
		}
		if v := use(baseOf(e)); v != nil && isPointerType(v.Type()) {
			assigned[v] = true
		}
	}
	// handed notes e, given to the parameter at of to: p, or &x.
	handed := func(e ast.Expr, to *types.Func, at int) {
		e = ast.Unparen(e)
		if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
			e = baseOf(u.X)
		}
		if v := use(e); v != nil {
			flows = append(flows, ptrFlow{v: v, to: to, at: at})
		}
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					through(l)
				}
			}
		case *ast.IncDecStmt:
			through(n.X)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				through(n.Key)
				through(n.Value)
			}
		case *ast.CallExpr:
			fo, recv := staticCallee(info, n)
			if fo == nil {
				return true
			}
			off := 0
			if recv != nil {
				off = 1
				// The method has the address of what it is called on.
				if v := use(baseOf(recv)); v != nil {
					flows = append(flows, ptrFlow{v: v, to: fo, at: 0})
				}
			}
			for i, a := range n.Args {
				handed(a, fo, i+off)
			}
		}
		return true
	})
	return assigned, flows
}

// baseOf is what the chain of fields, elements and dereferences e starts at.
func baseOf(e ast.Expr) ast.Expr {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return x
			}
			e = x.X
		default:
			return x
		}
	}
}

func isPointerType(t types.Type) bool {
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// staticCallee is the function, or with recv the method of a value that is no
// interface, that call names, and nil for any other call.
func staticCallee(info *types.Info, call *ast.CallExpr) (fo *types.Func, recv ast.Expr) {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		fo, _ = info.Uses[f].(*types.Func)
	case *ast.SelectorExpr:
		if sel, ok := info.Selections[f]; ok {
			if sel.Kind() != types.MethodVal || types.IsInterface(sel.Recv()) || len(sel.Index()) != 1 {
				return nil, nil
			}
			fo, _ = sel.Obj().(*types.Func)
			return fo, f.X
		}
		fo, _ = info.Uses[f.Sel].(*types.Func)
	}
	return fo, nil
}

// written says of each parameter of fo, the receiver first, whether fo writes
// through it; nil where it writes through none, or fo is not a function of the
// module that could be read.
func (r *Reader) written(fo *types.Func) []bool {
	if w, ok := r.writes[fo]; ok {
		return w
	}
	type node struct {
		out    []bool
		params []*types.Var
		flows  []ptrFlow
		any    bool
	}
	// Every function reached that is not yet settled, and then the least that
	// holds of all of them together: they may call each other.
	found := map[*types.Func]*node{}
	var add func(g *types.Func)
	add = func(g *types.Func) {
		if _, ok := found[g]; ok {
			return
		}
		if _, ok := r.writes[g]; ok {
			return
		}
		n := &node{}
		found[g] = n
		p, decl := r.declOf(g)
		if decl == nil || decl.Body == nil {
			return
		}
		sig := g.Type().(*types.Signature)
		if sig.TypeParams().Len() > 0 || sig.RecvTypeParams().Len() > 0 || sig.Variadic() {
			return
		}
		if recv := sig.Recv(); recv != nil {
			n.params = append(n.params, recv)
		}
		for v := range sig.Params().Variables() {
			n.params = append(n.params, v)
		}
		n.out = make([]bool, len(n.params))
		assigned, flows := scanPointers(p.info, decl)
		n.flows = flows
		for i, v := range n.params {
			b, isBuffer := bufferTypeOf(v.Type())
			if isBuffer && b.pointer || isPointerType(v.Type()) && assigned[v] {
				n.out[i], n.any = true, true
			}
		}
		for _, f := range flows {
			add(f.to)
		}
	}
	add(fo)
	at := func(g *types.Func, i int) bool {
		w, ok := r.writes[g]
		if !ok {
			if n := found[g]; n != nil {
				w = n.out
			}
		}
		return i < len(w) && w[i]
	}
	for changed := true; changed; {
		changed = false
		for _, n := range found {
			for _, f := range n.flows {
				i := slices.Index(n.params, f.v)
				if i >= 0 && !n.out[i] && isPointerType(f.v.Type()) && at(f.to, f.at) {
					n.out[i], n.any, changed = true, true, true
				}
			}
		}
	}
	for g, n := range found {
		if !n.any {
			n.out = nil
		}
		r.writes[g] = n.out
	}
	return r.writes[fo]
}

// declOf is the declaration of fo, a function or a method of the module.
func (r *Reader) declOf(fo *types.Func) (*pkgData, *ast.FuncDecl) {
	if fo.Pkg() == nil || !r.InModule(fo.Pkg().Path()) || fo.Origin() != fo {
		return nil, nil
	}
	p := r.pkg(fo.Pkg().Path())
	if p.err != nil {
		return nil, nil
	}
	name := fo.Name()
	if recv := fo.Type().(*types.Signature).Recv(); recv != nil {
		rt := recv.Type()
		if ptr, ok := rt.(*types.Pointer); ok {
			rt = ptr.Elem()
		}
		named, ok := types.Unalias(rt).(*types.Named)
		if !ok {
			return nil, nil
		}
		name = named.Obj().Name() + "." + name
	}
	decl := p.decls[name]
	if decl == nil || p.info.Defs[decl.Name] != fo {
		return nil, nil
	}
	return p, decl
}

// inoutParam notes that the function writes through v, the parameter it read
// last, which is then what the pointer points at.
func (t *fn) inoutParam(v *types.Var) {
	i := len(t.f.Params) - 1
	p := &t.f.Params[i]
	if p.Type.Kind != PointerKind {
		t.reject(v.Pos(), "writing through a %s is not read", p.Type.Go)
	}
	el := *p.Type.Elem
	switch el.Kind {
	case Struct, Int, UInt, Bool:
	case String:
		if el.Bytes {
			t.reject(v.Pos(), "writing through a pointer to a slice of bytes is not read")
		}
	default:
		t.reject(v.Pos(), "writing through a %s is not read: only through a pointer to a struct, an integer, a bool, a string or a buffer", p.Type.Go)
	}
	if HoldsModel(el) {
		t.reject(v.Pos(), "writing through a pointer to a struct that holds an interface that has a model is not read")
	}
	p.Type = el
	if t.through == nil {
		t.through = map[*types.Var]bool{}
	}
	t.through[v] = true
	t.f.InOut = append(t.f.InOut, i)
}

// bufferParam reads a parameter that is a pointer to a buffer, as the string
// written to it, which the function takes and gives back.
func (t *fn) bufferParam(v *types.Var) {
	b, _ := bufferTypeOf(v.Type())
	i := len(t.f.Params)
	// inout# is no Go name.
	name := fmt.Sprintf("inout#%d", i)
	if v.Name() != "" && v.Name() != "_" {
		name = t.name(v)
	}
	ty := stringType
	ty.Go = types.TypeString(v.Type(), func(p *types.Package) string { return p.Name() })
	t.f.Params = append(t.f.Params, Param{Name: name, Type: ty})
	t.f.InOut = append(t.f.InOut, i)
	t.addBuffer(v, b)
}

func (t *fn) addBuffer(v *types.Var, b bufferType) {
	if t.buffers == nil {
		t.buffers = map[*types.Var]bufferType{}
		t.bufMakes = map[*types.Var]bool{}
	}
	t.buffers[v] = b
}

// findThrough finds the pointer variables the function declares and writes
// through, or hands to what does, and refuses a use of one, or of a parameter
// that is written through, that is not one of those read.
func (t *fn) findThrough(decl *ast.FuncDecl) {
	assigned, flows := scanPointers(t.p.info, decl)
	owned := map[*types.Var]bool{}
	note := func(v *types.Var) {
		if _, isBuffer := t.buffers[v]; isBuffer || !t.local(v) || !isPointerType(v.Type()) || t.through[v] {
			return
		}
		if t.writes && v == t.recv {
			return
		}
		owned[v] = true
	}
	for v := range assigned {
		note(v)
	}
	for _, f := range flows {
		if w := t.r.written(f.to); f.at < len(w) && w[f.at] {
			note(f.v)
		}
	}
	// In the order declared, so that the first reason is the same each time.
	for _, v := range slices.SortedFunc(maps.Keys(owned), func(a, b *types.Var) int { return int(a.Pos()) - int(b.Pos()) }) {
		t.ownPointer(decl, v)
		if t.through == nil {
			t.through = map[*types.Var]bool{}
		}
		t.through[v] = true
	}
	if len(t.through) == 0 {
		return
	}
	t.newForm()
	var stack []ast.Node
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if v, ok := t.p.info.Uses[id].(*types.Var); ok && t.through[v] {
			t.pointerUse(id, v, owned[v], stack)
		}
		return true
	})
}

// pointerUse refuses a use of the pointer v, at the top of stack, that is not
// one of those read.
func (t *fn) pointerUse(id *ast.Ident, v *types.Var, owned bool, stack []ast.Node) {
	up := around(stack)
	if len(up) > 0 {
		switch p := up[0].(type) {
		case *ast.StarExpr:
			return
		case *ast.SelectorExpr:
			if sel, ok := t.p.info.Selections[p]; ok {
				if sel.Kind() == types.FieldVal {
					return
				}
				if len(up) > 1 {
					if call, ok := up[1].(*ast.CallExpr); ok && ast.Unparen(call.Fun) == p {
						return
					}
				}
			}
		case *ast.CallExpr:
			if fo, _ := staticCallee(t.p.info, p); fo != nil && fo.Pkg() != nil && t.r.InModule(fo.Pkg().Path()) && ast.Unparen(p.Fun) != id {
				return
			}
		case *ast.ReturnStmt:
			if owned {
				return
			}
			t.reject(id.Pos(), "%s is written through and returned, which is not read: %s", id.Name, pointerIs)
		}
	}
	t.reject(id.Pos(), "%s is written through, and here it is used otherwise: %s", v.Name(), pointerIs)
}

// ownPointer refuses the pointer variable v, which is written through, where
// it is not declared as a pointer nothing else holds.
func (t *fn) ownPointer(decl *ast.FuncDecl, v *types.Var) {
	var from ast.Expr
	var at ast.Node
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE && len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				if id, ok := n.Lhs[0].(*ast.Ident); ok && t.p.info.Defs[id] == v {
					from, at = n.Rhs[0], n
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == 1 && len(n.Values) == 1 && t.p.info.Defs[n.Names[0]] == v {
				from, at = n.Values[0], n
			}
		}
		return true
	})
	if from != nil {
		switch x := ast.Unparen(from).(type) {
		case *ast.CallExpr:
			if t.isBuiltin(x, "new") && len(x.Args) == 1 {
				return
			}
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				break
			}
			if _, lit := ast.Unparen(x.X).(*ast.CompositeLit); lit {
				return
			}
			if w := t.usedVar(x.X); w != nil {
				t.deadAfter(decl, v, w, at)
				return
			}
		}
	}
	t.reject(v.Pos(), "%s is written through, and is not a pointer of the function's own: %s", v.Name(), handedIs)
}

// standIn is the pointer p that stands for a variable from the position from.
type standIn struct {
	p    *types.Var
	from token.Pos
}

// deadAfter refuses p := &v, at at, where v may be used after it: p and v
// would then be two names for what p writes. What is read writes what p points
// at under p's name alone, so from there on that name is where v is too: an
// invariant that names v reads it (see visible).
func (t *fn) deadAfter(decl *ast.FuncDecl, p, v *types.Var, at ast.Node) {
	named := slices.ContainsFunc(t.named, func(n *Var) bool { return n.Name == t.names[v] })
	// Declared in the same block, v is not come back to but by being
	// declared again.
	if !t.local(v) || v.Parent() != p.Parent() || named || isPointerType(v.Type()) {
		t.reject(at.Pos(), "%s := &%s is read only of a variable declared in the same block that is not used after: %s would share it", p.Name(), v.Name(), p.Name())
	}
	if t.stoodIn == nil {
		t.stoodIn = map[*types.Var]standIn{}
	}
	t.stoodIn[v] = standIn{p: p, from: at.End()}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && t.p.info.Uses[id] == v && id.Pos() >= at.End() {
			t.reject(id.Pos(), "%s is used after its address is taken, for %s, which writes through it: the two would share it", v.Name(), p.Name())
		}
		return true
	})
}

// ownValue reads e, what a pointer of the function's own is declared as, as
// what it points at.
func (t *fn) ownValue(e ast.Expr) Expr {
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if lit, ok := ast.Unparen(u.X).(*ast.CompositeLit); ok {
			return t.composite(lit, *t.typeOf(u).Elem)
		}
		return t.expr(u.X)
	}
	x := t.expr(e)
	ref, ok := x.(*Ref)
	if !ok {
		t.reject(e.Pos(), "this pointer is not read: %s", handedIs)
	}
	return ref.X
}

// ownDef reads the declaration of id as e where it declares a pointer of the
// function's own that is written through.
func (t *fn) ownDef(id *ast.Ident, e ast.Expr, at Pos) ([]Stmt, bool) {
	v, ok := t.p.info.Defs[id].(*types.Var)
	if !ok || !t.through[v] {
		return nil, false
	}
	val := t.ownValue(e)
	return []Stmt{&Assign{Targets: []string{t.target(id)}, Values: []Expr{val}, At: at}}, true
}

// outCall is e where it calls a function that writes through a pointer.
func (t *fn) outCall(e ast.Expr) (*ast.CallExpr, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	fo, _ := staticCallee(t.p.info, call)
	if fo == nil || t.r.written(fo) == nil {
		return nil, false
	}
	return call, true
}

// convertedOutCall is e where it calls a function that writes through a
// pointer, alone or as the only operand of conversions, which wrap applies to
// what the call gives. converted is set where there is one.
func (t *fn) convertedOutCall(e ast.Expr) (call *ast.CallExpr, wrap func(Expr) Expr, converted, ok bool) {
	var convs []*ast.CallExpr
	for {
		c, isCall := ast.Unparen(e).(*ast.CallExpr)
		if !isCall {
			return nil, nil, false, false
		}
		if tv, known := t.p.info.Types[ast.Unparen(c.Fun)]; !known || !tv.IsType() || len(c.Args) != 1 {
			break
		}
		convs = append(convs, c)
		e = c.Args[0]
	}
	call, ok = t.outCall(e)
	wrap = func(x Expr) Expr {
		for _, c := range slices.Backward(convs) {
			x = t.conversion(c, x)
		}
		return x
	}
	return call, wrap, len(convs) > 0, ok
}

// outRoots are the variables that call hands to parameters written through.
func (t *fn) outRoots(call *ast.CallExpr) (roots []*types.Var) {
	fo, recv := staticCallee(t.p.info, call)
	if fo == nil {
		return nil
	}
	w := t.r.written(fo)
	add := func(at int, e ast.Expr) {
		if at < len(w) && w[at] {
			if v := t.usedVar(baseOf(e)); v != nil {
				roots = append(roots, v)
			}
		}
	}
	off := 0
	if recv != nil {
		off = 1
		add(0, recv)
	}
	for i, a := range call.Args {
		add(i+off, a)
	}
	return roots
}

// handedOut reads e, handed to a parameter that is written through, or the
// receiver of a method that writes: what it points at, and the variable that
// the call writes.
func (t *fn) handedOut(e ast.Expr, receiver bool) (Expr, *types.Var) {
	x := ast.Unparen(e)
	var v *types.Var
	switch y := x.(type) {
	case *ast.UnaryExpr:
		if y.Op == token.AND {
			if v = t.usedVar(y.X); v != nil && (t.through[v] || isPointerType(v.Type())) {
				v = nil
			}
		}
	case *ast.StarExpr:
		// (*p).M(), of a method of p.
		if receiver {
			if w := t.usedVar(y.X); w != nil && t.through[w] {
				v = w
			}
		}
	case *ast.Ident:
		w, _ := t.p.info.Uses[y].(*types.Var)
		if w == nil {
			break
		}
		b, isBuffer := t.buffers[w]
		switch {
		case t.through[w], isBuffer && b.pointer:
			v = w
		case receiver && !isPointerType(w.Type()):
			// x.M() of a variable x takes its address.
			v = w
		}
	}
	if v == nil || !t.local(v) || t.writes && v == t.recv {
		t.reject(e.Pos(), "a call that writes through this is not read: %s", handedIs)
	}
	at := t.pos(e.Pos())
	if _, isBuffer := t.buffers[v]; isBuffer {
		return t.bufferRead(v, at), v
	}
	if _, ok := t.ifaces[v]; ok || t.ctx == v {
		t.reject(e.Pos(), "a call that writes through this is not read: %s", handedIs)
	}
	ty := t.convert(e.Pos(), v.Type())
	if ty.Kind == PointerKind {
		ty = *ty.Elem
	}
	return &Var{Name: t.name(v), T: ty, At: at}, v
}

// mentions reports whether e names one of vars.
func (t *fn) mentions(e ast.Expr, vars []*types.Var) *types.Var {
	var found *types.Var
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := t.p.info.Uses[id].(*types.Var); ok && slices.Contains(vars, v) {
				found = v
			}
		}
		return found == nil
	})
	return found
}

// checkAliases refuses a call that hands one variable to two parameters that
// write it, or that hands another parameter what could point at one of them.
func (t *fn) checkAliases(call *ast.CallExpr, outs []*types.Var, others []ast.Expr, of []Type) {
	for i, v := range outs {
		if slices.Contains(outs[:i], v) {
			t.reject(call.Pos(), "%s is handed twice to be written, which is not read: the two parameters would share it", v.Name())
		}
	}
	for i, e := range others {
		if v := t.mentions(e, outs); v != nil && (holdsPointer(of[i]) || of[i].Kind == InterfaceKind) {
			t.reject(e.Pos(), "%s is written by this call, and is named here too where a pointer to it could be, which is not read", v.Name())
		}
	}
}

// lower reads call, of a function that writes through a pointer, as an
// assignment to the variables it writes and to a variable of its own for each
// result of Go's that keep says is kept. results are those variables.
func (t *fn) lower(call *ast.CallExpr, keep []bool) (stmt Stmt, results []Expr) {
	t.lowering = call
	x := t.expr(call)
	t.lowering = nil
	c, ok := x.(*Call)
	if !ok {
		t.reject(call.Pos(), "this call is not read")
	}
	outs := t.outs
	t.newForm()
	targets := make([]string, 0, len(c.Results))
	for _, v := range outs {
		targets = append(targets, t.assigned(call.Pos(), v.Name(), v, t.name(v)))
	}
	goResults := c.Results[len(outs):]
	results = make([]Expr, len(goResults))
	for i, ty := range goResults {
		if i >= len(keep) || !keep[i] {
			targets = append(targets, "_")
			continue
		}
		t.temps++
		// call is followed by #, which no Go name has.
		name := fmt.Sprintf("call#%d", t.temps)
		targets = append(targets, name)
		results[i] = &Var{Name: name, T: ty, At: c.At}
	}
	return &Assign{Targets: targets, Values: []Expr{c}, At: c.At}, results
}

// goResults is how many results Go declares for what call names.
func (t *fn) goResults(call *ast.CallExpr) int {
	fo, _ := staticCallee(t.p.info, call)
	return fo.Type().(*types.Signature).Results().Len()
}

// outAssign reads an assignment of the results of a call that writes through
// a pointer to lhs.
// wrap converts what the call gives, where converted is set.
func (t *fn) outAssign(lhs []ast.Expr, call *ast.CallExpr, wrap func(Expr) Expr, converted bool, at Pos) []Stmt {
	if converted {
		// The call is then the only thing the statement evaluates.
		if _, ok := ast.Unparen(lhs[0]).(*ast.Ident); !ok || len(lhs) != 1 {
			t.reject(call.Pos(), "a conversion of what a call that writes through a pointer gives is read only where it is assigned to a variable, or returned")
		}
	}
	if len(lhs) != t.goResults(call) {
		t.reject(call.Pos(), "this assignment is not read")
	}
	keep := make([]bool, len(lhs))
	for i, l := range lhs {
		keep[i] = !blank(l)
		if keep[i] && t.writesThrough(l) {
			if len(lhs) != 1 {
				t.reject(l.Pos(), "an assignment of several values that writes through a pointer is not read")
			}
			continue
		}
		if _, ok := ast.Unparen(l).(*ast.Ident); !ok {
			t.reject(l.Pos(), "the result of a call that writes through a pointer is read only when it is assigned to a variable, or to a field through a pointer")
		}
	}
	stmt, results := t.lower(call, keep)
	out := []Stmt{stmt}
	for i, l := range lhs {
		if !keep[i] {
			continue
		}
		val := wrap(results[i])
		if ty, ok := t.typeOfTarget(l); ok && (ty.Kind == Error) != (val.Type().Kind == Error) {
			t.reject(l.Pos(), "an assignment of a %s to a %s is not read", val.Type().Go, ty.Go)
		}
		if t.writesThrough(l) {
			if ty := t.typeOf(l); (ty.Kind == Error) != (val.Type().Kind == Error) {
				t.reject(l.Pos(), "an assignment of a %s to a %s is not read", val.Type().Go, ty.Go)
			}
			out = append(out, t.writeThrough(l, val, at))
			continue
		}
		out = append(out, &Assign{Targets: []string{t.target(l)}, Values: []Expr{val}, At: at})
	}
	return out
}

// outValues are what a return gives before the results of Go's: what each
// parameter written through points at now.
func (t *fn) outValues(at Pos) []Expr {
	out := make([]Expr, len(t.f.InOut))
	for i, p := range t.f.InOut {
		out[i] = &Var{Name: t.f.Params[p].Name, T: t.f.Params[p].Type, At: at}
	}
	return out
}

// outNames names the pointers f writes through, for a message.
func outNames(f *Func) string {
	names := make([]string, len(f.InOut))
	for i, p := range f.InOut {
		names[i], _, _ = strings.Cut(f.Params[p].Name, "#")
		if strings.HasPrefix(f.Params[p].Name, "inout#") {
			names[i] = "_"
		}
	}
	return strings.Join(names, " and ")
}

package goreader

import (
	"go/ast"
	"go/token"
	"go/types"
	"math/big"
	"slices"
)

// A local variable that is a pointer to a string, an integer, a bool or a
// struct, and is only ever nil or &x of a local variable x of the function, is
// read as which of them it points at. *p is then what that variable holds now,
// not what it held when its address was taken.
//
// In what is read, p is a pointer to a copy of x, and p#which the number of the
// x it points at, 0 for nil. The copy is made again wherever x is assigned
// while p points at it (see syncPointers), so *p, p.F and p == nil are read as
// those of any pointer. That is what Go gives because nothing else is done with
// p: it is not written through, copied, handed on, returned, captured or
// compared with a pointer, and neither p nor x is declared in a loop, where
// each iteration has a variable of its own.

// localPtr is such a pointer, and the variables whose address it is given.
type localPtr struct {
	targets []*types.Var
}

const localPtrIs = "a local pointer is read only where it is only ever nil or &x of a local variable, and is only compared with nil and read, as *p and p.F"

// findLocalPointers finds the pointer variables that are read so, and refuses
// one that is given the address of a variable and is used otherwise.
func (t *fn) findLocalPointers(decl *ast.FuncDecl) {
	info := t.p.info
	variable := func(e ast.Expr) *types.Var {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok {
			return nil
		}
		v, _ := info.ObjectOf(id).(*types.Var)
		return v
	}
	addressed := func(e ast.Expr) *types.Var {
		u, ok := ast.Unparen(e).(*ast.UnaryExpr)
		if !ok || u.Op != token.AND {
			return nil
		}
		return variable(u.X)
	}
	var found []*types.Var
	note := func(p *types.Var, value ast.Expr) {
		if p == nil || value == nil || addressed(value) == nil || !t.local(p) || !isPointerType(p.Type()) || t.through[p] {
			return
		}
		if _, isBuffer := t.buffers[p]; isBuffer {
			return
		}
		if !slices.Contains(found, p) {
			found = append(found, p)
		}
	}
	// loops are the loops, a variable declared in which is one of each
	// iteration.
	var loops []ast.Node
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			loops = append(loops, n)
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					note(variable(l), n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i, id := range n.Names {
					note(variable(id), n.Values[i])
				}
			}
		}
		return true
	})
	if len(found) == 0 {
		return
	}
	// outside refuses v, p itself or a variable it points at, declared in
	// a loop, or not in the body or as a parameter.
	outside := func(v *types.Var) {
		if slices.ContainsFunc(loops, func(l ast.Node) bool { return l.Pos() <= v.Pos() && v.Pos() < l.End() }) {
			t.reject(v.Pos(), "%s is declared in a loop, where each iteration has a variable of its own: %s", v.Name(), localPtrIs)
		}
	}
	sig := info.Defs[decl.Name].(*types.Func).Signature()
	params := slices.Collect(sig.Params().Variables())
	if r := sig.Recv(); r != nil {
		params = append(params, r)
	}
	results := slices.Collect(sig.Results().Variables())
	t.localPtrs = map[*types.Var]*localPtr{}
	for _, p := range found {
		if slices.Contains(params, p) || slices.Contains(results, p) {
			t.reject(p.Pos(), "%s is a parameter or a result: %s", p.Name(), localPtrIs)
		}
		outside(p)
		if ty := t.convert(p.Pos(), p.Type()); ty.Kind != PointerKind || ty.Elem.Bytes || HoldsModel(*ty.Elem) {
			t.reject(p.Pos(), "a %s is not read: %s", ty.Go, localPtrIs)
		}
		t.localPtrs[p] = &localPtr{}
	}
	// target notes that p is given the address of x.
	target := func(p, x *types.Var) {
		_, isBuffer := t.buffers[x]
		_, isIface := t.ifaces[x]
		if !t.local(x) || isBuffer || isIface || t.through[x] || isPointerType(x.Type()) || slices.Contains(results, x) || t.writes && x == t.recv {
			t.reject(x.Pos(), "&%s is not read here: %s", x.Name(), localPtrIs)
		}
		outside(x)
		if !slices.Contains(t.localPtrs[p].targets, x) {
			t.localPtrs[p].targets = append(t.localPtrs[p].targets, x)
		}
	}
	// Every use of each is one of those read.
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
		p, _ := info.ObjectOf(id).(*types.Var)
		if p == nil || t.localPtrs[p] == nil {
			return true
		}
		// up are what id is in, the nearest first, without the parentheses.
		var up []ast.Node
		for _, n := range slices.Backward(stack[:len(stack)-1]) {
			if _, paren := n.(*ast.ParenExpr); !paren {
				up = append(up, n)
			}
		}
		given := func(value ast.Expr) {
			switch x := addressed(value); {
			case x != nil:
				target(p, x)
			case !isNil(info, value):
				t.reject(value.Pos(), "%s is given what is neither nil nor &x of a variable: %s", p.Name(), localPtrIs)
			}
		}
		if len(up) > 0 {
			switch s := up[0].(type) {
			case *ast.ValueSpec:
				if i := slices.Index(s.Names, id); i >= 0 {
					if len(s.Names) != 1 || len(s.Values) > 1 {
						t.reject(id.Pos(), "%s is declared with other variables: %s", p.Name(), localPtrIs)
					}
					if len(s.Values) == 1 {
						given(s.Values[0])
					}
					return true
				}
			case *ast.AssignStmt:
				if slices.Contains(s.Lhs, ast.Expr(id)) {
					if len(s.Lhs) != 1 || len(s.Rhs) != 1 || s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
						t.reject(id.Pos(), "%s is assigned with other variables: %s", p.Name(), localPtrIs)
					}
					given(s.Rhs[0])
					return true
				}
			case *ast.BinaryExpr:
				other := s.X
				if s.X == ast.Expr(id) {
					other = s.Y
				}
				if (s.Op == token.EQL || s.Op == token.NEQ) && isNil(info, other) {
					return true
				}
			}
		}
		if !t.readsThrough(id, up) {
			t.reject(id.Pos(), "%s is a pointer to a variable, and here it is used otherwise: %s", p.Name(), localPtrIs)
		}
		return true
	})
	// A pointer that is written through and is &x would give x a second
	// name by which it changes.
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		check := func(to *types.Var, value ast.Expr) {
			x := addressed(value)
			if x == nil || to == nil || !t.through[to] {
				return
			}
			for _, p := range t.localPtrs {
				if slices.Contains(p.targets, x) {
					t.reject(value.Pos(), "%s is pointed at by a local pointer, and written through %s: %s", x.Name(), to.Name(), localPtrIs)
				}
			}
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					check(variable(l), n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i, id := range n.Names {
					check(variable(id), n.Values[i])
				}
			}
		}
		return true
	})
	t.newForm()
}

// readsThrough reports whether the pointer id, in up, is only read through:
// *p or a field, and what is under it, which nothing assigns, takes the
// address of or calls a method on.
func (t *fn) readsThrough(id *ast.Ident, up []ast.Node) bool {
	var node ast.Expr = id
	read := false
	for _, n := range up {
		// around leaves the parentheses out, so node is compared without
		// them.
		is := func(e ast.Expr) bool { return e != nil && ast.Unparen(e) == node }
		switch p := n.(type) {
		case *ast.StarExpr:
			read = true
		case *ast.SelectorExpr:
			if sel, ok := t.p.info.Selections[p]; !ok || sel.Kind() != types.FieldVal {
				return false
			}
			read = true
		case *ast.IndexExpr:
			if !is(p.X) {
				return read
			}
		case *ast.SliceExpr:
			if !is(p.X) {
				return read
			}
		case *ast.UnaryExpr:
			return read && p.Op != token.AND
		case *ast.AssignStmt:
			return read && !slices.ContainsFunc(p.Lhs, is)
		case *ast.IncDecStmt:
			return false
		case *ast.RangeStmt:
			return read && !is(p.Key) && !is(p.Value)
		default:
			return read
		}
		node = n.(ast.Expr)
	}
	return read
}

// pointerGiven reads p = &x or p = nil, at at, of a local pointer id.
func (t *fn) pointerGiven(id *ast.Ident, value ast.Expr, at Pos) ([]Stmt, bool) {
	p, _ := t.p.info.ObjectOf(id).(*types.Var)
	lp := t.localPtrs[p]
	if lp == nil {
		return nil, false
	}
	which := 0
	ty := t.convert(id.Pos(), p.Type())
	var v Expr = &Nil{T: ty, At: at}
	if value != nil && !isNil(t.p.info, value) {
		x := ast.Unparen(value).(*ast.UnaryExpr).X
		w := t.usedVar(x)
		which = slices.Index(lp.targets, w) + 1
		v = &Ref{X: t.expr(x), T: ty, At: at}
	}
	name := t.target(id)
	return []Stmt{&Assign{
		Targets: []string{whichName(name), name},
		Values:  []Expr{&Lit{Int: big.NewInt(int64(which)), T: t.whichType(), At: at}, v},
		At:      at,
	}}, true
}

// whichName is the name of the number of what the local pointer name points
// at: # is in no Go name.
func whichName(name string) string { return name + "#which" }

func (t *fn) whichType() Type { return t.convert(t.decl.Pos(), types.Typ[types.Int]) }

// readsLocalPointer reports whether e names a local pointer, whose value
// changes where what it points at is assigned.
func (t *fn) readsLocalPointer(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := t.p.info.Uses[id].(*types.Var); ok && t.localPtrs[v] != nil {
				found = true
			}
		}
		return !found
	})
	return found
}

// syncPointers makes the copy each local pointer holds again wherever what it
// points at is assigned, has each loop that does carry it, and starts each as
// nil, in front of the body.
func (t *fn) syncPointers(body []Stmt) []Stmt {
	if len(t.localPtrs) == 0 {
		return body
	}
	ptrs := make([]*types.Var, 0, len(t.localPtrs))
	for p := range t.localPtrs {
		ptrs = append(ptrs, p)
	}
	// In the order declared, so that the same Go is read the same way.
	slices.SortFunc(ptrs, func(a, b *types.Var) int { return int(a.Pos()) - int(b.Pos()) })
	at := t.f.At
	type point struct {
		p     string
		which int
		ty    Type
		x     *Var
	}
	// points are what a pointer may point at, by the name of the variable.
	points := map[string][]point{}
	var start []Stmt
	var carried []string
	for _, p := range ptrs {
		name, ty := t.name(p), t.convert(p.Pos(), p.Type())
		start = append(start, &Assign{
			Targets: []string{whichName(name), name},
			Values:  []Expr{&Lit{Int: new(big.Int), T: t.whichType(), At: at}, &Nil{T: ty, At: at}},
			At:      at,
		})
		carried = append(carried, whichName(name), name)
		for i, x := range t.localPtrs[p].targets {
			points[t.name(x)] = append(points[t.name(x)], point{p: name, which: i + 1, ty: ty, x: &Var{Name: t.name(x), T: *ty.Elem, At: at}})
		}
	}
	intT := t.whichType()
	// walk rewrites list, and notes in assigned which of carried it assigns.
	var walk func(list []Stmt, assigned map[string]bool) []Stmt
	// loop rewrites the body of a loop that carries accs, and answers them
	// with the pointers it assigns.
	loop := func(body []Stmt, accs []string, assigned map[string]bool) ([]Stmt, []string) {
		inner := map[string]bool{}
		body = walk(body, inner)
		for _, n := range carried {
			if !inner[n] {
				continue
			}
			assigned[n] = true
			if !slices.Contains(accs, n) {
				accs = append(accs[:len(accs):len(accs)], n)
			}
		}
		return body, accs
	}
	walk = func(list []Stmt, assigned map[string]bool) []Stmt {
		out := make([]Stmt, 0, len(list))
		for _, s := range list {
			out = append(out, s)
			switch s := s.(type) {
			case *Assign:
				for _, n := range s.Targets {
					if slices.Contains(carried, n) {
						assigned[n] = true
					}
					for _, q := range points[n] {
						assigned[q.p] = true
						which := &Var{Name: whichName(q.p), T: intT, At: s.At}
						out = append(out, &If{
							Cond: &Binary{Op: "==", X: which, Y: &Lit{Int: big.NewInt(int64(q.which)), T: intT, At: s.At}, T: boolType, At: s.At},
							Then: []Stmt{&Assign{Targets: []string{q.p}, Values: []Expr{&Ref{X: q.x, T: q.ty, At: s.At}}, At: s.At}},
							At:   s.At,
						})
					}
				}
			case *If:
				s.Then = walk(s.Then, assigned)
				s.Else = walk(s.Else, assigned)
			case *For:
				s.Body, s.Accs = loop(s.Body, s.Accs, assigned)
			case *While:
				s.Body, s.Accs = loop(s.Body, s.Accs, assigned)
			}
		}
		return out
	}
	return append(start, walk(body, map[string]bool{})...)
}

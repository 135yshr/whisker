package verify

import (
	"iter"
	"maps"
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/types"
)

// Makes lists the structs with requires clauses that the code under root, a
// statement of prog, makes a value of or may make one of, by name and in the
// order met: a constructor called or named as a value, or a record update,
// written there or in what a top-level binding that code names holds to be
// applied later, the functions that gave the binding what it holds among it. A
// top-level function that root names itself is not gone into: it is asked
// about on its own. Where the program hands Go a function, what Go hands back
// that may be one may make any of them.
func Makes(prog *ast.Program, info *checker.TypeInfo, root ast.Node) []string {
	w := &makeWalk{prog: prog, info: info, bound: map[string][]ast.Expr{}, funcs: map[string]*ast.FuncStmt{}, seen: map[string]bool{}}
	for _, stmt := range prog.Stmts {
		switch s := stmt.(type) {
		case *ast.FetchStmt:
			w.usesGo = w.usesGo || s.Go
		case *ast.FuncStmt:
			w.funcs[s.Name] = s
		case *ast.VarStmt:
			w.bind(checker.BindingPart{Name: s.Name, Value: s.Value, Type: info.ExprTypes[s.Value]})
		case *ast.DestructStmt:
			for _, part := range checker.DestructParts(info, s) {
				w.bind(part)
			}
		}
	}
	w.walk(root, nil, false)
	return w.out
}

// makeWalk is one answer of Makes being put together.
type makeWalk struct {
	prog *ast.Program
	info *checker.TypeInfo
	// bound is what each top-level binding that may hold a function is bound
	// to, funcs the top-level functions, and seen what has been gone into.
	bound map[string][]ast.Expr
	funcs map[string]*ast.FuncStmt
	seen  map[string]bool
	// usesGo is that the program imports Go, and lent that it hands Go a
	// function, once asked.
	usesGo bool
	lent   *bool
	out    []string
}

// bind notes a top-level binding. A value that can hold no function was made
// where it is bound, and naming it later makes nothing.
func (w *makeWalk) bind(part checker.BindingPart) {
	if mayHoldFunction(w.info, part.Type, map[string]bool{}) {
		w.bound[part.Name] = append(w.bound[part.Name], part.Value)
	}
}

func (w *makeWalk) add(name string) {
	if w.info.ClauseTypes[name] && !contains(w.out, name) {
		w.out = append(w.out, name)
	}
}

func (w *makeWalk) addAll() {
	for _, name := range slices.Sorted(maps.Keys(w.info.ClauseTypes)) {
		w.add(name)
	}
}

// walk adds what root makes. own are the names that are the fields of a type
// there, and so are no top-level binding. behind is that root is what a
// binding was given, so a function named there may have given it a function.
func (w *makeWalk) walk(root ast.Node, own []string, behind bool) {
	if s, ok := root.(*ast.StructStmt); ok {
		for _, f := range s.Fields {
			own = append(own, f.Name)
		}
	}
	local := localIdents(root)
	// called is a name standing where a constructor is called.
	called := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && !w.info.TakenByBinding[id] && !w.info.FuncRefs[id] {
			w.add(id.Name)
		}
	}
	for n := range withContracts(root) {
		if w.usesGo && w.handedBack(n) && w.lends() {
			w.addAll()
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			called(n.Fn)
		case *ast.PipeExpr:
			called(n.Right)
		case *ast.Ident:
			st, ok := w.info.StructTypes[n.Name]
			if w.info.CtorRefs[n] || ok && len(st.Fields) == 0 && !w.info.FuncRefs[n] && !w.info.TakenByBinding[n] {
				w.add(n.Name)
			}
			if local[n] || slices.Contains(own, n.Name) {
				continue
			}
			if fn, ok := w.funcs[n.Name]; ok {
				if behind && !w.seen["fn "+n.Name] && w.givesFunction(fn) {
					w.seen["fn "+n.Name] = true
					w.walk(fn, nil, true)
				}
				continue
			}
			if values, ok := w.bound[n.Name]; ok && !w.info.FuncRefs[n] && !w.seen[n.Name] {
				w.seen[n.Name] = true
				for _, v := range values {
					w.walk(v, nil, true)
				}
			}
		case *ast.UpdateExpr:
			switch ty := types.Unwrap(w.info.ExprTypes[n.Base]).(type) {
			case types.StructType:
				w.add(ty.Name)
			case nil, types.AnyType:
				// An update of a value of no known type may be of any.
				w.addAll()
			}
		}
	}
}

// givesFunction reports whether what fn returns may be, or hold, a function.
// One that does not is asked about on its own, wherever it is named.
func (w *makeWalk) givesFunction(fn *ast.FuncStmt) bool {
	ft, ok := types.Unwrap(w.info.FuncTypes[fn.Name]).(types.FuncType)
	return !ok || mayHoldFunction(w.info, ft.Return, map[string]bool{})
}

// foreign reports whether m reaches into Go: a member of anything but a struct
// of the program.
func (w *makeWalk) foreign(m *ast.MemberExpr) bool {
	_, isStruct := types.Unwrap(w.info.ExprTypes[m.Object]).(types.StructType)
	return !isStruct
}

// foreignCall reads n as a call of something of Go's, with what it is given.
func (w *makeWalk) foreignCall(n ast.Node) (args []ast.Expr, ok bool) {
	member := func(e ast.Expr) bool {
		m, ok := e.(*ast.MemberExpr)
		return ok && w.foreign(m)
	}
	switch n := n.(type) {
	case *ast.CallExpr:
		return n.Args, member(n.Fn)
	case *ast.PipeExpr:
		if c, isCall := n.Right.(*ast.CallExpr); isCall {
			return append([]ast.Expr{n.Left}, c.Args...), member(c.Fn)
		}
		return []ast.Expr{n.Left}, member(n.Right)
	}
	return nil, false
}

// handedBack reports whether n is something of Go's that may be, or give, a
// function.
func (w *makeWalk) handedBack(n ast.Node) bool {
	e, ok := n.(ast.Expr)
	if !ok {
		return false
	}
	if _, isCall := w.foreignCall(n); !isCall {
		if m, isMember := n.(*ast.MemberExpr); !isMember || !w.foreign(m) {
			return false
		}
	}
	t := w.info.ExprTypes[e]
	// A Go function or method named is a function itself: what matters is what
	// it gives.
	if ft, isFunc := types.Unwrap(t).(types.FuncType); isFunc {
		t = ft.Return
	}
	return holdsCallable(w.info, t, map[string]bool{})
}

// lends reports whether the program may hand Go a function: an argument of a
// call into Go is one, or may hold one.
func (w *makeWalk) lends() bool {
	if w.lent == nil {
		lent := false
		for _, stmt := range w.prog.Stmts {
			for n := range withContracts(stmt) {
				args, ok := w.foreignCall(n)
				lent = lent || ok && slices.ContainsFunc(args, func(a ast.Expr) bool {
					return holdsCallable(w.info, w.info.ExprTypes[a], map[string]bool{})
				})
			}
		}
		w.lent = &lent
	}
	return *w.lent
}

// holdsCallable is mayHoldFunction for what crosses into Go. A value of a Go
// type is opaque, and reaching into one is a use of Go of its own.
func holdsCallable(info *checker.TypeInfo, t types.Type, seen map[string]bool) bool {
	in := func(t types.Type) bool { return holdsCallable(info, t, seen) }
	inFields := func(fields []types.StructFieldType) bool {
		return slices.ContainsFunc(fields, func(f types.StructFieldType) bool { return in(f.Type) })
	}
	switch t := types.Unwrap(t).(type) {
	case nil, types.AnyType, types.FuncType, types.TypeVar:
		return true
	case types.ListType:
		return in(t.Elem)
	case types.MapType:
		return in(t.Val)
	case types.TupleType:
		return slices.ContainsFunc(t.Elems, in)
	case types.NewType:
		return in(t.Underlying)
	case types.SumType:
		if seen[t.Name] {
			return false
		}
		seen[t.Name] = true
		defer delete(seen, t.Name)
		if len(t.Params) > 0 {
			return len(t.Args) == 0 || slices.ContainsFunc(t.Args, in)
		}
		return slices.ContainsFunc(t.Variants, func(v types.VariantType) bool { return inFields(v.Fields) })
	case types.StructType:
		st, ok := info.StructTypes[t.Name]
		if !ok || seen[t.Name] {
			return false
		}
		seen[t.Name] = true
		defer delete(seen, t.Name)
		return inFields(st.Fields)
	}
	return false
}

// withContracts is ast.Preorder of root and of the requires and ensures of
// every function written under it, which Preorder does not go into.
func withContracts(root ast.Node) iter.Seq[ast.Node] {
	return func(yield func(ast.Node) bool) {
		for n := range ast.Preorder(root) {
			if !yield(n) {
				return
			}
			fn, ok := n.(*ast.FuncStmt)
			if !ok {
				continue
			}
			for _, e := range slices.Concat(fn.Requires, fn.Ensures) {
				for m := range withContracts(e) {
					if !yield(m) {
						return
					}
				}
			}
		}
	}
}

// localIdents are the names under root that are a parameter, a binding of a
// pattern or a local there. One left out of them only makes Makes answer more.
func localIdents(root ast.Node) map[*ast.Ident]bool {
	out := map[*ast.Ident]bool{}
	mark := func(names []string, under ...ast.Node) {
		for _, u := range under {
			for n := range withContracts(u) {
				if id, ok := n.(*ast.Ident); ok && slices.Contains(names, id.Name) {
					out[id] = true
				}
			}
		}
	}
	// after marks what each statement binds in the ones that follow it.
	after := func(stmts []ast.Stmt) {
		for i, s := range stmts {
			var names []string
			switch s := s.(type) {
			case *ast.VarStmt:
				names = []string{s.Name}
			case *ast.DestructStmt:
				names = patternNames(s.Pattern)
			default:
				continue
			}
			for _, later := range stmts[i+1:] {
				mark(names, later)
			}
		}
	}
	params := func(ps []ast.Param) []string {
		names := make([]string, len(ps))
		for i, p := range ps {
			names[i] = p.Name
		}
		return names
	}
	for n := range withContracts(root) {
		switch n := n.(type) {
		case *ast.FuncStmt:
			mark(params(n.Params), n)
			after(n.Body)
		case *ast.LambdaExpr:
			mark(params(n.Params), n)
			after(n.Block)
		case *ast.IfStmt:
			after(n.Body)
			after(n.ElseBody)
		case *ast.BlockExpr:
			after(n.Stmts)
		case *ast.MatchExpr:
			for _, arm := range n.Arms {
				names := patternNames(arm.Pattern)
				if arm.Guard != nil {
					mark(names, arm.Guard)
				}
				mark(names, arm.Body)
			}
		}
	}
	return out
}

// patternNames are the names a pattern binds.
func patternNames(p ast.Pattern) []string {
	var names []string
	for _, b := range ast.PatternBindings(p) {
		names = append(names, b.Name)
	}
	return names
}

// mayHoldFunction reports whether a value of t may be, or hold at any depth, a
// function. It answers true when it cannot tell.
func mayHoldFunction(info *checker.TypeInfo, t types.Type, seen map[string]bool) bool {
	switch t := types.Unwrap(t).(type) {
	case types.IntType, types.UIntType, types.FloatType, types.RuneType, types.StringType, types.BoolType, types.UnitType:
		return false
	case types.ListType:
		return mayHoldFunction(info, t.Elem, seen)
	case types.MapType:
		return mayHoldFunction(info, t.Val, seen)
	case types.TupleType:
		return slices.ContainsFunc(t.Elems, func(e types.Type) bool { return mayHoldFunction(info, e, seen) })
	case types.StructType:
		st, ok := info.StructTypes[t.Name]
		if !ok {
			return true
		}
		if seen[t.Name] {
			return false
		}
		seen[t.Name] = true
		return slices.ContainsFunc(st.Fields, func(f types.StructFieldType) bool { return mayHoldFunction(info, f.Type, seen) })
	}
	return true
}

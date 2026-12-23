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
// applied later. A top-level function that is named is not gone into: it is
// asked about on its own.
func Makes(prog *ast.Program, info *checker.TypeInfo, root ast.Node) []string {
	w := &makeWalk{info: info, bound: map[string][]ast.Expr{}, seen: map[string]bool{}}
	for _, stmt := range prog.Stmts {
		switch s := stmt.(type) {
		case *ast.VarStmt:
			w.bind(s.Name, s.Value)
		case *ast.DestructStmt:
			for _, name := range patternNames(s.Pattern) {
				w.bind(name, s.Value)
			}
		}
	}
	w.walk(root, nil)
	return w.out
}

// makeWalk is one answer of Makes being put together.
type makeWalk struct {
	info *checker.TypeInfo
	// bound is what each top-level binding that may hold a function is bound
	// to, and seen the bindings gone into.
	bound map[string][]ast.Expr
	seen  map[string]bool
	out   []string
}

// bind notes a top-level binding. A value that can hold no function was made
// where it is bound, and naming it later makes nothing.
func (w *makeWalk) bind(name string, value ast.Expr) {
	if mayHoldFunction(w.info, w.info.ExprTypes[value], map[string]bool{}) {
		w.bound[name] = append(w.bound[name], value)
	}
}

func (w *makeWalk) add(name string) {
	if w.info.ClauseTypes[name] && !contains(w.out, name) {
		w.out = append(w.out, name)
	}
}

// walk adds what root makes. own are the names that are the fields of a type
// there, and so are no top-level binding.
func (w *makeWalk) walk(root ast.Node, own []string) {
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
			if local[n] || w.info.FuncRefs[n] || w.seen[n.Name] || slices.Contains(own, n.Name) {
				continue
			}
			if values, ok := w.bound[n.Name]; ok {
				w.seen[n.Name] = true
				for _, v := range values {
					w.walk(v, nil)
				}
			}
		case *ast.UpdateExpr:
			switch ty := types.Unwrap(w.info.ExprTypes[n.Base]).(type) {
			case types.StructType:
				w.add(ty.Name)
			case nil, types.AnyType:
				// An update of a value of no known type may be of any.
				for _, name := range slices.Sorted(maps.Keys(w.info.ClauseTypes)) {
					w.add(name)
				}
			}
		}
	}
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
	for n := range ast.Preorder(p) {
		if b, ok := n.(*ast.BindPattern); ok {
			names = append(names, b.Name)
		}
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

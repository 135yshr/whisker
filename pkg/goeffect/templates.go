package goeffect

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// A template calls any exported method of what it is given, a template among
// them, whose ParseFiles and ParseGlob read files. So a template that is put in
// an interface, as the data of another is, counts as a value that is not known
// wherever all methods of a value may be called.

// isTemplate reports whether n is the Template of one of the two packages.
func isTemplate(n *types.Named) bool {
	path := pkgPath(n)
	return n.Obj().Name() == "Template" && (path == "text/template" || path == "html/template")
}

// templateIn is a template that a value of type t holds or gives, or nil.
func (in *within) templateIn(t types.Type, seen map[types.Type]bool) (found *types.Named) {
	walkTypes(t, func(t types.Type) bool {
		if found != nil || seen[t] || types.IsInterface(t) {
			return false
		}
		seen[t] = true
		switch u := types.Unalias(t).(type) {
		case *types.Signature:
			for v := range u.Results().Variables() {
				found = cmp.Or(found, in.templateIn(v.Type(), seen))
			}
			return false
		case *types.Named:
			switch {
			case u.Obj().Pkg() == nil:
			case isTemplate(u):
				found = u
			case !in.types.isStd(u.Obj().Pkg()):
				// A template may give it by a method of the value too.
				for sel := range types.NewMethodSet(types.NewPointer(u)).Methods() {
					if fn := sel.Obj(); fn.Exported() {
						found = cmp.Or(found, in.templateIn(fn.Type(), seen))
					}
				}
				found = cmp.Or(found, in.templateIn(u.Underlying(), seen))
			}
		}
		return found == nil
	})
	return found
}

// boxes notes each template that node puts in an interface.
func (s *scan) boxes(node ast.Node) {
	box := func(pos token.Pos, from types.Type) {
		if t := s.in.templateIn(from, map[types.Type]bool{}); t != nil {
			s.stds = append(s.stds, stdUsed{at: s.p.at(pos), t: t})
		}
	}
	// It has no analyzer: only what tells given is asked of it.
	w := &walk{given: func(_ *pkg, pos token.Pos, to, from types.Type) {
		if to != nil && from != nil && types.IsInterface(to) && !types.IsInterface(from) {
			box(pos, from)
		}
	}}
	it := &item{p: s.p, node: node}
	var parents []ast.Node
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil {
			parents = parents[:len(parents)-1]
			return true
		}
		switch x := n.(type) {
		case *ast.Ident:
			// What a generic function or type is given may be put in an
			// interface there, where its type is not told.
			for arg := range s.p.info.Instances[x].TypeArgs.Types() {
				box(x.Pos(), arg)
			}
		case *ast.CallExpr:
			w.callGives(it, x)
			w.converts(it, x)
		case *ast.ReturnStmt:
			w.returnHands(it, x, parents)
		case *ast.ValueSpec:
			if x.Type != nil {
				w.givesAll(it, typeOf(s.p, x.Type), x.Values)
			}
		case *ast.CompositeLit:
			w.literalGives(it, x)
		case *ast.RangeStmt:
			w.rangeValues(it, x)
		case *ast.AssignStmt:
			if len(x.Lhs) > 0 && !slices.ContainsFunc(x.Lhs, func(e ast.Expr) bool { return s.p.info.TypeOf(e) == nil }) {
				w.givesEach(it, func(i int) types.Type { return s.p.info.TypeOf(x.Lhs[i]) }, x.Rhs)
			}
		case *ast.SendStmt:
			if ch, ok := typeOf(s.p, x.Chan).Underlying().(*types.Chan); ok {
				w.givesAll(it, ch.Elem(), []ast.Expr{x.Value})
			}
		case *ast.IndexExpr:
			if m, ok := typeOf(s.p, x.X).Underlying().(*types.Map); ok {
				w.givesAll(it, m.Key(), []ast.Expr{x.Index})
			}
		}
		parents = append(parents, n)
		return true
	})
}

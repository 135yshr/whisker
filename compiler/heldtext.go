package compiler

import (
	gotypes "go/types"
	"maps"
	"slices"

	"github.com/135yshr/whisker/pkg/codegen"
)

// generatorFor gives gen what it reads of the program's Go imports: the names
// of their packages, and the types whose String shows a value held whole.
func (env goEnv) generatorFor(gen *codegen.Generator) {
	gen.SetGoPackages(env.src)
	if g, ok := env.pkgs.(*goPackages); ok {
		gen.SetShownByString(g.shownByString())
	}
}

// shownByString are the types, by their import path, a dot and their name, of
// which the program may hold a value whole and show it by what its String
// method says, which is judged to have no side effect (goeffect.Text). They are
// looked for in the types of the members the program names: what those give, and
// what the methods and the fields of that give in turn. Any other value is shown by
// its type and a digest.
func (g *goPackages) shownByString() []string {
	if g.effects == nil {
		return nil
	}
	g.mu.Lock()
	named := slices.Clone(g.named)
	g.mu.Unlock()
	var found []*gotypes.Named
	for _, m := range named {
		if g.effects.IsStd(m.path) {
			continue // it is given no type of a module but by the program
		}
		pkg, err := g.types(m.path)
		if err != nil {
			continue
		}
		if obj := pkg.Scope().Lookup(m.name); obj != nil {
			heldIn(obj.Type(), obj.Pkg(), map[gotypes.Type]bool{}, &found)
		}
	}
	return g.shownOf(found)
}

// shownOf are the types of found whose String is judged to have no side effect,
// in the order of their names.
func (g *goPackages) shownOf(found []*gotypes.Named) []string {
	judged := map[string]bool{}
	for _, n := range found {
		path, name := n.Obj().Pkg().Path(), n.Obj().Name()
		if key := path + "." + name; !judged[key] {
			judged[key] = !g.effects.IsStd(path) && g.effects.Text(path, name) == nil
		}
	}
	maps.DeleteFunc(judged, func(_ string, says bool) bool { return !says })
	return slices.Sorted(maps.Keys(judged))
}

// heldIn adds to found the types that are held whole and have a String method
// among those a value of type t, of a member of from, leads to.
func heldIn(t gotypes.Type, from *gotypes.Package, seen map[gotypes.Type]bool, found *[]*gotypes.Named) {
	if t == nil || seen[t] {
		return
	}
	seen[t] = true
	in := func(t gotypes.Type) { heldIn(t, from, seen, found) }
	if n, ok := gotypes.Unalias(t).(*gotypes.Named); ok {
		if n.Obj().Pkg() == nil {
			return // error
		}
		for arg := range n.TypeArgs().Types() {
			in(arg)
		}
		if saysItself(n) {
			*found = append(*found, n)
		}
		for m := range n.Methods() {
			if m.Exported() {
				in(m.Type())
			}
		}
	}
	switch u := t.Underlying().(type) {
	case *gotypes.Interface:
		// It may be any type of the package that gives it.
		for m := range u.Methods() {
			in(m.Type())
		}
		for _, name := range from.Scope().Names() {
			if tn, ok := from.Scope().Lookup(name).(*gotypes.TypeName); ok {
				if n, isNamed := tn.Type().(*gotypes.Named); isNamed && saysItself(n) && gotypes.Implements(gotypes.NewPointer(n), u) {
					*found = append(*found, n)
				}
			}
		}
	case *gotypes.Pointer:
		in(u.Elem())
	case *gotypes.Slice:
		in(u.Elem())
	case *gotypes.Array:
		in(u.Elem())
	case *gotypes.Map:
		in(u.Elem())
	case *gotypes.Struct:
		for f := range u.Fields() {
			if f.Exported() {
				in(f.Type())
			}
		}
	case *gotypes.Signature:
		for v := range u.Params().Variables() {
			if _, isFunc := v.Type().Underlying().(*gotypes.Signature); isFunc {
				in(v.Type()) // the program is given what it is called with
			}
		}
		for v := range u.Results().Variables() {
			in(v.Type())
		}
	}
}

// saysItself reports whether a value of the struct n is held whole, no field of
// it being exported, and has a String method, be it of a pointer to it: which of
// the two is held is seen when the program runs.
func saysItself(n *gotypes.Named) bool {
	st, ok := n.Underlying().(*gotypes.Struct)
	if !ok || n.TypeParams().Len() > 0 || n.TypeArgs().Len() > 0 {
		return false
	}
	for f := range st.Fields() {
		if f.Exported() {
			return false
		}
	}
	m, _, _ := gotypes.LookupFieldOrMethod(gotypes.NewPointer(n), false, n.Obj().Pkg(), "String")
	fn, ok := m.(*gotypes.Func)
	if !ok {
		return false
	}
	sig := fn.Signature()
	return sig.Params().Len() == 0 && sig.Results().Len() == 1 && gotypes.Identical(sig.Results().At(0).Type(), gotypes.Typ[gotypes.String])
}

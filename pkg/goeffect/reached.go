package goeffect

import (
	"go/ast"
	"go/types"
	"slices"
)

// What a value of an interface may be is one of the types that the packages of
// the modules write: a type they declare, a generic one with the types they give
// it, or a struct with no name that has the methods of what it embeds.

// reachedPackages are the package judged and those of the modules it imports.
func (w *walk) reachedPackages() []*pkg {
	seen := map[*types.Package]bool{}
	var out []*pkg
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
		out = append(out, p)
		for _, imp := range tp.Imports() {
			add(imp)
		}
	}
	add(w.p.types)
	return out
}

// namedTypes are the types declared in the package judged and in those of the
// modules it imports, in order.
func (w *walk) namedTypes() []*types.Named {
	if w.named != nil {
		return w.named
	}
	w.named = []*types.Named{}
	for _, p := range w.reachedPackages() {
		w.named = append(w.named, p.wrote().named...)
	}
	return w.named
}

// unnamedTypes are the structs with no name written there that embed something,
// and so may have methods.
func (w *walk) unnamedTypes() []*types.Struct {
	if w.unnamed != nil {
		return w.unnamed
	}
	w.unnamed = []*types.Struct{}
	for _, p := range w.reachedPackages() {
		w.unnamed = append(w.unnamed, p.wrote().structs...)
	}
	return w.unnamed
}

// typesWritten are the types a package writes, in the order of its source.
type typesWritten struct {
	named []*types.Named
	// structs are those with no name that embed a field.
	structs []*types.Struct
	// structsOf is, for each of structs, the other package a type of which was
	// found to be made of it, or nil.
	structsOf []*types.Package
	// keys are the key types of its maps, and args what it gives the type
	// parameters of generic types and functions.
	keys, args []types.Type
}

// wrote finds them in the types of all the expressions of the package, those
// that are not written out included: what a generic function gives, say.
func (p *pkg) wrote() *typesWritten {
	if p.typed != nil {
		return p.typed
	}
	t := &typesWritten{}
	p.typed = t
	seen := map[types.Type]bool{}
	add := func(list []types.Type, t types.Type) []types.Type {
		if seenBefore(list, t) {
			return list
		}
		return append(list, t)
	}
	// of is the other package whose type look is in, or nil.
	var of *types.Package
	var look func(typ types.Type)
	look = func(typ types.Type) {
		if typ == nil || seen[typ] {
			return
		}
		seen[typ] = true
		switch u := types.Unalias(typ).(type) {
		case *types.Named:
			for arg := range u.TypeArgs().Types() {
				t.args = add(t.args, arg)
				look(arg)
			}
			outer := of
			if u.Obj().Pkg() != p.types {
				of = u.Obj().Pkg()
			}
			look(u.Underlying())
			of = outer
		case *types.Pointer:
			look(u.Elem())
		case *types.Slice:
			look(u.Elem())
		case *types.Array:
			look(u.Elem())
		case *types.Chan:
			look(u.Elem())
		case *types.Map:
			t.keys = add(t.keys, u.Key())
			look(u.Key())
			look(u.Elem())
		case *types.Struct:
			embeds := false
			for f := range u.Fields() {
				embeds = embeds || f.Embedded()
				look(f.Type())
			}
			if embeds {
				t.structs, t.structsOf = append(t.structs, u), append(t.structsOf, of)
			}
		case *types.Tuple:
			for v := range u.Variables() {
				look(v.Type())
			}
		case *types.Signature:
			look(u.Params())
			look(u.Results())
		}
	}
	for _, f := range p.files {
		ast.Inspect(f, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				look(p.info.TypeOf(e))
			}
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			for arg := range p.info.Instances[id].TypeArgs.Types() {
				t.args = add(t.args, arg)
				look(arg)
			}
			if obj, declares := p.info.Defs[id]; declares && obj != nil {
				look(obj.Type())
				if tn, isType := obj.(*types.TypeName); isType && !tn.IsAlias() {
					if n, isNamed := tn.Type().(*types.Named); isNamed && !types.IsInterface(n) {
						t.named = append(t.named, n)
					}
				}
			}
			return true
		})
	}
	return t
}

// boxed is read of a value of an interface: of each type that may be it.
func (w *walk) boxed(iface *types.Interface, seen map[types.Type]bool) {
	d := dynamic{iface: iface}
	for _, t := range w.namedTypes() {
		switch {
		case !d.maybe(t):
		case t.TypeParams().Len() == 0:
			w.read(t, seen)
		case holds(t, func(t types.Type) bool {
			_, isMap := t.Underlying().(*types.Map)
			_, isParam := types.Unalias(t).(*types.TypeParam)
			return isMap || isParam || types.IsInterface(t)
		}):
			// What it was given for its parameters is told by no type here.
			w.anyKey()
		}
	}
	if iface.Empty() {
		// A map or a slice with no name, among others.
		w.anyKey()
		return
	}
	for _, t := range w.unnamedTypes() {
		if d.maybe(t) {
			w.read(t, seen)
		}
	}
}

// typeArgs are the types that the packages reached give type parameters, one of
// which any type parameter stands for.
func (w *walk) typeArgs() []types.Type {
	var out []types.Type
	for _, p := range w.reachedPackages() {
		for _, t := range p.wrote().args {
			if _, isParam := types.Unalias(t).(*types.TypeParam); !isParam {
				out = append(out, t)
			}
		}
	}
	return out
}

// anyKey notes that what names the entries of any map the packages reached write
// may be run.
func (w *walk) anyKey() {
	if w.keysAsked {
		return
	}
	w.keysAsked = true
	var keys, args []types.Type
	for _, p := range w.reachedPackages() {
		keys, args = append(keys, p.wrote().keys...), append(args, p.wrote().args...)
	}
	if slices.ContainsFunc(keys, isGeneric) {
		keys = slices.Concat(keys, slices.DeleteFunc(args, func(t types.Type) bool { return !types.Comparable(t) }))
	}
	for _, key := range keys {
		// A type parameter stands for one of args.
		seen := map[types.Type]bool{}
		holds(key, func(t types.Type) bool {
			if _, isParam := types.Unalias(t).(*types.TypeParam); isParam {
				seen[types.Unalias(t)] = true
			}
			return false
		})
		w.written(key, seen)
	}
}

// maybe reports whether a value of d may be of the type t, or a pointer to it.
// Within a generic function, or a type declared in one, a method is written with
// type parameters that stand for what is not told there, so its name decides.
func (d dynamic) maybe(t types.Type) bool {
	named, _ := t.(*types.Named)
	open := named != nil && named.TypeParams().Len() > 0
	for m := range d.iface.Methods() {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, m.Pkg(), m.Name())
		fn, ok := obj.(*types.Func)
		if !ok {
			return false
		}
		open = open || namesParam(m.Type()) || namesParam(fn.Type())
	}
	for e := range d.iface.EmbeddedTypes() {
		open = open || namesParam(e)
	}
	return open || types.Implements(t, d.iface) || types.Implements(types.NewPointer(t), d.iface)
}

// namesParam reports whether t is written with a type parameter.
func namesParam(t types.Type) bool {
	found := false
	walkTypes(t, func(t types.Type) bool {
		_, isParam := types.Unalias(t).(*types.TypeParam)
		found = found || isParam
		return !found
	})
	return found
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

// stdUsed is a type of the standard library, and where a value of it is used.
type stdUsed struct {
	at string
	t  *types.Named
	// of is the variable of the standard library that holds it, where the type
	// is not written.
	of string
}

// name is how it is shown.
func (s stdUsed) name() string {
	if s.of != "" {
		return s.of
	}
	return "a " + types.TypeString(s.t, (*types.Package).Name)
}

// usesStd notes the types of the standard library that e is a value of, or leads
// to, or gives a generic function or type: to put a value in an interface it has
// to be written, or to be what a type parameter stands for.
func (w *walk) usesStd(p *pkg, e ast.Expr) {
	if id, ok := e.(*ast.Ident); ok {
		for arg := range p.info.Instances[id].TypeArgs.Types() {
			w.stdsOf(p, e, arg)
		}
	}
	if tv, ok := p.info.Types[e]; ok && tv.IsValue() {
		w.stdsOf(p, e, tv.Type)
	}
}

func (w *walk) stdsOf(p *pkg, e ast.Expr, t types.Type) {
	if t == nil || w.stdsSeen[t] {
		return
	}
	if w.stdsSeen == nil {
		w.stdsSeen = map[types.Type]bool{}
	}
	w.stdsSeen[t] = true
	w.walkValue(t, func(t types.Type) bool {
		if _, isFunc := t.(*types.Signature); isFunc {
			return false // what it gives is a value where it is called
		}
		if types.IsInterface(t) {
			return true
		}
		if n, ok := types.Unalias(t).(*types.Named); ok && w.isStd(n.Obj().Pkg()) &&
			!slices.ContainsFunc(w.stds, func(s stdUsed) bool { return types.Identical(s.t, n) }) {
			w.stds = append(w.stds, stdUsed{at: p.at(e.Pos()), t: n})
		}
		return true
	})
}

// walkValue is walkTypes of the type of a value, and of the fields that a struct
// of the packages embeds: a method of one that is generic, called of the struct,
// is given a pointer to it where the source names only the struct.
func (w *walk) walkValue(t types.Type, visit func(types.Type) bool) {
	seen := map[*types.Named]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		walkTypes(t, func(t types.Type) bool {
			if !visit(t) {
				return false
			}
			n, ok := types.Unalias(t).(*types.Named)
			if !ok || seen[n] || w.isStd(n.Obj().Pkg()) {
				return true
			}
			seen[n] = true
			if st, ok := n.Underlying().(*types.Struct); ok {
				for f := range st.Fields() {
					if f.Embedded() {
						walk(f.Type())
					}
				}
			}
			return true
		})
	}
	walk(t)
}

// behind looks at the methods that a call through an interface may be of, where
// what is in it is a value of the standard library, which is not read: one that
// is known is given what the call gives, as it is where it is called by name. That
// may be called in turn, for which dynamics and work are looked at after it.
func (w *walk) behind() {
	for i, d := range slices.Clone(w.dynamics) {
		var sites []int
		if len(w.stds) > 0 {
			sites = w.sitesOf(i)
		}
		for _, s := range w.stds {
			if !d.maybe(s.t) {
				continue
			}
			for sel := range types.NewMethodSet(types.NewPointer(s.t)).Methods() {
				fn := sel.Obj().(*types.Func)
				if d.names != nil && !slices.Contains(d.names, fn.Name()) || fn.Pkg() == nil {
					continue
				}
				if _, shown := stdName(fn); !stdKnown(fn) {
					w.odd(s.at, "it may call %s through an interface, which is not known to have no side effects", shown)
					return
				}
				for _, at := range sites {
					w.givenBehind(fn, at)
				}
			}
		}
	}
	for at := range w.sites {
		w.givenHidden(at)
	}
}

// givenHidden looks, once, at what the call at the place at in w.sites gives a
// method that nothing is known of, which may call what it is given. What the
// standard library puts in an interface may be of a type that is told nowhere and
// has more methods than the interface says, as io.Discard is, so any call may be of
// one.
func (w *walk) givenHidden(at int) {
	if !w.first(siteOf{nil, at}) {
		return
	}
	s := w.sites[at]
	sig := s.fn.Type().(*types.Signature)
	shown := s.fn.Name() + " of an interface"
	if s.call == nil {
		for v := range sig.Params().Variables() {
			if holds(v.Type(), func(t types.Type) bool { return types.IsInterface(t) || isFuncOrChan(t) }) {
				w.odd(s.at, "it uses %s as a value, and what it is given is not known", shown)
				return
			}
		}
		return
	}
	for i, arg := range s.call.Args {
		t := typeOf(s.it.p, arg)
		param := sig.Params().At(min(i, sig.Params().Len()-1)).Type()
		if _, isTuple := t.(*types.Tuple); isTuple {
			if holds(sig.Params(), types.IsInterface) {
				w.fail(s.at, "it gives %s the results of a call", shown)
			}
			return
		}
		switch _, isParam := types.Unalias(t).(*types.TypeParam); {
		case !holds(param, types.IsInterface):
		case isParam:
			for _, of := range w.typeArgs() {
				w.handed(s.at, shown, of, nil)
			}
		default:
			w.handed(s.at, shown, t, nil)
		}
	}
}

// sitesOf are the places in w.sites of the calls that may be of the dynamic at i:
// its own, and those of a method that a type has of an interface it embeds.
func (w *walk) sitesOf(i int) []int {
	of := []int{i}
	for n := 0; n < len(of); n++ {
		for _, outer := range w.promoted[of[n]] {
			if !slices.Contains(of, outer) {
				of = append(of, outer)
			}
		}
	}
	var out []int
	for at, s := range w.sites {
		if slices.Contains(of, s.d) {
			out = append(out, at)
		}
	}
	return out
}

// first reports whether key was not asked of before.
func (w *walk) first(key siteOf) bool {
	if w.asked[key] {
		return false
	}
	if w.asked == nil {
		w.asked = map[siteOf]bool{}
	}
	w.asked[key] = true
	return true
}

// givenBehind looks, once, at what the call at the place at in w.sites gives fn, a
// known method of the standard library.
func (w *walk) givenBehind(fn *types.Func, at int) {
	if !w.first(siteOf{fn, at}) {
		return
	}
	if s := w.sites[at]; s.call != nil {
		w.stdGiven(s.it, fn, s.call)
	} else {
		w.stdValue(fn, s.at)
	}
}

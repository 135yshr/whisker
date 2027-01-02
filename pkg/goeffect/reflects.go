package goeffect

import (
	"cmp"
	"go/types"
	"slices"
)

// What package reflect finds has no name in the source: a method of any value, and
// a type that a function takes or gives, of which it makes a value. Where one is
// looked for, as by Value.MethodByName, every exported method of every type counts
// as called, as where a template runs, and a value of every type of the standard
// library that a function may take or give counts as made.

// typesFound are the methods of reflect.Type that lead to a type that a function
// takes or gives, and methodsFound those of it and of reflect.Value that lead to a
// method.
var (
	typesFound   = []string{"In", "Ins", "Out", "Outs"}
	methodsFound = []string{"Method", "MethodByName", "Methods"}
)

// findsMethod reports whether fn, a method of an interface or of a reflect.Value,
// is one of those: an interface of a module may have it as well as reflect.Type.
func findsMethod(fn *types.Func) bool {
	if fn.Signature().Recv() == nil || !slices.Contains(typesFound, fn.Name()) && !slices.Contains(methodsFound, fn.Name()) {
		return false
	}
	ofReflect := func(t types.Type) bool {
		found := false
		walkTypes(t, func(t types.Type) bool {
			n, ok := types.Unalias(t).(*types.Named)
			found = found || ok && pkgPath(n) == "reflect"
			return !found
		})
		return found
	}
	return ofReflect(fn.Signature().Results()) || ofReflect(fn.Signature().Params())
}

// find notes in f what fn, for which findsMethod holds, may lead to.
func (in *within) find(f *facts, fn *types.Func) {
	f.stds = append(f.stds, in.keeps()...)
	f.stds = append(f.stds, in.passed()...)
	if slices.Contains(methodsFound, fn.Name()) {
		f.calls = append(f.calls, dynamic{anyInterface, []string{anyMethod}})
	}
}

// passed are the types of the standard library that are not known, and templates
// (see boxes), which a function of the packages, or a method of a type of the
// standard library that they use, takes or gives, or a field of one holds.
func (in *within) passed() []stdUsed {
	if in.passedAsked {
		return in.passes
	}
	in.passedAsked = true
	// at is where each is first met: in the packages, and then in what those of
	// the standard library lead to.
	at := map[*types.Named]string{}
	var next []*types.Named
	look := func(t types.Type, where string) {
		if t == nil {
			return
		}
		walkTypes(t, func(t types.Type) bool {
			n, ok := types.Unalias(t).(*types.Named)
			if !ok || n.Obj().Pkg() == nil || !in.types.isStd(n.Obj().Pkg()) {
				return true
			}
			was, met := at[n]
			if !met {
				next = append(next, n)
			}
			if !met || where < was {
				at[n] = where
			}
			return true
		})
	}
	for _, p := range in.types.reachedPackages() {
		for e, tv := range p.info.Types {
			look(tv.Type, p.at(e.Pos()))
		}
		for id, obj := range p.info.Defs {
			if obj != nil {
				look(obj.Type(), p.at(id.Pos()))
			}
		}
	}
	for len(next) > 0 {
		// In order, so that where each is met is told the same each time.
		now := slices.SortedFunc(slices.Values(next), func(a, b *types.Named) int { return cmp.Compare(fullName(a), fullName(b)) })
		next = nil
		for _, n := range now {
			where := at[n]
			if (!containedType(n) || isTemplate(n)) && !isFile(n) {
				in.passes = append(in.passes, stdUsed{at: where, t: n})
			}
			if st, ok := n.Underlying().(*types.Struct); ok {
				for f := range st.Fields() {
					if f.Exported() {
						look(f.Type(), where)
					}
				}
			} else if !types.IsInterface(n) {
				look(n.Underlying(), where)
			}
			of := types.Type(n)
			if !types.IsInterface(n) {
				of = types.NewPointer(n)
			}
			for sel := range types.NewMethodSet(of).Methods() {
				if sel.Obj().Exported() {
					look(sel.Obj().Type(), where)
				}
			}
		}
	}
	return in.passes
}

func fullName(n *types.Named) string { return types.TypeString(n, (*types.Package).Path) }

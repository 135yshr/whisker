package goeffect

import (
	"go/types"
)

// holds reports whether a value of type t has, in itself or in what it leads
// to, a part that is. It does not look into the types of the standard library.
func holds(t types.Type, is func(types.Type) bool) bool {
	seen := map[types.Type]bool{}
	var look func(t types.Type) bool
	look = func(t types.Type) bool {
		if is(t) {
			return true
		}
		if seen[t] {
			return false
		}
		seen[t] = true
		if n, ok := types.Unalias(t).(*types.Named); ok && stdPackages[pkgPath(n)] != nil {
			if _, isStruct := n.Underlying().(*types.Struct); isStruct {
				return false
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Slice:
			return look(u.Elem())
		case *types.Array:
			return look(u.Elem())
		case *types.Pointer:
			return look(u.Elem())
		case *types.Map:
			return look(u.Key()) || look(u.Elem())
		case *types.Struct:
			for f := range u.Fields() {
				if look(f.Type()) {
					return true
				}
			}
		}
		return false
	}
	return look(t)
}

func pkgPath(n *types.Named) string {
	if n.Obj().Pkg() == nil {
		return ""
	}
	return n.Obj().Pkg().Path()
}

func isFuncOrChan(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Signature, *types.Chan:
		return true
	}
	return false
}

func isReference(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Slice, *types.Map, *types.Pointer, *types.Interface:
		return true
	}
	return isFuncOrChan(t)
}

// isOpenInterface is an interface other than error, a value of which may lead
// to anything.
func isOpenInterface(t types.Type) bool {
	return types.IsInterface(t) && !isError(t)
}

var errorType = types.Universe.Lookup("error").Type()

func isError(t types.Type) bool { return types.Identical(t, errorType) }

// foreignType names a part of t whose methods may be anything's: an interface,
// a function, a channel, or a type of a package of the standard library that
// is not known. It is "" when there is none.
func foreignType(t types.Type) string {
	name := ""
	holds(t, func(t types.Type) bool {
		n, isNamed := types.Unalias(t).(*types.Named)
		_, isParam := types.Unalias(t).(*types.TypeParam)
		if types.IsInterface(t) || isFuncOrChan(t) || isParam ||
			isNamed && IsStdPath(pkgPath(n)) && stdPackages[pkgPath(n)] == nil {
			name = types.TypeString(t, (*types.Package).Name)
			return true
		}
		return false
	})
	return name
}

// elem is what a range over a value of type t gives a part of, or nil.
func elem(t types.Type) types.Type {
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Pointer:
		return elem(u.Elem())
	}
	return nil
}

// memory is the types of the memory some references lead to: direct are those
// a reference is to, and within those of the parts of them, inArray the
// elements of the arrays among those, which a slice may be of.
type memory struct {
	direct, within, inArray []types.Type
	seen                    []types.Type
}

func has(list []types.Type, t types.Type) bool {
	for _, x := range list {
		if types.Identical(x, t) {
			return true
		}
	}
	return false
}

// add adds what a value of type t leads to.
func (m *memory) add(t types.Type) {
	if has(m.seen, t) {
		return
	}
	m.seen = append(m.seen, t)
	n, isNamed := types.Unalias(t).(*types.Named)
	if isNamed && stdPackages[pkgPath(n)] != nil {
		if _, isStruct := n.Underlying().(*types.Struct); isStruct {
			return
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Slice:
		m.lead(u.Elem())
	case *types.Pointer:
		m.lead(u.Elem())
	case *types.Map:
		m.direct = append(m.direct, t)
		m.add(u.Key())
		m.add(u.Elem())
	case *types.Array:
		m.add(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			m.add(f.Type())
		}
	}
}

// lead adds a reference to a t.
func (m *memory) lead(t types.Type) {
	m.direct = append(m.direct, t)
	m.parts(t)
	m.add(t)
}

func (m *memory) parts(t types.Type) {
	if has(m.within, t) {
		return
	}
	m.within = append(m.within, t)
	if n, ok := types.Unalias(t).(*types.Named); ok && IsStdPath(pkgPath(n)) && !hasExportedField(n) {
		return // nothing outside its package can refer to a part of it
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		m.inArray = append(m.inArray, u.Elem())
		m.parts(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			m.parts(f.Type())
		}
	}
}

func hasExportedField(n *types.Named) bool {
	st, ok := n.Underlying().(*types.Struct)
	if !ok {
		return true
	}
	for f := range st.Fields() {
		if f.Exported() {
			return true
		}
	}
	return false
}

// meets answers the type of memory that wr may write and m has, or nil.
func (m *memory) meets(wr write) types.Type {
	for _, t := range wr.path {
		if has(m.direct, t) && !stdStays(t) {
			return t
		}
	}
	held := m.within
	if wr.isSlice {
		held = m.inArray
	}
	if last := wr.path[len(wr.path)-1]; has(held, last) && !stdStays(last) {
		return last
	}
	return nil
}

// changeable is a type of the standard library in m whose methods may change
// it, or nil.
func (m *memory) changeable() types.Type {
	for _, t := range m.within {
		if n, ok := types.Unalias(t).(*types.Named); ok && IsStdPath(pkgPath(n)) && !stdStays(t) {
			if _, isStruct := n.Underlying().(*types.Struct); isStruct {
				return t
			}
		}
	}
	return nil
}

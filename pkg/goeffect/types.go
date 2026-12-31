package goeffect

import (
	"go/types"
	"slices"
)

// holds reports whether a value of type t has, in itself or in what it leads
// to, a part that is. It does not look into what the types of the standard
// library keep to themselves.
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
		if isClosed(t) {
			return false
		}
		switch u := t.Underlying().(type) {
		case *types.Tuple:
			for v := range u.Variables() {
				if look(v.Type()) {
					return true
				}
			}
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

// isClosed reports whether t is a struct of a known package of the standard
// library that has no field for others to reach.
func isClosed(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && stdPackages[pkgPath(n)] != nil && !hasExportedField(n)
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

// withoutParams is t with int for each type argument that is a type parameter,
// and t itself where it is not of a generic type.
func withoutParams(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return types.NewPointer(withoutParams(p.Elem()))
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.TypeArgs().Len() == 0 {
		return t
	}
	args := make([]types.Type, n.TypeArgs().Len())
	for i := range args {
		args[i] = types.Typ[types.Int]
	}
	out, err := types.Instantiate(nil, n.Origin(), args, false)
	if err != nil {
		return t
	}
	return out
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
	// pointed are those of direct that a pointer is to, which may be a part of
	// a struct; one a slice is of may only be in an array.
	pointed []types.Type
	// sliced are those of direct that a slice is of.
	sliced []types.Type
	seen   []types.Type
	// anError says that an error is among them, which may be any.
	anError bool
}

// has reports whether t is in list, by what it is made of: a value may be seen
// as one of another type by a conversion, which keeps that.
func has(list []types.Type, t types.Type) bool {
	return slices.ContainsFunc(list, func(x types.Type) bool {
		return types.IdenticalIgnoreTags(x.Underlying(), t.Underlying())
	})
}

func seenBefore(list []types.Type, t types.Type) bool {
	return slices.ContainsFunc(list, func(x types.Type) bool { return types.Identical(x, t) })
}

// isGeneric reports whether t is written with a type parameter, so that it
// stands for types that are not told.
func isGeneric(t types.Type) bool {
	seen := map[types.Type]bool{}
	var look func(t types.Type) bool
	look = func(t types.Type) bool {
		if seen[t] {
			return false
		}
		seen[t] = true
		switch t := types.Unalias(t).(type) {
		case *types.TypeParam:
			return true
		case *types.Named:
			for arg := range t.TypeArgs().Types() {
				if look(arg) {
					return true
				}
			}
			return t.TypeArgs().Len() == 0 && t.TypeParams().Len() > 0
		case *types.Slice:
			return look(t.Elem())
		case *types.Array:
			return look(t.Elem())
		case *types.Pointer:
			return look(t.Elem())
		case *types.Map:
			return look(t.Key()) || look(t.Elem())
		case *types.Struct:
			for f := range t.Fields() {
				if look(f.Type()) {
					return true
				}
			}
		}
		return false
	}
	return look(t)
}

// hasParam reports whether a type parameter is t or a part of it that is not
// reached through a reference, so that a value of t may have one of any type in
// it.
func hasParam(t types.Type) bool {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		return hasParam(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if hasParam(f.Type()) {
				return true
			}
		}
	}
	return false
}

// add adds what a value of type t leads to.
func (m *memory) add(t types.Type) {
	if seenBefore(m.seen, t) {
		return
	}
	m.seen = append(m.seen, t)
	if isClosed(t) {
		return
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		m.anError = m.anError || isError(t)
	case *types.Slice:
		m.sliced = append(m.sliced, u.Elem())
		m.lead(u.Elem())
	case *types.Pointer:
		m.pointed = append(m.pointed, u.Elem())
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
	if seenBefore(m.within, t) {
		return
	}
	m.within = append(m.within, t)
	if n, ok := types.Unalias(t).(*types.Named); ok && IsStdPath(pkgPath(n)) && !hasExportedField(n) {
		return // nothing outside its package can refer to a part of it
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		m.inArray = append(m.inArray, u.Elem())
		m.sliced = append(m.sliced, u.Elem())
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
	if slices.ContainsFunc(wr.path, isGeneric) {
		if t := m.any(slices.ContainsFunc(wr.path, hasParam), wr.isSlice); t != nil {
			return t
		}
	}
	for _, t := range wr.path {
		if has(m.direct, t) {
			return t
		}
	}
	if slices.ContainsFunc(m.direct, isGeneric) {
		return wr.path[0]
	}
	if t := m.meetsPart(wr.path[0], false); t != nil {
		return t
	}
	held := m.within
	if wr.isSlice {
		held = m.inArray
	}
	if last := wr.path[len(wr.path)-1]; has(held, last) {
		return last
	}
	return nil
}

// meetsPart answers a part of a value of type t that a reference in m may be to:
// writing the whole writes it. inArray says that t is in an array.
func (m *memory) meetsPart(t types.Type, inArray bool) types.Type {
	if has(m.pointed, t) || inArray && has(m.direct, t) {
		return t
	}
	if isClosed(t) {
		return nil
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		return m.meetsPart(u.Elem(), true)
	case *types.Struct:
		for f := range u.Fields() {
			// A slice of an array inside a struct of an array is of the
			// inner one.
			if part := m.meetsPart(f.Type(), false); part != nil {
				return part
			}
		}
	}
	return nil
}

// sharing are the packages of the standard library with structs whose copies
// share memory.
var sharing = []string{"bufio", "bytes", "container/list", "container/ring", "io", "math/big", "strings"}

// copied answers a struct of the standard library within a value of type t, not
// through a reference, that shares memory with a copy of it and has methods that
// change that, or nil.
func copied(t types.Type) types.Type {
	if n, ok := types.Unalias(t).(*types.Named); ok && IsStdPath(pkgPath(n)) {
		if !slices.Contains(sharing, pkgPath(n)) || stdStays(t) {
			return nil
		}
		if _, isStruct := n.Underlying().(*types.Struct); isStruct {
			return t
		}
		return nil
	}
	if all, ok := t.(*types.Tuple); ok { // x, ok := m[k]
		for v := range all.Variables() {
			if c := copied(v.Type()); c != nil {
				return c
			}
		}
		return nil
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		return copied(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if !f.Exported() && f.Pkg() != nil && slices.Contains(sharing, f.Pkg().Path()) {
				return t // declared as type T bytes.Buffer
			}
			if c := copied(f.Type()); c != nil {
				return c
			}
		}
	}
	return nil
}

// any is a type of memory in m that something may change, or nil. One whose
// methods leave it as it is counts where assigned says that it may be given
// another value, or only where that is an element of a slice, elements.
func (m *memory) any(assigned, elements bool) types.Type {
	for _, t := range m.direct {
		if !stdStays(t) || assigned && (!elements || has(m.sliced, t)) {
			return t
		}
	}
	return nil
}

// regexp is a regexp.Regexp in m, or nil.
func (m *memory) regexp() types.Type {
	for _, t := range m.seen {
		if n, ok := types.Unalias(t).(*types.Named); ok && pkgPath(n) == "regexp" && n.Obj().Name() == "Regexp" {
			return t
		}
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

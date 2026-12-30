package goreader

import (
	"fmt"
	"go/types"
	"slices"
)

// convertType gives the type that is read for t, or the reason it is not.
func (r *Reader) convertType(t types.Type) (typ Type, why string) {
	return typeReader{word: r.word, open: map[*types.Named]bool{}, modeled: r.modeledType}.of(t)
}

// typeReader reads types. open holds the named structs and slices being read,
// so that one that holds itself is refused rather than read for
// ever.
type typeReader struct {
	word int
	open map[*types.Named]bool
	// modeled is the type read for an interface with a model, which is read
	// only as the field of a struct (see HoldsModel).
	modeled func(types.Type) (Type, bool)
}

// holderInside is why a struct with a modeled interface in a field is not
// read in another value: a function would then hold two of them, and whether
// they are one store is not known.
const holderInside = "a struct with a field that is an interface that has a model is read only as itself or behind a pointer, not inside another value"

// HoldsModel reports whether a value of ty is an interface that has a model, a
// struct with a field that is one, or a pointer to such a struct.
func HoldsModel(ty Type) bool {
	switch ty.Kind {
	case InterfaceKind:
		return true
	case PointerKind:
		return HoldsModel(*ty.Elem)
	case Struct:
		for _, f := range ty.Fields {
			if f.Type.Kind == InterfaceKind {
				return true
			}
		}
	}
	return false
}

func (r typeReader) of(t types.Type) (typ Type, why string) {
	if _, ok := t.(*types.TypeParam); ok {
		return Type{}, "generics are not read"
	}
	spell := types.TypeString(t, func(p *types.Package) string { return p.Name() })
	if k, why := timeType(t); k != 0 || why != "" {
		if why != "" {
			return Type{}, why
		}
		if r.word != 64 {
			// The calendar counts years, days and the bridge's text in
			// Go's int: on a narrower one they wrap where the model's do
			// not.
			if r.word == 0 {
				return Type{}, fmt.Sprintf("%s is modeled for an int of 64 bits, and this target's int is of a width not known", spell)
			}
			return Type{}, fmt.Sprintf("%s is modeled for an int of 64 bits, and this target's int is of %d", spell, r.word)
		}
		return Type{Kind: k, Go: spell}, ""
	}
	if regexpType(t) {
		return Type{}, "a Regexp is not a value that is read: it is read only where MatchString or Match is called on regexp.MustCompile or regexp.Compile of a constant pattern, set once to a new variable or to a package variable"
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return r.basic(u, spell)
	case *types.Struct:
		return r.structType(t, u, spell)
	case *types.Pointer:
		// Only a struct, an integer, a bool or a string is followed: a
		// pointer type may point to itself (type P *P), which would be read
		// without end.
		switch e := u.Elem().Underlying().(type) {
		case *types.Struct:
		case *types.Basic:
			if e.Info()&(types.IsInteger|types.IsBoolean|types.IsString) == 0 {
				return Type{}, pointerTo
			}
		default:
			return Type{}, pointerTo
		}
		el, why := r.of(u.Elem())
		if why != "" {
			return Type{}, why
		}
		switch el.Kind {
		case Struct, Int, UInt, Bool, String:
		default:
			return Type{}, pointerTo
		}
		return Type{Kind: PointerKind, Go: spell, Elem: &el}, ""
	case *types.Slice:
		return r.slice(t, u, spell)
	case *types.Array:
		return r.array(t, u, spell)
	case *types.Map:
		return r.mapType(t, u, spell)
	case *types.Chan:
		return Type{}, "channels are not read"
	case *types.Signature:
		return Type{}, "function values are not read"
	case *types.Interface:
		if types.Identical(t, types.Universe.Lookup("error").Type()) {
			return Type{Kind: Error, Go: spell}, ""
		}
		return Type{}, "interfaces are not read"
	case *types.TypeParam:
		return Type{}, "generics are not read"
	}
	return Type{}, spell + " is not read"
}

func (r typeReader) basic(u *types.Basic, spell string) (ty Type, why string) {
	word := r.word
	switch u.Kind() {
	case types.Bool, types.UntypedBool:
		return Type{Kind: Bool, Go: spell}, ""
	case types.Int, types.UntypedInt:
		if word == 0 {
			return Type{}, "the width of int is not known for this target"
		}
		return Type{Kind: Int, Bits: word, Signed: true, Go: spell}, ""
	case types.Int64:
		return Type{Kind: Int, Bits: 64, Signed: true, Go: spell}, ""
	case types.Int8:
		return Type{Kind: Int, Bits: 8, Signed: true, Go: spell}, ""
	case types.Int16:
		return Type{Kind: Int, Bits: 16, Signed: true, Go: spell}, ""
	case types.Int32, types.UntypedRune:
		// A rune is the int32 it is: a code point, or any other int32 (-1, a
		// surrogate, one above U+10FFFF), as in Go.
		return Type{Kind: Int, Bits: 32, Signed: true, Go: spell}, ""
	case types.Uint8:
		return Type{Kind: Int, Bits: 8, Go: spell}, ""
	case types.Uint16:
		return Type{Kind: Int, Bits: 16, Go: spell}, ""
	case types.Uint32:
		return Type{Kind: Int, Bits: 32, Go: spell}, ""
	case types.Uint:
		switch word {
		case 0:
			return Type{}, "the width of uint is not known for this target"
		case 64:
			return Type{Kind: UInt, Bits: 64, Go: spell}, ""
		}
		return Type{Kind: Int, Bits: word, Go: spell}, ""
	case types.Uint64:
		return Type{Kind: UInt, Bits: 64, Go: spell}, ""
	case types.Uintptr:
		return Type{}, "uintptr is not read"
	case types.Float32, types.Float64, types.UntypedFloat:
		return Type{}, "floating point is not read"
	case types.Complex64, types.Complex128, types.UntypedComplex:
		return Type{}, "complex numbers are not read"
	case types.String, types.UntypedString:
		if word == 0 {
			return Type{}, "the width of int, which the length of a string is, is not known for this target"
		}
		return Type{Kind: String, Go: spell}, ""
	case types.UntypedNil:
		return Type{}, "nil is not read"
	}
	return Type{}, spell + " is not read"
}

// slice reads a slice: its elements are of a type that is read, and are not
// errors. A slice of bytes is read as a
// String (see Type.Bytes). A slice that holds itself is refused, and so is
// one of a type with methods (see keepsSlice).
func (r typeReader) slice(t types.Type, u *types.Slice, spell string) (ty Type, why string) {
	if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Uint8 {
		if r.word == 0 {
			return Type{}, "the width of int, which the length of a slice is, is not known for this target"
		}
		// A slice of bytes is read as a string is: the bytes it holds.
		// Nothing that is read writes to one (see Type.Bytes).
		return Type{Kind: String, Bytes: true, Go: spell}, ""
	}
	t = types.Unalias(t)
	if n, ok := t.(*types.Named); ok {
		if r.open[n] {
			return Type{}, "a slice that holds itself is not read"
		}
		r.open[n] = true
		defer delete(r.open, n)
		if n.TypeArgs().Len() > 0 {
			return Type{}, "generics are not read"
		}
	}
	el, why := r.of(u.Elem())
	if why != "" {
		return Type{}, why
	}
	switch {
	case HoldsModel(el):
		return Type{}, holderInside
	case el.Kind == Error:
		return Type{}, "a slice of errors is not read"
	case hasMethods(t):
		return Type{}, keepsSlice(spell)
	}
	return Type{Kind: SliceKind, Go: spell, Elem: &el}, ""
}

// mapType reads a map: its keys are of a string type without methods, and its
// values of a type that is read and is not a slice, a slice of bytes or an
// error. A map that holds itself is refused, and so is one of a type with
// methods.
func (r typeReader) mapType(t types.Type, u *types.Map, spell string) (ty Type, why string) {
	if r.word == 0 {
		return Type{}, "the width of int, which the length of a map is, is not known for this target"
	}
	if b, ok := u.Key().Underlying().(*types.Basic); !ok || b.Info()&types.IsString == 0 {
		return Type{}, "a map whose keys are not strings is not read"
	}
	if hasMethods(u.Key()) {
		// encoding/json writes a key with its MarshalText.
		return Type{}, "a map whose key type has methods is not read"
	}
	t = types.Unalias(t)
	if n, ok := t.(*types.Named); ok {
		if r.open[n] {
			return Type{}, "a map that holds itself is not read"
		}
		r.open[n] = true
		defer delete(r.open, n)
		if n.TypeArgs().Len() > 0 {
			return Type{}, "generics are not read"
		}
	}
	if hasMethods(t) {
		return Type{}, spell + " has methods, and a map of a type with methods is not read"
	}
	el, why := r.of(u.Elem())
	switch {
	case why != "":
		return Type{}, why
	case HoldsModel(el):
		return Type{}, holderInside
	case el.Kind == Error:
		return Type{}, "a map of errors is not read"
	case el.Kind == SliceKind || el.Bytes:
		// A nil slice and an empty one are two values, which a value in a
		// map does not keep apart.
		return Type{}, "a map of slices is not read"
	}
	return Type{Kind: MapKind, Go: spell, Elem: &el}, ""
}

// pointerTo is why a pointer to what is not read is not.
const pointerTo = "a pointer to anything but a struct, an integer, a bool or a string is not read"

// maxArray is the longest array that is read: its zero value is written out
// element by element.
const maxArray = 64

// Large reports whether t is, or holds, a struct of more than maxCells
// fields in all, which was not read before (see Func.ReadsNew).
func (t Type) Large() bool {
	if t.Kind == Struct && t.cells() > maxCells {
		return true
	}
	if t.Elem != nil && t.Elem.Large() {
		return true
	}
	return slices.ContainsFunc(t.Fields, func(f Field) bool { return f.Type.Large() })
}

// cells counts the values the zero value of t holds, up to just past
// maxWritten.
func (t Type) cells() int {
	n := 0
	switch t.Kind {
	case ArrayKind:
		n = t.Len * t.Elem.cells()
	case Struct:
		for _, f := range t.Fields {
			n = min(n+f.Type.cells(), maxWritten+1)
		}
	}
	return min(max(n, 1), maxWritten+1)
}

// maxCells is the most elements an array holds in all, counting those of the
// arrays its elements hold: its zero value is written out to the last of
// them.
const maxCells = 4096

// array reads an array: its elements are of a type that is read, and are not
// errors, as of a slice; it is not one of slices of bytes; it has
// at most maxArray elements, and at most maxCells in all. An array that holds
// itself is refused.
func (r typeReader) array(t types.Type, u *types.Array, spell string) (ty Type, why string) {
	if u.Len() > maxArray {
		return Type{}, fmt.Sprintf("an array of more than %d elements is not read", maxArray)
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		if r.open[n] {
			return Type{}, "an array that holds itself is not read"
		}
		r.open[n] = true
		defer delete(r.open, n)
	}
	el, why := r.of(u.Elem())
	if why != "" {
		return Type{}, why
	}
	if int(u.Len())*cells(el) > maxCells {
		return Type{}, fmt.Sprintf("an array of more than %d elements in all, counting those of the arrays it holds, is not read", maxCells)
	}
	switch {
	case HoldsModel(el):
		return Type{}, holderInside
	case el.Kind == Error:
		return Type{}, "an array of errors is not read"
	case el.Bytes:
		return Type{}, "an array of slices of bytes is not read"
	}
	return Type{Kind: ArrayKind, Go: spell, Elem: &el, Len: int(u.Len())}, ""
}

// cells is how many values a value of ty is written out as: of an array, its
// length times those of its element, and of a struct, those of its fields.
func cells(ty Type) int {
	switch ty.Kind {
	case ArrayKind:
		// An empty array is still a value written out.
		return max(ty.Len*cells(*ty.Elem), 1)
	case Struct:
		n := 0
		for _, f := range ty.Fields {
			n += cells(f.Type)
		}
		return max(n, 1)
	}
	return 1
}

// elemHoldsString reports whether t is a slice whose elements are strings or
// hold one.
func elemHoldsString(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return typeHoldsString(u.Elem(), map[types.Type]bool{})
	case *types.Array:
		return typeHoldsString(u.Elem(), map[types.Type]bool{})
	}
	return false
}

func typeHoldsString(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsString != 0
	case *types.Struct:
		for i := range u.NumFields() {
			if typeHoldsString(u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Slice:
		return typeHoldsString(u.Elem(), seen)
	case *types.Array:
		return typeHoldsString(u.Elem(), seen)
	}
	return false
}

// hasMethods reports whether a value of t, or a pointer to one, has methods.
// The bridge keeps the Go value a Whisker one was read out of when its type
// has methods, and hands that value back to Go, not one built from the
// Whisker value.
func hasMethods(t types.Type) bool {
	return types.NewMethodSet(types.NewPointer(t)).Len() > 0
}

// keepsSlice is the reason a slice inside a type with methods is not read: the
// Go value the bridge keeps shares the slice's elements with Go, which may
// change them after Whisker read its copy, and verify reads a list as the
// copy.
func keepsSlice(spell string) string {
	return spell + " has methods and holds a slice, which is not read: Go may change the elements Whisker read"
}

// holdsMap reports whether a value of ty is a map, or a struct, an array or
// a pointer that holds one.
func holdsMap(ty Type) bool {
	switch ty.Kind {
	case MapKind:
		return true
	case ArrayKind, PointerKind, SliceKind:
		return holdsMap(*ty.Elem)
	case Struct:
		for _, f := range ty.Fields {
			if holdsMap(f.Type) {
				return true
			}
		}
	}
	return false
}

// holdsPointer reports whether a value of ty is a pointer, or a struct, an
// array, a slice or a map that holds one.
func holdsPointer(ty Type) bool {
	switch ty.Kind {
	case PointerKind:
		return true
	case ArrayKind, SliceKind, MapKind:
		return holdsPointer(*ty.Elem)
	case Struct:
		for _, f := range ty.Fields {
			if holdsPointer(f.Type) {
				return true
			}
		}
	}
	return false
}

// holdsSlice reports whether a value of ty is a slice or a struct or an
// array that holds one.
func holdsSlice(ty Type) bool {
	switch ty.Kind {
	case SliceKind:
		return true
	case ArrayKind, PointerKind:
		return holdsSlice(*ty.Elem)
	case Struct:
		for _, f := range ty.Fields {
			if holdsSlice(f.Type) {
				return true
			}
		}
	}
	return false
}

// structType reads a struct: each field is of a type that is read, and a
// struct of no fields, or one that holds itself, is not read.
func (r typeReader) structType(t types.Type, u *types.Struct, spell string) (ty Type, why string) {
	// An alias is the type it names: its fields would be read again without
	// end, and its key is that type's.
	t = types.Unalias(t)
	if n, ok := t.(*types.Named); ok {
		if r.open[n] {
			return Type{}, "a struct that holds itself is not read"
		}
		r.open[n] = true
		defer delete(r.open, n)
		if n.TypeArgs().Len() > 0 {
			return Type{}, "generics are not read"
		}
	}
	if u.NumFields() == 0 {
		return Type{}, "a struct with no fields is not read"
	}
	if zeroCells(t, maxWritten) > maxWritten {
		return Type{}, fmt.Sprintf("a struct of more than %d fields in all, counting those of the structs and arrays it holds, is not read", maxWritten)
	}
	out := Type{Kind: Struct, Go: spell, Key: types.TypeString(unaliased(t), nil)}
	held := false
	for f := range u.Fields() {
		ft, isModeled := r.modeled(f.Type())
		switch {
		case isModeled && held:
			return Type{}, "a struct with two fields that are interfaces that have a model is not read: whether they are one store is not known"
		case isModeled:
			held = true
		default:
			var why string
			if ft, why = r.of(f.Type()); why != "" {
				return Type{}, why
			}
			if HoldsModel(ft) {
				return Type{}, holderInside
			}
		}
		if ft.Kind == Error {
			return Type{}, "a struct with a field of type error is not read"
		}
		out.Fields = append(out.Fields, Field{Name: f.Name(), Type: ft, Tag: u.Tag(len(out.Fields)), Embedded: f.Embedded(), Exported: f.Exported()})
	}
	if hasMethods(t) && holdsSlice(out) {
		return Type{}, keepsSlice(spell)
	}
	if hasMethods(t) && holdsMap(out) {
		// The bridge keeps the Go value, and the map in it is Go's too.
		return Type{}, spell + " has methods and holds a map, which is not read: Go may change the map Whisker read"
	}
	return out, ""
}

// unaliased is t with every alias in it, the fields of a struct with no name
// too, the type it names, and every basic type spelled by its kind (byte is
// uint8), so that one Go type has one spelling. A defined type is itself.
//
// An embedded field is spelled as its name and its type apart, as Go tells
// two such fields apart: struct{ a.A } and struct{ b.A } are one type when
// both aliases name base.S, and struct{ base.S } is another, whose field is
// named S. Written as embedded, the field would be spelled by the alias, the
// one name both have; so it is written as a field that is not, of the type
// resolved, and its tag says it was embedded.
//
// An unexported field's name belongs to its package, as Go has it:
// struct{ n int } in package a and in package b are two types. Its tag holds
// the package's path.
//
// The tag of every field is written over, so that no tag in the source can
// spell what another field's is written as: a mark, embedded or not, then
// the package's path for an unexported field, a NUL, which no path holds,
// and the tag the source gave.
func unaliased(t types.Type) types.Type {
	t = types.Unalias(t)
	switch u := t.(type) {
	case *types.Basic:
		return types.Typ[u.Kind()]
	case *types.Pointer:
		return types.NewPointer(unaliased(u.Elem()))
	case *types.Slice:
		return types.NewSlice(unaliased(u.Elem()))
	case *types.Array:
		return types.NewArray(unaliased(u.Elem()), u.Len())
	case *types.Map:
		return types.NewMap(unaliased(u.Key()), unaliased(u.Elem()))
	case *types.Struct:
		fields := make([]*types.Var, u.NumFields())
		tags := make([]string, u.NumFields())
		for i := range fields {
			f := u.Field(i)
			fields[i] = types.NewField(f.Pos(), f.Pkg(), f.Name(), unaliased(f.Type()), false)
			mark, path := "f", ""
			if f.Embedded() {
				mark = "e"
			}
			if !f.Exported() && f.Pkg() != nil {
				path = f.Pkg().Path()
			}
			tags[i] = mark + path + "\x00" + u.Tag(i)
		}
		return types.NewStruct(fields, tags)
	}
	return t
}

// regexpType reports whether t is a type of the package regexp, or a pointer
// to one.
func regexpType(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "regexp"
}

package goreader

import "go/types"

// convertType gives the type that is read for t, or the reason it is not.
func convertType(t types.Type, word int) (typ Type, why string) {
	return typeReader{word: word, open: map[*types.Named]bool{}}.of(t)
}

// typeReader reads types. open holds the named structs being read, so that a
// struct that holds itself (through a pointer) is refused rather than read for
// ever.
type typeReader struct {
	word int
	open map[*types.Named]bool
}

func (r typeReader) of(t types.Type) (typ Type, why string) {
	if _, ok := t.(*types.TypeParam); ok {
		return Type{}, "generics are not read"
	}
	spell := types.TypeString(t, func(p *types.Package) string { return p.Name() })
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return r.basic(u, spell)
	case *types.Struct:
		return r.structType(t, u, spell)
	case *types.Pointer:
		// Only a struct is followed: a pointer type may point to itself
		// (type P *P), which would be read without end.
		if _, ok := u.Elem().Underlying().(*types.Struct); !ok {
			return Type{}, "a pointer to anything but a struct is not read"
		}
		el, why := r.of(u.Elem())
		if why != "" {
			return Type{}, why
		}
		if el.Kind != Struct || el.Pointer {
			return Type{}, "a pointer to anything but a struct is not read"
		}
		el.Pointer, el.Go = true, spell
		return el, ""
	case *types.Slice:
		return Type{}, "slices are not read"
	case *types.Array:
		return Type{}, "arrays are not read"
	case *types.Map:
		return Type{}, "maps are not read"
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
	case types.UntypedRune:
		return Type{}, "a rune is not read yet"
	case types.Int32:
		if u.Name() == "rune" {
			return Type{}, "a rune is not read yet"
		}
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
	out := Type{Kind: Struct, Go: spell, Key: types.TypeString(unaliased(t), nil)}
	for f := range u.Fields() {
		ft, why := r.of(f.Type())
		if why != "" {
			return Type{}, why
		}
		if ft.Kind == Error {
			return Type{}, "a struct with a field of type error is not read"
		}
		out.Fields = append(out.Fields, Field{Name: f.Name(), Type: ft})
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

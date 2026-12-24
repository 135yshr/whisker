package types

import "path"

// GoType is a type a Go package declares: url.URL, http.Response,
// time.Duration. It is nominal and neutral: the checker knows a package and a
// name, and asks for what is inside only when a program reaches for it, so a
// type that refers to itself (http.Response and http.Request) is never
// expanded.
//
// A pointer and a value of the type are the same GoType.
type GoType struct {
	// Pkg is the import path of the package ("net/url").
	Pkg string
	// PkgName is the name the package declares for itself ("url"), which is
	// how a type is written. Empty means the last element of Pkg.
	PkgName string
	// Name is the type's name as Go spells it ("URL").
	Name string
	// Repr is the type the runtime reads a value of this type as, when it is
	// not a value of Go's own kind: time.Duration is read as an int, time.Time
	// as a string, url.Values as a dict. A GoType with a Repr and its Repr are
	// compatible in both directions. Nil for a type read as a handle or a
	// record.
	Repr Type
	// Members finds the fields and methods of the type by name, on demand. Nil
	// when nothing is known of them.
	Members GoMembers
	// Pointee is set when this is a pointer to a plain number or text
	// (*int, *string): a value of its own, not the number or text it points at,
	// and nil (a ()) when it points at nothing. Pkg and Name are empty then, and
	// .deref() reads what it points at now.
	Pointee Type
	// PointeeGo is the Go type the pointer points at, as Go spells it (int,
	// int64, time.Duration). Pointee is what .deref() reads it as, which
	// several Go types share; two pointers are the same type only when this
	// agrees too.
	PointeeGo string
}

// GoMembers is how a GoType's fields and methods are found. It is lazy on
// purpose: nothing a member refers to is resolved until it is asked for.
type GoMembers interface {
	// Lookup finds the exported field or method named exactly name, as Go
	// spells it, promoted ones included. A method is found on a value as well
	// as on a pointer.
	Lookup(name string) (GoSelector, bool)
	// Names are the exported fields and methods, sorted.
	Names() []string
}

// GoAssigner is what a GoType's Members may also answer: whether a value of the
// type can be passed where dst is wanted, which for an interface is Go's own
// rule of assignability. It is how the checker accepts a strings.Reader where
// an io.Reader is wanted without knowing go/types.
type GoAssigner interface {
	AssignableTo(dst GoType) bool
}

// GoHolder is what a GoType's Members may also answer: the interfaces its
// fields are, each as GoParam.Iface spells it, once for each field, exported or
// not. A field of a struct in a field is not among them.
type GoHolder interface {
	Holds() []string
}

// GoErrorer is what a GoType's Members may also answer: whether a value of the
// type is a Go error, by Go's own rule (it, or a pointer to it, has the method
// Error() string). A named Go string type that is one is held as a String, but
// it goes where Go wants an error, as the bridge passes the Go value it holds.
type GoErrorer interface {
	IsError() bool
}

// MakesGoError reports whether a value of type src, put where a dst is
// wanted, would be a String that dst reads as a named Go string type that is
// an error, there or in the elements of a list, tuple or dict, or in what a
// function returns; or would be a function that takes such a type where one
// that takes a String is wanted, which a String would then be given. A String and such a type agree, but only a value held
// from Go is the error: a String in its place has no Go value behind it, and
// Go could not be handed it where it wants an error.
func MakesGoError(dst, src Type) bool {
	dst, src = Unwrap(dst), Unwrap(src)
	if src == nil || dst == nil {
		return false
	}
	if IsGoError(dst) {
		_, held := src.(GoType)
		_, isString := Peel(src).(StringType)
		return isString && !held
	}
	switch d := Peel(dst).(type) {
	case ListType:
		if s, ok := Peel(src).(ListType); ok {
			return MakesGoError(d.Elem, s.Elem)
		}
	case MapType:
		if s, ok := Peel(src).(MapType); ok {
			return MakesGoError(d.Val, s.Val)
		}
	case TupleType:
		if s, ok := Peel(src).(TupleType); ok && len(s.Elems) == len(d.Elems) {
			for i := range d.Elems {
				if MakesGoError(d.Elems[i], s.Elems[i]) {
					return true
				}
			}
		}
	case FuncType:
		// A parameter goes the other way: a function that takes such a type
		// must not stand where one that takes a String is wanted.
		if s, ok := Peel(src).(FuncType); ok {
			if len(s.Params) == len(d.Params) {
				for i := range d.Params {
					if MakesGoError(s.Params[i], d.Params[i]) {
						return true
					}
				}
			}
			return MakesGoError(d.Return, s.Return)
		}
	}
	return false
}

// IsGoError reports whether t is a Go type whose values are Go errors.
func IsGoError(t Type) bool {
	g, ok := Unwrap(t).(GoType)
	if !ok || g.Members == nil {
		return false
	}
	e, ok := g.Members.(GoErrorer)
	return ok && e.IsError()
}

// GoSelector is a field or a method of a GoType.
type GoSelector struct {
	// Kind is GoFieldMember or GoMethodMember.
	Kind GoMemberKind
	// Name is the member's name as Go spells it.
	Name string
	// Type is the type of a field. It is nil for a method, which has Func.
	Type Type
	// Func is the signature of a method, receiver left out; nil for a field,
	// and for a method that is not checked (a generic one).
	Func *GoFunc
}

func (g GoType) pkgName() string {
	if g.PkgName != "" {
		return g.PkgName
	}
	return path.Base(g.Pkg)
}

func (g GoType) String() string {
	if IsHeldError(g) {
		return "error"
	}
	if g.Pointee != nil {
		return "*" + g.Pointee.String()
	}
	return g.pkgName() + "." + g.Name
}

// Equals is the package and the name; neither Repr nor Members matter. A type
// that has a Repr also equals what it is read as.
func (g GoType) Equals(t Type) bool {
	if o, ok := Unwrap(t).(GoType); ok {
		if g.Pointee != nil || o.Pointee != nil {
			return g.Pointee != nil && o.Pointee != nil && g.PointeeGo == o.PointeeGo && g.Pointee.Equals(o.Pointee)
		}
		return g.Pkg == o.Pkg && g.Name == o.Name
	}
	if stringForGoError(g, t) {
		return false
	}
	return g.Repr != nil && Peel(g.Repr).Equals(t)
}

// Join is the type that values of a and of b both fit, or nil: the one that
// the other goes into, and for tuples and lists, the join of each part. A
// String and a named Go string type that is an error join as a String, so
// that a list of both does not say its String is an error.
func Join(a, b Type) Type {
	switch {
	case a == nil || IsAny(a):
		return a
	case b == nil || IsAny(b):
		return b
	case a.Equals(b):
		return a
	case b.Equals(a):
		return b
	}
	switch x := Peel(a).(type) {
	case TupleType:
		y, ok := Peel(b).(TupleType)
		if !ok || len(x.Elems) != len(y.Elems) {
			return nil
		}
		elems := make([]Type, len(x.Elems))
		for i := range x.Elems {
			if elems[i] = Join(x.Elems[i], y.Elems[i]); elems[i] == nil {
				return nil
			}
		}
		return TupleType{Elems: elems}
	case ListType:
		y, ok := Peel(b).(ListType)
		if !ok {
			return nil
		}
		if el := Join(x.Elem, y.Elem); el != nil {
			return ListType{Elem: el}
		}
	}
	return nil
}

// stringForGoError reports whether t is a String, not a value of a Go type,
// put where dst, a named Go string type that is an error, is wanted. The two
// agree one way only: such a value is read as a String and goes where one is
// wanted, but a String has no Go value behind it, so it is no error and Go
// could not be handed it as one.
func stringForGoError(dst, t Type) bool {
	if !IsGoError(dst) {
		return false
	}
	if _, held := Unwrap(t).(GoType); held {
		return false
	}
	_, isString := Peel(t).(StringType)
	return isString
}

// Peel is Unwrap, and also reads a GoType that has a Repr as the type it is
// read as. The types that Equals compares through it, so that a
// time.Duration and an int agree in whichever place they meet, however deep.
func Peel(t Type) Type {
	for {
		t = Unwrap(t)
		g, ok := t.(GoType)
		if !ok || g.Repr == nil {
			return t
		}
		t = g.Repr
	}
}

// HeldError is the type of a Go error held from Go: the Err of a call whose
// last result is an error, and a sentinel error of the module (pkg.errX). It
// is read as a String, its message, and goes wherever a String goes; but it
// keeps the Go error it was read out of, so it goes where Go wants an error
// as that error, and == with a sentinel compares the two with errors.Is.
// A String is not one: it has no Go error behind it.
var HeldError Type = GoType{Pkg: "error", PkgName: "go", Name: "error", Repr: StringType{}, Members: heldErrorMembers{}}

// IsHeldError reports whether t is HeldError.
func IsHeldError(t Type) bool {
	g, ok := Unwrap(t).(GoType)
	return ok && g.Pointee == nil && g.Pkg == "error" && g.PkgName == "go" && g.Name == "error"
}

// heldErrorMembers are the members of HeldError: none that a program reads,
// and it is a Go error.
type heldErrorMembers struct{}

func (heldErrorMembers) Lookup(string) (GoSelector, bool) { return GoSelector{}, false }
func (heldErrorMembers) Names() []string                  { return nil }
func (heldErrorMembers) IsError() bool                    { return true }

package leanexport

import (
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// Def is a definition the file holds, as `prove` needs it to evaluate the
// definition in Lean and to run what it was written from in Go: its name in
// the file, what it was written from, the shape of each parameter and of its
// value, and whether it gives an Except.
type Def struct {
	// Name is the definition's name inside the file's namespace, as the file
	// writes it: lib.Clamp, half, «end».
	Name string
	// Func is the Whisker function it was written from, and Go the Go
	// function; one of them is set.
	Func *ast.FuncStmt
	Go   *goreader.Func
	// Params are its parameters, in order.
	Params []DefParam
	// Result is the shape of its value: of what .ok holds when Except is set.
	// ResultType is the type of its value as the checker has it, a Whisker
	// function's.
	Result     Shape
	ResultType types.Type
	// Except says that it gives `Except Defect T`.
	Except bool
	// Run says that it gives `Run T`, which is none where it does not end
	// and else what Except gives: Except is set too. It is not Recursive, and
	// its loops are not OpenLoops: no termination proof is asked for.
	Run bool
	// Recursive says that it calls itself, or is one of definitions that call
	// each other: Lean must be shown that it terminates.
	Recursive bool
	// Loops are the definitions of a Go function's loops, in order: the file
	// writes each apart (lib.Printable.loop1), as part of the function's
	// text, not as a definition of the program of its own.
	Loops []string
	// OpenLoops are those of Loops that call themselves with no termination
	// proof written under them, loops with only a condition: Lean must be
	// shown that they terminate, as a recursive definition must.
	OpenLoops []string
	// Tables are the definitions of the Go package variables it and its
	// loops use (see gotable.go), which are part of its text too.
	Tables []string
	// Requires is the definition of the function's requires clauses, which a
	// call of it checks, when the file writes one: part of the function's
	// text, not a definition of the program of its own.
	Requires string
}

// DefParam is a parameter of a definition: its name in Go or Whisker, and its
// type as the checker or the Go reader has it, with its shape in Lean.
type DefParam struct {
	Name   string
	Type   types.Type    // a Whisker function's
	GoType goreader.Type // a Go function's
	Shape  Shape
}

// ShapeKind is the kind of a Lean type a definition takes or gives.
type ShapeKind int

// The kinds of shape.
const (
	// ShapeUnknown is a type whose shape is not said here.
	ShapeUnknown ShapeKind = iota
	// ShapeInt is Lean's Int (a Whisker Int), ShapeNat its Nat (a Whisker
	// UInt), and ShapeSigned and ShapeUnsigned Lean's IntN and UIntN of a Go
	// integer of Bits bits.
	ShapeInt
	ShapeNat
	ShapeSigned
	ShapeUnsigned
	ShapeBool
	ShapeFloat
	// ShapeBytes is the file's Bytes, a List UInt8: a string.
	ShapeBytes
	// ShapeError is the file's GoError, named Name, whose constructors but nil
	// are Errors.
	ShapeError
	// ShapeList is a List of Elems[0], and ShapeTuple a product of Elems.
	ShapeList
	ShapeTuple
	// ShapeStruct is a structure, Name in the file's namespace, with Fields: a
	// record or a new type of Whisker's, or a struct of Go.
	ShapeStruct
	// ShapeOption is an Option of Elems[0]: a Go pointer.
	ShapeOption
	// ShapeSum is an inductive type with Variants: a sum type of the
	// program's, Result, or Whisker's Option, which is Lean's.
	ShapeSum
	// ShapeMap is a Go map as the file writes it: nil, or its entries sorted
	// by key, each a string and a value of Elems[0].
	ShapeMap
	// ShapeDict is a Whisker.Dict of values of Elems[0].
	ShapeDict
	// ShapeRune is Lean's Int32 of a Whisker Rune, any int32 (a Go rune's
	// shape is ShapeSigned of 32 bits).
	ShapeRune
)

// Shape is a Lean type a definition takes or gives, taken apart.
type Shape struct {
	Kind   ShapeKind
	Bits   int
	Elems  []Shape
	Name   string
	Fields []ShapeField
	// Args are the type arguments of a generic structure or sum type.
	Args []Shape
	// Type is the name the program's values of a Whisker structure or sum
	// type carry at run time, "" for a struct of Go.
	Type     string
	Variants []ShapeVariant
	// Errors are the constructors of a ShapeError but nil.
	Errors []ErrorCtor
	// Lean is the type as the file writes it, inside its namespace.
	Lean string
}

// ShapeField is a field of a structure or of a variant: its name in Lean, its
// name in the program, and its shape.
type ShapeField struct {
	Name   string
	Source string
	Shape  Shape
}

// ErrorCtor is a constructor of GoError: its name inside GoError, and the key
// of the sentinel error it is, its import path and name. One with no key is of
// an error a function makes, whose message is its argument after Before
// others.
type ErrorCtor struct {
	Name, Key string
	Before    int
}

// ShapeVariant is a variant of a sum type: the name its values carry at run
// time, the name a program writes it by, its constructor in Lean (inside the
// file's namespace, but for Lean's own Option), and its fields in order.
type ShapeVariant struct {
	Type, Name, Ctor string
	Fields           []ShapeField
}

// defOf describes the definition n the file holds, which b is the body of.
func (e *exporter) defOf(n string, b *body, recursive bool) Def {
	d := Def{Name: n, Except: b.monadic, Run: b.run, Recursive: recursive, Loops: e.goLoops[n]}
	for _, l := range d.Loops {
		if e.openLoops[l] {
			d.OpenLoops = append(d.OpenLoops, l)
		}
	}
	if !b.goDef {
		d.Name = name(n)
		d.Func = e.funcs[n]
		ft := e.info.FuncTypes[n]
		for i, p := range b.params {
			dp := DefParam{Name: p.name, Type: p.src}
			if i < len(ft.Params) {
				dp.Shape = e.shapeOf(ft.Params[i])
			}
			d.Params = append(d.Params, dp)
		}
		d.Result, d.ResultType = e.shapeOf(ft.Return), ft.Return
		return d
	}
	for _, g := range e.goOrder {
		if g.name == n && g.f != nil {
			d.Go = g.f
			break
		}
	}
	if d.Go != nil {
		for _, p := range d.Go.Params {
			d.Params = append(d.Params, DefParam{Name: p.Name, GoType: p.Type, Shape: e.goShapeOf(p.Type)})
		}
		switch len(d.Go.Results) {
		case 0:
		case 1:
			d.Result = e.goShapeOf(d.Go.Results[0].Type)
		default:
			d.Result = e.goResultShape(d.Go.Results)
		}
	}
	return d
}

// goResultShape is the shape of what a Go function of several results gives,
// their tuple, unknown where that of one is.
func (e *exporter) goResultShape(results []goreader.Param) Shape {
	s := Shape{Kind: ShapeTuple}
	parts := make([]string, len(results))
	for i, r := range results {
		el := e.goShapeOf(r.Type)
		if el.Kind == ShapeUnknown {
			return Shape{}
		}
		s.Elems, parts[i] = append(s.Elems, el), el.Lean
	}
	s.Lean = strings.Join(parts, " × ")
	return s
}

// errorShapes gives each shape of a Go error in s the constructors of the
// file's GoError, which are all known only once every definition is written.
func (e *exporter) errorShapes(s *Shape, ctors []ErrorCtor) {
	if s.Kind == ShapeError {
		s.Errors = ctors
	}
	for i := range s.Elems {
		e.errorShapes(&s.Elems[i], ctors)
	}
}

// errorCtors are the constructors of GoError but nil: those of the errors a
// function makes, where made and parsed say the file has them, and of the
// sentinels.
func (e *exporter) errorCtors(made, parsed bool) []ErrorCtor {
	var out []ErrorCtor
	if made {
		out = append(out, ErrorCtor{Name: madeCtor, Before: 0})
	}
	if parsed {
		out = append(out, ErrorCtor{Name: parseCtor, Before: 1})
	}
	for _, s := range e.sentinels {
		out = append(out, ErrorCtor{Name: s.name, Key: s.key})
	}
	return out
}

// maxShapeParts is the most types a shape is taken apart into: a type that
// holds another twice, which holds another twice, and so on, holds
// exponentially many, and its shape is not said.
const maxShapeParts = 1000

// shapeOf takes a Whisker type apart as leanType writes it. The shape of a
// type any part of which has none is unknown.
func (e *exporter) shapeOf(t types.Type) Shape {
	left := maxShapeParts
	s, ok := e.takeShape(t, &left)
	if !ok {
		return Shape{}
	}
	return s
}

func (e *exporter) takeShape(t types.Type, left *int) (Shape, bool) {
	*left--
	lean, why := e.leanType(t)
	if why != "" || *left < 0 {
		return Shape{}, false
	}
	s := Shape{Lean: lean}
	ok := true
	take := func(part types.Type) Shape {
		p, taken := e.takeShape(part, left)
		ok = ok && taken
		return p
	}
	switch tt := types.Unwrap(t).(type) {
	case types.IntType:
		s.Kind = ShapeInt
	case types.UIntType:
		s.Kind = ShapeNat
	case types.BoolType:
		s.Kind = ShapeBool
	case types.RuneType:
		s.Kind = ShapeRune
	case types.FloatType:
		s.Kind = ShapeFloat
	case types.StringType:
		s.Kind = ShapeBytes
	case types.ListType:
		s.Kind, s.Elems = ShapeList, []Shape{take(tt.Elem)}
	case types.MapType:
		s.Kind, s.Elems = ShapeDict, []Shape{take(tt.Val)}
	case types.TupleType:
		s.Kind = ShapeTuple
		for _, el := range tt.Elems {
			s.Elems = append(s.Elems, take(el))
		}
	case types.StructType, types.SumType, types.NewType:
		key, args, _ := e.dataKey(tt)
		d := e.dataOf(key)
		s.Name, s.Type = e.typeName(key), key
		for _, a := range args {
			s.Args = append(s.Args, take(a))
		}
		fields := func(variant int) []ShapeField {
			var out []ShapeField
			for _, f := range e.fieldsOf(d, variant, args) {
				out = append(out, ShapeField{Name: name(f.Name), Source: f.Name, Shape: take(f.Type)})
			}
			return out
		}
		if d.kind != sumKind {
			s.Kind, s.Fields = ShapeStruct, fields(0)
			break
		}
		s.Kind = ShapeSum
		for i, v := range d.variants {
			s.Variants = append(s.Variants, ShapeVariant{Type: v.Name, Name: prelude.Shared(v.Name), Ctor: e.ctorName(d, v.Name), Fields: fields(i)})
		}
	case types.GoType:
		if st, found := e.goStructs[tt.Pkg+"."+tt.Name]; found {
			return e.takeGoShape(st.t, left)
		}
		return Shape{}, false
	default:
		return Shape{}, false
	}
	return s, ok
}

// goShapeOf takes a Go type apart as goType writes it.
func (e *exporter) goShapeOf(t goreader.Type) Shape {
	left := maxShapeParts
	s, ok := e.takeGoShape(t, &left)
	if !ok {
		return Shape{}
	}
	return s
}

func (e *exporter) takeGoShape(t goreader.Type, left *int) (Shape, bool) {
	*left--
	lean, err := e.goType(t)
	if err != nil || *left < 0 {
		return Shape{}, false
	}
	s := Shape{Lean: lean}
	ok := true
	take := func(part goreader.Type) Shape {
		p, taken := e.takeGoShape(part, left)
		ok = ok && taken
		return p
	}
	switch t.Kind {
	case goreader.Int:
		s.Kind, s.Bits = ShapeUnsigned, t.Bits
		if t.Signed {
			s.Kind = ShapeSigned
		}
	case goreader.UInt:
		s.Kind, s.Bits = ShapeUnsigned, 64
	case goreader.Bool:
		s.Kind = ShapeBool
	case goreader.String:
		s.Kind = ShapeBytes
	case goreader.Error:
		s.Kind, s.Name = ShapeError, e.goErrorName
	case goreader.Struct:
		st := e.goStructOf(t)
		s.Kind, s.Name = ShapeStruct, st.name
		for _, f := range t.Fields {
			s.Fields = append(s.Fields, ShapeField{Name: goIdent(f.Name), Source: f.Name, Shape: take(f.Type)})
		}
	case goreader.PointerKind:
		s.Kind, s.Elems = ShapeOption, []Shape{take(*t.Elem)}
	case goreader.SliceKind, goreader.ArrayKind:
		s.Kind, s.Elems = ShapeList, []Shape{take(*t.Elem)}
	case goreader.MapKind:
		s.Kind, s.Elems = ShapeMap, []Shape{take(*t.Elem)}
	default:
		return Shape{}, false
	}
	return s, ok
}

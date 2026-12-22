package leanexport

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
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
	// Recursive says that it calls itself, or is one of definitions that call
	// each other: Lean must be shown that it terminates.
	Recursive bool
	// Loops are the definitions of a Go function's loops, in order: the file
	// writes each apart (lib.Printable.loop1), as part of the function's
	// text, not as a definition of the program of its own.
	Loops []string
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
	// ShapeList is a List of Elems[0], and ShapeTuple a product of Elems.
	ShapeList
	ShapeTuple
	// ShapeStruct is a structure, Name in the file's namespace, with Fields.
	ShapeStruct
	// ShapeOption is an Option of Elems[0]: a Go pointer.
	ShapeOption
)

// Shape is a Lean type a definition takes or gives, taken apart.
type Shape struct {
	Kind   ShapeKind
	Bits   int
	Elems  []Shape
	Name   string
	Fields []ShapeField
	// Lean is the type as the file writes it, inside its namespace.
	Lean string
}

// ShapeField is a field of a structure: its name in Lean and its shape.
type ShapeField struct {
	Name  string
	Shape Shape
}

// defOf describes the definition n the file holds, which b is the body of.
func (e *exporter) defOf(n string, b *body, recursive bool) Def {
	d := Def{Name: n, Except: b.monadic, Recursive: recursive, Loops: e.goLoops[n]}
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
		if len(d.Go.Results) == 1 {
			d.Result = e.goShapeOf(d.Go.Results[0].Type)
		}
	}
	return d
}

// shapeOf takes a Whisker type apart as leanType writes it.
func (e *exporter) shapeOf(t types.Type) Shape {
	lean, why := e.leanType(t)
	if why != "" {
		return Shape{}
	}
	s := Shape{Lean: lean}
	switch tt := types.Unwrap(t).(type) {
	case types.IntType:
		s.Kind = ShapeInt
	case types.UIntType:
		s.Kind = ShapeNat
	case types.BoolType:
		s.Kind = ShapeBool
	case types.FloatType:
		s.Kind = ShapeFloat
	case types.StringType:
		s.Kind = ShapeBytes
	case types.ListType:
		s.Kind, s.Elems = ShapeList, []Shape{e.shapeOf(tt.Elem)}
	case types.TupleType:
		s.Kind = ShapeTuple
		for _, el := range tt.Elems {
			s.Elems = append(s.Elems, e.shapeOf(el))
		}
	case types.GoType:
		if st, ok := e.goStructs[tt.Pkg+"."+tt.Name]; ok {
			return e.goShapeOf(st.t)
		}
		return Shape{}
	}
	return s
}

// goShapeOf takes a Go type apart as goType writes it.
func (e *exporter) goShapeOf(t goreader.Type) Shape {
	lean, err := e.goType(t)
	if err != nil {
		return Shape{}
	}
	s := Shape{Lean: lean}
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
	case goreader.Struct:
		st := e.goStructOf(t)
		s.Kind, s.Name = ShapeStruct, st.name
		for _, f := range t.Fields {
			s.Fields = append(s.Fields, ShapeField{Name: goIdent(f.Name), Shape: e.goShapeOf(f.Type)})
		}
	case goreader.PointerKind:
		s.Kind, s.Elems = ShapeOption, []Shape{e.goShapeOf(*t.Elem)}
	default:
		return Shape{}
	}
	return s
}

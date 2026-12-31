package compiler

import (
	goast "go/ast"
	"go/parser"
	"testing"

	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/suggest"
)

func TestWhatOneFileMakesOfValuesAndRowsIsBounded(t *testing.T) {
	text, err := parser.ParseExpr(`[]string{"x","x","x","x","x","x","x","x","x","x"}`)
	if err != nil {
		t.Fatal(err)
	}
	// Each name stands for a list of ten of the one before.
	scope := &seedScope{file: "a_test.go", locals: map[string]goast.Expr{"a": text}}
	shape := &compare.Shape{Kind: compare.ShapeSlice, Elem: &compare.Shape{Kind: compare.ShapePlain, Plain: suggest.Type{Kind: suggest.String}}}
	before := "a"
	for _, name := range []string{"b", "c", "d", "e", "f", "g"} {
		ten := &goast.CompositeLit{}
		for range 10 {
			ten.Elts = append(ten.Elts, &goast.Ident{Name: before})
		}
		scope.locals[name], before = ten, name
		shape = &compare.Shape{Kind: compare.ShapeSlice, Elem: shape}
	}
	s := &Seeds{rows: map[string][]seedRow{}, built: map[string]int{}, listed: map[string]int{}}
	if _, ok := s.shaped(&goast.Ident{Name: "g"}, scope, shape, 0); ok {
		t.Error("a value of ten million texts was made")
	}
	if n := s.built["a_test.go"]; n > maxBuilt {
		t.Errorf("%d parts made", n)
	}

	rows := make([]seedRow, 1000)
	for range 1000 {
		s.table("F", "b_test.go", rows)
	}
	if n := len(s.rows["F"]); n != maxRows {
		t.Errorf("%d rows", n)
	}
}

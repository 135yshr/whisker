package leanexport_test

import (
	"strconv"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// shapeText writes a shape as a short text for a test to compare: its kind,
// then what it holds.
func shapeText(s leanexport.Shape) string {
	kinds := map[leanexport.ShapeKind]string{
		leanexport.ShapeUnknown: "?", leanexport.ShapeInt: "Int", leanexport.ShapeNat: "Nat",
		leanexport.ShapeSigned: "Int", leanexport.ShapeUnsigned: "UInt", leanexport.ShapeBool: "Bool",
		leanexport.ShapeFloat: "Float", leanexport.ShapeBytes: "Bytes", leanexport.ShapeList: "List",
		leanexport.ShapeTuple: "Tuple", leanexport.ShapeStruct: "Struct", leanexport.ShapeOption: "Option", leanexport.ShapeDict: "Dict",
	}
	out := kinds[s.Kind]
	if s.Bits > 0 {
		out += "/" + strconv.Itoa(s.Bits)
	}
	if s.Name != "" {
		out += " " + s.Name
	}
	parts := ""
	for _, el := range s.Elems {
		parts += " " + shapeText(el)
	}
	for _, f := range s.Fields {
		parts += " " + f.Name + ":" + shapeText(f.Shape)
	}
	if parts != "" {
		out += "(" + parts[1:] + ")"
	}
	return out
}

// The export says, of each definition it writes, what it was written from,
// the shape of each parameter and of its value, whether it gives an Except,
// and whether Lean must be shown that it terminates; in the order of the file.
func TestEachDefinitionIsDescribed(t *testing.T) {
	t.Parallel()
	r := export(t, "fn countdown(n Int) Int\n  ensures result == 0\n{\n  if n <= 0 { 0 } else { countdown(n - 1) }\n}\n\n"+
		"fn pair(s String, xs List[(UInt, Bool)], x Float) (String, List[(UInt, Bool)], Float) {\n  (s, xs, x)\n}\n", withTheorems)
	if len(r.Defs) != 2 {
		t.Fatalf("defs: %+v", r.Defs)
	}
	cd, pair := r.Defs[0], r.Defs[1]
	if cd.Name != "countdown" || cd.Func == nil || cd.Go != nil || !cd.Except || !cd.Recursive {
		t.Errorf("countdown: %+v", cd)
	}
	if len(cd.Params) != 1 || cd.Params[0].Name != "n" || shapeText(cd.Params[0].Shape) != "Int" || cd.Params[0].Shape.Lean != "Int" || shapeText(cd.Result) != "Int" {
		t.Errorf("countdown: %+v", cd)
	}
	if pair.Name != "pair" || pair.Except || pair.Recursive || len(pair.Params) != 3 {
		t.Fatalf("pair: %+v", pair)
	}
	for i, want := range []string{"Bytes", "List(Tuple(Nat Bool))", "Float"} {
		if got := shapeText(pair.Params[i].Shape); got != want {
			t.Errorf("pair parameter %s: %s, want %s", pair.Params[i].Name, got, want)
		}
	}
	if got := shapeText(pair.Result); got != "Tuple(Bytes List(Tuple(Nat Bool)) Float)" {
		t.Errorf("pair result: %s", got)
	}
}

// The definition a Go loop is written as is the file's own, not a function of
// the program: it is not described, and the function it is written for is,
// as the one that is compared with Go.
func TestTheDefinitionOfAGoLoopIsNotDescribed(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Printable(s string) bool {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] < 0x21 || s[i] > 0x7e {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}\n",
		"fn printable(s String) Bool {\n  lib.printable(s)\n}\n")
	var names []string
	for _, d := range r.Defs {
		names = append(names, d.Name)
	}
	if len(r.Defs) != 2 || r.Defs[0].Name != "lib.Printable" || r.Defs[0].Go == nil || r.Defs[1].Name != "printable" {
		t.Fatalf("defs %v (skipped %v)", names, r.Skipped)
	}
	if got := shapeText(r.Defs[0].Params[0].Shape) + " " + shapeText(r.Defs[0].Result); got != "Bytes Bool" {
		t.Errorf("lib.Printable: %s", got)
	}
}

// A Go function's definition says the Go function and Go's own widths, a
// struct the structure of its fields, and a pointer an Option.
func TestAGoFunctionsDefinitionIsDescribed(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Point struct {\n\tX int16\n\tName *string\n}\n\nfunc Move(p Point, by uint8) int16 {\n\tif p.Name == nil {\n\t\treturn 0\n\t}\n\treturn p.X + int16(by)\n}\n",
		"fn move(p lib.Point) Int {\n  lib.move(p, 1)\n}\n")
	var move *leanexport.Def
	for i := range r.Defs {
		if r.Defs[i].Name == "lib.Move" {
			move = &r.Defs[i]
		}
	}
	if move == nil {
		t.Fatalf("no lib.Move in %+v (skipped %v)", r.Defs, r.Skipped)
	}
	if move.Go == nil || move.Func != nil || move.Go.Qualified != "lib.Move" || len(move.Params) != 2 {
		t.Fatalf("lib.Move: %+v", move)
	}
	if got := shapeText(move.Params[0].Shape); got != "Struct lib.Point(X:Int/16 Name:Option(Bytes))" {
		t.Errorf("p: %s", got)
	}
	if got := shapeText(move.Params[1].Shape); got != "UInt/8" {
		t.Errorf("by: %s", got)
	}
	if got := shapeText(move.Result); got != "Int/16" {
		t.Errorf("result: %s", got)
	}
}

// The export says, of each theorem it writes, its name in the file and the
// function and clause it states, whether it is named by its position or by
// the clause's requirement ID.
func TestEachTheoremNamesItsFunction(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(x Int) Int\n  ensures result <= x\n  ensures \"HALF-2\": result >= 0\n{\n  x / 2\n}\n\n"+
		"fn inc(n Int) Int\n  requires n < 100\n  ensures result > n\n{\n  n + 1\n}\n", withTheorems)
	want := []struct {
		name, fn string
		clause   int
	}{{"half_ensures_1", "half", 0}, {"HALF_2", "half", 1}, {"inc_ensures_1", "inc", 0}}
	if len(r.Theorems) != len(want) {
		t.Fatalf("theorems: %+v", r.Theorems)
	}
	for i, w := range want {
		got := r.Theorems[i]
		if got.Name != w.name || got.Func == nil || got.Func.Name != w.fn || got.Clause != w.clause {
			t.Errorf("theorem %d: %+v, want %+v", i, got, w)
		}
	}
}

// The export says of each theorem whether its own clause can stop, so that
// its statement is that the clause gives `.ok true`: a clause that divides by
// a parameter can, whether or not the function can, and one that does not
// cannot, even of a function that can stop.
func TestEachTheoremSaysWhetherItsClauseCanStop(t *testing.T) {
	t.Parallel()
	r := export(t, "fn keep(x Int, d Int) Int\n  ensures result / d == x / d\n  ensures result == x\n{\n  x\n}\n\n"+
		"fn half(x Int, y Int) Int\n  ensures result == x / y\n  ensures result <= x || result > x\n{\n  x / y\n}\n", withTheorems)
	want := map[string]bool{"keep_ensures_1": true, "keep_ensures_2": false, "half_ensures_1": true, "half_ensures_2": false}
	if len(r.Theorems) != len(want) {
		t.Fatalf("theorems: %+v", r.Theorems)
	}
	for _, got := range r.Theorems {
		if got.Stops != want[got.Name] {
			t.Errorf("%s: Stops %v", got.Name, got.Stops)
		}
	}
}

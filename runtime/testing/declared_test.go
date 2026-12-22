package rttesting

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// The declarations the tests generate from, as the code generator describes a
// program's types: a record, a sum, a recursive sum, a generic record, a
// newtype, and the predeclared Option and Result at the arguments used.
func declareTestTypes() {
	Declare(
		TypeDecl{Name: "Point", Type: "Point", Fields: []Field{{Name: "x", Type: "int"}, {Name: "label", Type: "string"}}},
		TypeDecl{Name: "Shape", Type: "Shape", Variants: []Variant{
			{Name: "Rect", Fields: []Field{{Name: "w", Type: "float"}, {Name: "h", Type: "float"}}},
			{Name: "Circle", Fields: []Field{{Name: "r", Type: "float"}}},
			{Name: "Dot"},
		}},
		TypeDecl{Name: "Tree", Type: "Tree", Variants: []Variant{
			{Name: "Node", Fields: []Field{{Name: "l", Type: "Tree"}, {Name: "v", Type: "int"}, {Name: "r", Type: "Tree"}}},
			{Name: "Leaf"},
		}},
		TypeDecl{Name: "Pair[int, string]", Type: "Pair", Fields: []Field{{Name: "first", Type: "int"}, {Name: "second", Type: "string"}}},
		TypeDecl{Name: "Age", Type: "Age", Fields: []Field{{Name: "value", Type: "int"}}},
		TypeDecl{Name: "__Option[int]", Type: "__Option", Variants: []Variant{
			{Name: "__Some", Fields: []Field{{Name: "value", Type: "int"}}},
			{Name: "__None"},
		}},
		TypeDecl{Name: "__Result[int, string]", Type: "__Result", Variants: []Variant{
			{Name: "__Ok", Fields: []Field{{Name: "value", Type: "int"}}},
			{Name: "__Err", Fields: []Field{{Name: "error", Type: "string"}}},
		}},
		TypeDecl{Name: "Endless", Type: "Endless", Fields: []Field{{Name: "next", Type: "Endless"}}},
	)
}

func asStruct(t *testing.T, v rt.Value) *rt.Struct {
	t.Helper()
	k, ok := v.(*rt.Struct)
	if !ok {
		t.Fatalf("%v is a %T, not a struct", v, v)
	}
	return k
}

// A record is generated field by field, each field by the generator of its
// type, and the first value has every field at its first edge.
func TestGenRecordFieldByField(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	vs := genN(t, "Point", 7, 100)
	first := asStruct(t, vs[0])
	if first.TypeName != "Point" || first.Sum != "" || strings.Join(first.FieldNames, ",") != "x,label" {
		t.Fatalf("first = %#v", first)
	}
	if x := first.Fields["x"].(*rt.Int).Val; x != 0 {
		t.Errorf("first x = %d, want the edge 0", x)
	}
	seen := map[int64]bool{}
	for _, v := range vs {
		k := asStruct(t, v)
		seen[k.Fields["x"].(*rt.Int).Val] = true
		if _, ok := k.Fields["label"].(*rt.String); !ok {
			t.Fatalf("label is %T", k.Fields["label"])
		}
	}
	for _, e := range []int64{0, -1, 1} {
		if !seen[e] {
			t.Errorf("x never met the edge %d", e)
		}
	}
}

// A generic record is declared at its arguments, and a newtype is a record of
// one field, value.
func TestGenGenericRecordAndNewtype(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	p := asStruct(t, genN(t, "Pair[int, string]", 7, 1)[0])
	if p.TypeName != "Pair" || p.Fields["second"].Type() != "String" {
		t.Errorf("pair = %v", p)
	}
	a := asStruct(t, genN(t, "Age", 7, 1)[0])
	if a.TypeName != "Age" || a.Fields["value"].Type() != "Int" {
		t.Errorf("age = %v", a)
	}
}

// A sum picks a variant, then its values. The variants with fewer values
// come first, so the first value is the one with none; every variant is met.
func TestGenSumVariantThenValues(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	vs := genN(t, "Shape", 7, 100)
	if k := asStruct(t, vs[0]); k.TypeName != "Dot" || k.Sum != "Shape" {
		t.Errorf("first = %v, want Dot", vs[0])
	}
	if k := asStruct(t, vs[1]); k.TypeName != "Circle" {
		t.Errorf("second = %v, want a Circle", vs[1])
	}
	seen := map[string]bool{}
	for _, v := range vs {
		k := asStruct(t, v)
		seen[k.TypeName] = true
		if len(k.FieldNames) != len(k.Fields) {
			t.Fatalf("%v: fields %v", k, k.Fields)
		}
	}
	for _, name := range []string{"Rect", "Circle", "Dot"} {
		if !seen[name] {
			t.Errorf("variant %s never generated", name)
		}
	}
}

// Option starts at None and then holds each edge of its type: Some(0),
// Some(-1), ...; Result holds an Ok and an Err.
func TestGenOptionAndResultEdges(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	got := strs(genN(t, "__Option[int]", 7, 3))
	if strings.Join(got, " ") != "None Some(0) Some(-1)" {
		t.Errorf("Option[Int] begins %v", got)
	}
	var ok, err bool
	for _, v := range genN(t, "__Result[int, string]", 7, 20) {
		k := asStruct(t, v)
		ok = ok || k.TypeName == rt.VariantOk
		err = err || k.TypeName == rt.VariantErr
	}
	if !ok || !err {
		t.Errorf("ok=%v err=%v", ok, err)
	}
}

// A sum walks through every edge of each variant's values, in the order of
// the variants, before it draws: Option[Int] meets the largest Int too, and in
// Rect(w, h) each of w and h meets each edge of Float.
func TestGenSumMeetsEveryEdgeFirst(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	got := strs(genN(t, "__Option[int]", 7, 6))
	if want := "None Some(0) Some(-1) Some(1) Some(-9223372036854775808) Some(9223372036854775807)"; strings.Join(got, " ") != want {
		t.Errorf("Option[Int] begins %v, want %s", got, want)
	}
	g, _ := GenFor("__Option[int]")
	if g.Edges != 6 {
		t.Errorf("Option[Int] has %d edges, want 6", g.Edges)
	}
	shapes, _ := GenFor("Shape")
	if shapes.Edges != 7 {
		t.Errorf("Shape has %d edges, want 7", shapes.Edges)
	}
	order := []string{}
	w, h := map[float64]bool{}, map[float64]bool{}
	for _, v := range genN(t, "Shape", 7, shapes.Edges) {
		k := asStruct(t, v)
		order = append(order, k.TypeName)
		if k.TypeName == "Rect" {
			w[k.Fields["w"].(*rt.Float).Val] = true
			h[k.Fields["h"].(*rt.Float).Val] = true
		}
	}
	if want := "Dot Circle Rect Circle Rect Circle Rect"; strings.Join(order, " ") != want {
		t.Errorf("Shape's variants go %v, want %s", order, want)
	}
	for _, e := range []float64{0, 1, -1} {
		if !w[e] || !h[e] {
			t.Errorf("Rect does not meet %v in both w %v and h %v", e, w, h)
		}
	}
}

// A record made once and met again keeps its edges: in a sum whose variants
// both hold it, each variant walks through every edge of its Int.
func TestGenSumMeetsTheEdgesOfARecordMetTwice(t *testing.T) {
	t.Parallel()
	Declare(
		TypeDecl{Name: "IntBox", Type: "IntBox", Fields: []Field{{Name: "value", Type: "int"}}},
		TypeDecl{Name: "Choice", Type: "Choice", Variants: []Variant{
			{Name: "Left", Fields: []Field{{Name: "box", Type: "IntBox"}}},
			{Name: "Right", Fields: []Field{{Name: "box", Type: "IntBox"}}},
		}},
	)
	g, ok := GenFor("Choice")
	if !ok {
		t.Fatal("no generator of Choice")
	}
	if g.Edges != 10 {
		t.Errorf("Choice has %d edges, want 10", g.Edges)
	}
	met := map[string]map[int64]bool{"Left": {}, "Right": {}}
	for _, v := range genN(t, "Choice", 7, 10) {
		k := asStruct(t, v)
		box := asStruct(t, k.Fields["box"])
		met[k.TypeName][box.Fields["value"].(*rt.Int).Val] = true
	}
	for variant, seen := range met {
		for _, e := range []int64{0, -1, 1, math.MinInt64, math.MaxInt64} {
			if !seen[e] {
				t.Errorf("%s never holds IntBox(%d): %v", variant, e, seen)
			}
		}
	}
}

// depth is how deep a tree goes: a Leaf is 0.
func depth(v rt.Value) int {
	k := v.(*rt.Struct)
	if k.TypeName == "Leaf" {
		return 0
	}
	return 1 + max(depth(k.Fields["l"]), depth(k.Fields["r"]))
}

// A recursive type is bounded in depth, starts at the variant that does not
// recurse, and still makes values that do.
func TestGenRecursiveSumIsBounded(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	vs := genN(t, "Tree", 7, 300)
	if asStruct(t, vs[0]).TypeName != "Leaf" {
		t.Errorf("first = %v, want Leaf", vs[0])
	}
	deepest := 0
	for _, v := range vs {
		deepest = max(deepest, depth(v))
	}
	if deepest == 0 || deepest > MaxDepth+1 {
		t.Errorf("deepest tree is %d deep, want 1 to %d", deepest, MaxDepth+1)
	}
}

// A type that has no value that ends, a record that holds itself, cannot be
// generated; neither can a name nothing declared.
func TestGenForEndlessOrUndeclared(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	for _, name := range []string{"Endless", "Nope", "list[Nope]", "(int, Nope)", "dict[Nope]", "Pair[int"} {
		if _, ok := GenFor(name); ok {
			t.Errorf("GenFor(%q) should fail", name)
		}
	}
}

// CanGenerate says, of types it is given rather than those declared, whether
// GenFor would make a generator: not of one with no value that ends, nor of
// what holds one, while a sum still ends by its other variants.
func TestCanGenerateFromTheTypesGiven(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	decls := []TypeDecl{
		{Name: "Loop", Type: "Loop", Fields: []Field{{Name: "next", Type: "Loop"}}},
		{Name: "Outer", Type: "Outer", Fields: []Field{{Name: "x", Type: "int"}, {Name: "l", Type: "Loop"}}},
		{Name: "Maybe", Type: "Maybe", Variants: []Variant{{Name: "Stop"}, {Name: "Go", Fields: []Field{{Name: "l", Type: "Loop"}}}}},
		{Name: "Nat", Type: "Nat", Variants: []Variant{{Name: "Zero"}, {Name: "Succ", Fields: []Field{{Name: "n", Type: "Nat"}}}}},
	}
	for name, want := range map[string]bool{
		"Loop": false, "Outer": false, "list[Loop]": false, "(int, Loop)": false, "Point": false,
		"Maybe": true, "Nat": true, "list[Nat]": true, "(int, Maybe)": true, "int": true,
	} {
		if got := CanGenerate(decls, name); got != want {
			t.Errorf("CanGenerate(%q) = %v, want %v", name, got, want)
		}
	}
	if _, ok := GenFor("Nat"); ok {
		t.Errorf("CanGenerate declared Nat")
	}
	if _, ok := GenFor("Point"); !ok {
		t.Errorf("CanGenerate forgot Point")
	}
}

// A tuple is generated element by element, and a Dict of string keys is empty
// first.
func TestGenTupleAndDict(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	tu, ok := genN(t, "(int, string, Point)", 7, 1)[0].(*rt.Tuple)
	if !ok || len(tu.Elems) != 3 || tu.Elems[2].Type() != "Point" {
		t.Fatalf("tuple = %v", tu)
	}
	vs := genN(t, "dict[list[int]]", 7, 50)
	if m := vs[0].(*rt.Map); len(m.Items) != 0 {
		t.Errorf("first dict = %v, want empty", m)
	}
	var some bool
	for _, v := range vs {
		m := v.(*rt.Map)
		if len(m.Items) > MaxLen {
			t.Fatalf("dict too big: %d", len(m.Items))
		}
		for _, item := range m.Items {
			if _, ok := item.(*rt.List); !ok {
				t.Fatalf("value %T", item)
			}
			some = true
		}
	}
	if !some {
		t.Error("no dict held anything")
	}
}

// The new kinds are the same for the same seed.
func TestGenDeclaredSameSeedSameSequence(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	for _, name := range []string{"Point", "Shape", "Tree", "__Option[int]", "(int, Shape)", "dict[Tree]"} {
		a, b := strs(genN(t, name, 42, 100)), strs(genN(t, name, 42, 100))
		for i := range a {
			if a[i] != b[i] {
				t.Fatalf("%s: seed 42 gave different values at %d: %q vs %q", name, i, a[i], b[i])
			}
		}
	}
}

func shrinks(t *testing.T, name string, v rt.Value) []string {
	t.Helper()
	g, ok := GenFor(name)
	if !ok {
		t.Fatalf("no generator for %s", name)
	}
	out := []string{}
	for _, c := range g.Shrink(v) {
		out = append(out, formatValue(c))
	}
	return out
}

// Some(x) shrinks toward None first, then to Some of a smaller x; None does
// not shrink.
func TestShrinkOptionTowardNone(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	got := shrinks(t, "__Option[int]", rt.Some(rt.NewInt(6)))
	if len(got) < 2 || got[0] != "None" || got[1] != "Some(0)" {
		t.Errorf("Some(6) shrinks to %v", got)
	}
	if got := shrinks(t, "__Option[int]", rt.None()); len(got) != 0 {
		t.Errorf("None shrinks to %v", got)
	}
}

// A variant shrinks toward one with fewer values, then its own values one at
// a time; a recursive one to the values of its own type it holds.
func TestShrinkSumTowardFewerValues(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	rect := rt.NewVariant("Shape", "Rect", []string{"w", "h"}, rt.NewFloat(2), rt.NewFloat(0))
	got := shrinks(t, "Shape", rect)
	if len(got) < 3 || got[0] != "Dot" || !strings.HasPrefix(got[1], "Circle(") || got[2] != "Rect(0, 0)" {
		t.Errorf("Rect(2, 0) shrinks to %v", got)
	}
	leaf := rt.NewVariant("Tree", "Leaf", nil)
	inner := rt.NewVariant("Tree", "Node", []string{"l", "v", "r"}, leaf, rt.NewInt(5), leaf)
	node := rt.NewVariant("Tree", "Node", []string{"l", "v", "r"}, inner, rt.NewInt(0), leaf)
	got = shrinks(t, "Tree", node)
	if len(got) < 2 || got[0] != "Leaf" || got[1] != "Node(Leaf, 5, Leaf)" {
		t.Errorf("a node shrinks to %v", got)
	}
}

// A record shrinks field by field.
func TestShrinkRecordFieldByField(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	p := rt.NewStruct("Point", []string{"x", "label"}, rt.NewInt(4), rt.NewString("b"))
	got := shrinks(t, "Point", p)
	want := []string{`Point(0, "b")`, `Point(2, "b")`, `Point(3, "b")`, `Point(4, "")`, `Point(4, "")`, `Point(4, "a")`}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// A tuple shrinks element by element, and a Dict by its entries.
func TestShrinkTupleAndDict(t *testing.T) {
	t.Parallel()
	declareTestTypes()
	got := shrinks(t, "(int, bool)", rt.NewTuple(rt.NewInt(2), rt.NewBool(true)))
	if strings.Join(got, " ") != "(0, true) (1, true) (2, false)" {
		t.Errorf("tuple shrinks to %v", got)
	}
	m := rt.NewMap(map[string]rt.Value{"a": rt.NewInt(1)})
	got = shrinks(t, "dict[int]", m)
	if len(got) == 0 || got[0] != "{}" || got[len(got)-1] != `{"a": 0}` {
		t.Errorf("dict shrinks to %v", got)
	}
}

// A counterexample writes a value as Whisker writes it: a record and a variant
// as their constructors are called, a string quoted wherever it is.
func TestFormatValueWritesWhisker(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		v    rt.Value
		want string
	}{
		{rt.NewStruct("Order", []string{"id", "lines"}, rt.NewInt(0), rt.NewList()), "Order(0, [])"},
		{rt.NewStruct("Age", []string{"value"}, rt.NewInt(3)), "Age(3)"},
		{rt.Some(rt.NewInt(3)), "Some(3)"},
		{rt.None(), "None"},
		{rt.NewVariant(rt.SumResult, rt.VariantErr, []string{"error"}, rt.NewString("no")), `Err("no")`},
		{rt.NewTuple(rt.NewInt(1), rt.NewString("a")), `(1, "a")`},
		{rt.NewMap(map[string]rt.Value{"b": rt.NewInt(2), "a": rt.NewString("x")}), `{"a": "x", "b": 2}`},
		{rt.NewList(rt.NewString("a"), rt.Some(rt.NewString(""))), `["a", Some("")]`},
	} {
		if got := formatValue(tc.v); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

// Two values of the new kinds are one value when their parts are, which is
// how a refusal is told from a recursive call that breaks the requires.
func TestSameValueOfTheNewKinds(t *testing.T) {
	t.Parallel()
	p := func(label string) rt.Value {
		return rt.NewStruct("P", []string{"s"}, rt.NewList(rt.NewString(label)))
	}
	for _, tc := range []struct {
		a, b rt.Value
		same bool
	}{
		{p("a"), p("a"), true},
		{p("a"), p("b"), false},
		{rt.NewStruct("P", []string{"s"}, rt.NewList()), p(""), false},
		{rt.Some(rt.NewList()), rt.Some(rt.NewList(rt.NewString(""))), false},
		{rt.Some(rt.NewInt(1)), rt.Some(rt.NewInt(1)), true},
		{rt.NewTuple(rt.NewInt(1), rt.NewList()), rt.NewTuple(rt.NewInt(1), rt.NewList(rt.NewString(""))), false},
		{rt.NewMap(map[string]rt.Value{"k": rt.NewList()}), rt.NewMap(map[string]rt.Value{"k": rt.NewList(rt.NewString(""))}), false},
		{rt.NewMap(map[string]rt.Value{"k": rt.NewInt(1)}), rt.NewMap(map[string]rt.Value{"k": rt.NewInt(1)}), true},
	} {
		if got := sameValue(tc.a, tc.b); got != tc.same {
			t.Errorf("sameValue(%v, %v) = %v", tc.a, tc.b, got)
		}
	}
}

// A property over a record fails with the smallest record found, written as
// Whisker writes it.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestPropOverARecordShrinks(t *testing.T) {
	prevOut, prevResults := output, results
	defer func() { output, results = prevOut, prevResults }()
	var buf bytes.Buffer
	output = &buf
	declareTestTypes()
	runProp("propSmall", []string{"p"}, []string{"Point"}, nil, func(args ...rt.Value) rt.Value {
		x := args[0].(*rt.Struct).Fields["x"].(*rt.Int).Val
		if x >= 10 {
			return &rt.Failure{Message: "too big"}
		}
		return rt.NewUnit()
	}, 7, 100)
	if got := buf.String(); !strings.Contains(got, `p = Point(10, "")`) {
		t.Errorf("report:\n%s", got)
	}
}

// A candidate that only prints as the value shrunk is still tried: Box([""])
// and Box([]) print alike, yet the second is smaller.
func TestShrinkTriesACandidateThatPrintsAlike(t *testing.T) {
	t.Parallel()
	Declare(TypeDecl{Name: "Box", Type: "Box", Fields: []Field{{Name: "items", Type: "list[string]"}}})
	g, ok := GenFor("Box")
	if !ok {
		t.Fatal("no generator of Box")
	}
	box := func(items ...rt.Value) rt.Value { return rt.NewStruct("Box", []string{"items"}, rt.NewList(items...)) }
	start, want := box(rt.NewString("")), box()
	if start.String() != want.String() {
		t.Fatalf("%s and %s no longer print alike; the test needs two that do", start, want)
	}
	prop := func([]rt.Value) *Failure { return failIf(true) }
	got, _, _ := Shrink(prop, []Gen{g}, []rt.Value{start}, &Failure{Kind: FailAssert})
	if !sameValue(got[0], want) {
		t.Errorf("shrunk to %s, want %s", formatValue(got[0]), formatValue(want))
	}
}

// A contract that cannot be tried is reported as skipped, saying why, rather
// than left out without a word.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestSkipContractSaysWhy(t *testing.T) {
	prevOut, prevResults := output, results
	defer func() { output, results = prevOut, prevResults }()
	var buf bytes.Buffer
	output = &buf
	results = nil
	SkipContract("total", "cannot generate a value of type Order")
	if got := buf.String(); !strings.Contains(got, "SKIP: contract of total - cannot generate a value of type Order") {
		t.Errorf("output %q", got)
	}
	if len(results) != 1 || !results[0].skipped {
		t.Errorf("results %+v", results)
	}
}

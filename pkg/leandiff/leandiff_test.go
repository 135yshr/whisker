package leandiff

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/whisker"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// exported is what export lean writes of src, read as prove reads it.
func exported(t *testing.T, src string) (*leanprove.File, []leanexport.Def) {
	t.Helper()
	prog, perrs := whisker.Parse(src, "f.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	res := leanexport.Export(prog, info, leanexport.Options{Theorems: true})
	f, err := leanprove.Read(res.Source)
	if err != nil {
		t.Fatal(err)
	}
	return f, res.Defs
}

// needLean answers an Eval of the lean on the PATH, and skips the test
// without one.
func needLean(t *testing.T) Eval {
	t.Helper()
	bin, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	return RunEval(leanprove.ResolveLean(context.Background(), bin), t.TempDir(), "")
}

// A token reads as the value it writes, whichever side wrote it, and two
// values are one when they show alike: a string Lean writes as its bytes is
// the one Go quotes, and every NaN is one.
func TestATokenOfEitherSideReadsAsOneValue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ a, b, shown string }{
		{`#[97,255,32]`, `"a\xff\x20"`, `"a\xff "`},
		{`[(1,#[]),(-2,#[104])]`, `[(1,""),(-2,"h")]`, `[(1, ""), (-2, "h")]`},
		{`&{3,#[120]}`, `&{3,"x"}`, `&{3, "x"}`},
		{`~9221120237041090561`, `~18444492273895866368`, `NaN`},
		{`~4609434218613702656`, `~4609434218613702656`, `1.5`},
		{`~9223372036854775808`, `~9223372036854775808`, `-0.0`},
		{`nil`, `nil`, `nil`},
		{`@Circle{1}`, `@Circle{1}`, `Circle(1)`},
		{`@Some{@Dot{}}`, `@Some{@Dot{}}`, `Some(Dot)`},
		{`{#[98]:1,#[97]:2}`, `{"b":1,"a":2}`, `{"b": 1, "a": 2}`},
	} {
		a, err := parseValue(c.a)
		if err != nil {
			t.Fatalf("%s: %v", c.a, err)
		}
		b, err := parseValue(c.b)
		if err != nil {
			t.Fatalf("%s: %v", c.b, err)
		}
		if !a.equal(b) || a.show() != c.shown {
			t.Errorf("%s and %s: %s and %s, want both %s", c.a, c.b, a.show(), b.show(), c.shown)
		}
	}
	for _, bad := range []string{"", "#[256]", "[1,", "(1 2)", "x", "1 2"} {
		if v, err := parseValue(bad); err == nil {
			t.Errorf("%q read as %s", bad, v.show())
		}
	}
	one, _ := parseValue("1")
	two, _ := parseValue("~4607182418800017408")
	if one.equal(two) {
		t.Error("the int 1 and the float 1.0 are one")
	}
}

// The file Lean evaluates is the export's definitions with no theorems, a
// recursive definition given a termination it need not prove, and a #eval!
// line for each input, writing its number and what the definition gives.
func TestTheLeanFileEvaluatesEachInput(t *testing.T) {
	t.Parallel()
	f, defs := exported(t, "fn countdown(n Int) Int\n  ensures result == 0\n{\n  if n <= 0 { 0 } else { countdown(n - 1) }\n}\n\n"+
		"fn tag(s String, xs List[(Int, Bool)]) (String, List[(Int, Bool)]) {\n  (s, xs)\n}\n")
	if len(defs) != 2 || !defs[0].Recursive || !defs[0].Except || defs[1].Recursive {
		t.Fatalf("defs: %+v", defs)
	}
	src, err := leanFile(f, defs, []evaluation{
		{def: &defs[0], args: []rt.Value{rt.NewInt(-3)}},
		{def: &defs[1], args: []rt.Value{rt.NewString("a\xff"), rt.NewList(rt.NewTuple(rt.NewInt(1), rt.NewBool(true)))}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    countdown (n - 1)\n-- whisker: termination countdown\ndecreasing_by all_goals sorry\n-- whisker: end\n",
		"#eval! «whisker_compare_out» \"start\"\n",
		"#eval! «whisker_compare_out» (\"0\\t\" ++ (match Whisker.countdown ((-3) : Int) with | .ok v0 => \"ok \" ++ (toString v0) | .error e => \"error \" ++ reprStr e))\n",
		"Whisker.tag ([97, 255] : (List UInt8)) ([(1, true)] : (List (Int × Bool)))",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("no %q in:\n%s", want, src)
		}
	}
	if strings.Contains(src, "\ntheorem ") || strings.Contains(src, "Each theorem states") {
		t.Errorf("the theorems are left in:\n%s", src)
	}
}

// echoRun answers as a program that gives back what it is given does: the
// tuple of its arguments, or the one argument.
func echoRun(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
	out := make([]Outcome, len(cases))
	for i, c := range cases {
		v := rt.Value(rt.NewTuple(c...))
		if len(c) == 1 {
			v = c[0]
		}
		out[i] = Outcome{Value: rttesting.EncodeValue(v)}
	}
	return out, nil
}

// [AC1] Each kind of value a Whisker function takes is written to Lean as it
// is and read back as Go writes it: a model that gives back its arguments
// agrees with a program that does, on every input drawn.
func TestValuesOfWhiskerTypesGoToLeanAndBackWhole(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, "fn echo(xs List[(Int, String)], x Float, u UInt, b Bool) (List[(Int, String)], Float, UInt, Bool) {\n  (xs, x, u, b)\n}\n")
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 3, Count: 60, Run: echoRun, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || rep.Summary() != "compared with Go: echo on 60 inputs (seed 3)" {
		t.Errorf("%s\n%v", rep.Summary(), rep.Problems())
	}
}

// goToken writes a value of verify's comparison program as it writes it: a
// struct in braces, a pointer nil or &, a string quoted.
func goToken(v rt.Value, ty goreader.Type) string {
	switch ty.Kind {
	case goreader.String:
		return strconv.Quote(v.(*rt.String).Val)
	case goreader.PointerKind:
		if l := v.(*rt.List); len(l.Items) == 1 {
			return "&" + goToken(l.Items[0], *ty.Elem)
		}
		return "nil"
	case goreader.Struct:
		var parts []string
		for i, it := range v.(*rt.List).Items {
			parts = append(parts, goToken(it, ty.Fields[i].Type))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return rttesting.EncodeValue(v)
}

// [AC1] So is each kind of value a Go function takes: a pointer to a struct
// of a narrow integer, a string and a bool.
func TestValuesOfGoTypesGoToLeanAndBackWhole(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	point := goreader.Type{Kind: goreader.Struct, Go: "lib.Point", Key: "example.com/app/lib.Point", Fields: []goreader.Field{
		{Name: "X", Type: goreader.Type{Kind: goreader.Int, Bits: 16, Signed: true, Go: "int16"}},
		{Name: "Name", Type: goreader.Type{Kind: goreader.String, Go: "string"}},
		{Name: "On", Type: goreader.Type{Kind: goreader.Bool, Go: "bool"}},
	}}
	ptr := goreader.Type{Kind: goreader.PointerKind, Go: "*lib.Point", Elem: &point}
	shape := leanexport.Shape{Kind: leanexport.ShapeOption, Elems: []leanexport.Shape{{Kind: leanexport.ShapeStruct, Name: "lib.Point", Fields: []leanexport.ShapeField{
		{Name: "X", Shape: leanexport.Shape{Kind: leanexport.ShapeSigned, Bits: 16}},
		{Name: "Name", Shape: leanexport.Shape{Kind: leanexport.ShapeBytes}},
		{Name: "On", Shape: leanexport.Shape{Kind: leanexport.ShapeBool}},
	}}}}
	fn := &goreader.Func{Pkg: "example.com/app/lib", Name: "Id", Qualified: "lib.Id", At: goreader.Pos{File: "lib/lib.go", Line: 9}, Params: []goreader.Param{{Name: "p", Type: ptr}}}
	src := "namespace Whisker\n\nstructure lib.Point where\n  X : Int16\n  Name : List UInt8\n  On : Bool\n  deriving Repr, Inhabited, DecidableEq\n\ndef lib.Id (p : Option lib.Point) : Option lib.Point := p\n\nend Whisker\n"
	f, err := leanprove.Read(src)
	if err != nil {
		t.Fatal(err)
	}
	defs := []leanexport.Def{{Name: "lib.Id", Go: fn, Params: []leanexport.DefParam{{Name: "p", GoType: ptr, Shape: shape}}, Result: shape}}
	run := func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i, c := range cases {
			out[i] = Outcome{Value: goToken(c[0], ptr)}
		}
		return out, nil
	}
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 8, Count: 60, Run: run, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || rep.Summary() != "compared with Go: lib.Id on 60 inputs (seed 8)" {
		t.Errorf("%s\n%v", rep.Summary(), rep.Problems())
	}
}

// scaleRun answers as scale compiled does, but for bug, which it gives
// instead of x * 10 when it is set.
func scaleRun(bug bool) Run {
	return func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i, c := range cases {
			x := c[0].(*rt.Int).Val
			switch {
			case x <= 10:
				out[i] = Outcome{Value: strconv.FormatInt(x, 10)}
			case x > (1<<63-1)/10:
				out[i] = Outcome{Stopped: true, Kind: "overflow", Message: "error: Integer overflow"}
			case bug:
				out[i] = Outcome{Value: strconv.FormatInt(x+1, 10)}
			default:
				out[i] = Outcome{Value: strconv.FormatInt(x*10, 10)}
			}
		}
		return out, nil
	}
}

const scaleWhisker = "fn scale(x Int) Int\n  ensures true\n{\n  if x > 10 { x * 10 } else { x }\n}\n"

// stuckAfter is how long Lean is given for one input by the tests of an
// input it does not end on: long enough that the inputs it ends on end in
// it on a loaded machine, as when the tests run in parallel.
const stuckAfter = 3 * time.Second

// [AC2, AC3] The model agrees with a program that does what it does, an
// overflow included; one that differs on some input is reported on the
// smallest input it differs on, made smaller by halves toward 0.
func TestADifferenceIsReportedOnTheSmallestInput(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, scaleWhisker)
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 50, Run: scaleRun(false), Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() {
		t.Fatalf("%v", rep.Problems())
	}
	rep, err = Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 50, Run: scaleRun(true), Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	want := "differs from Go: scale (f.wsk:1) on x = 11: Go returns 12, Lean returns 110 (seed 5)"
	if p := rep.Problems(); len(p) != 1 || p[0] != want {
		t.Errorf("problems %q, want %q", p, want)
	}
}

// [AC4] An input Lean does not evaluate in the time it has is the last: the
// definition is reported on it, and Lean is stopped there.
func TestAnInputLeanDoesNotEvaluateInTimeIsReported(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, scaleWhisker)
	f, err := leanprove.Read(strings.Replace(f.Source, "    pure x\n",
		"    if x == 1 then pure (Id.run do\n      let mut a : Nat := 0\n      for i in [0:2000000000] do\n        a := a + i\n      return x + (a - a)) else pure x\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 10, Run: scaleRun(false), Eval: eval, PerInput: stuckAfter})
	if err != nil {
		t.Fatal(err)
	}
	want := "not evaluated by Lean: scale (f.wsk:1) on x = 1 did not end within 3s, so it is not compared with Go (seed 5)"
	if p := rep.Problems(); len(p) != 1 || p[0] != want {
		t.Errorf("problems %q, want %q", p, want)
	}
	if took := time.Since(start); took > time.Minute {
		t.Errorf("Lean was not stopped: %s", took)
	}
}

// An input the function's requires refuses is not compared, and is counted;
// a definition none of whose inputs is compared cannot pass.
func TestInputsLeftOutAreCountedAndNoneIsNoPass(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, scaleWhisker)
	refusing := func(refused func(x int64) bool) Run {
		return func(d *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
			out, _ := scaleRun(false)(d, cases)
			for i, c := range cases {
				if refused(c[0].(*rt.Int).Val) {
					out[i] = Outcome{Skip: SkipRefused}
				}
			}
			return out, nil
		}
	}
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 20, Run: refusing(func(x int64) bool { return x < 0 }), Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if s := rep.Summary(); !strings.HasPrefix(s, "compared with Go: scale on ") || !strings.Contains(s, " of 20 inputs (") || !strings.HasSuffix(s, " refused by its requires) (seed 5)") {
		t.Errorf("summary %q", s)
	}
	_, err = Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 20, Run: refusing(func(int64) bool { return true }), Eval: eval})
	if err == nil || !strings.Contains(err.Error(), "scale (f.wsk:1) cannot be compared with Go: none of its 20 inputs was compared") {
		t.Errorf("err %v", err)
	}
}

// A definition of a type the comparison cannot draw inputs of or read is
// left out, with why: the rest are compared as they would be without it, and
// the report names it.
func TestADefinitionOfATypeNotDrawnIsLeftOut(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, "type Point struct {\n  x Int\n  y Int\n}\n\nfn shift(p Point) Int {\n  p.x + 1\n}\n\nfn origin(n Int) Point {\n  Point(n, 0)\n}\n\n"+scaleWhisker)
	if len(defs) != 3 {
		t.Fatalf("defs: %+v", defs)
	}
	// The export says the shape of a record: take it away, as it is for a
	// type no shape is said of.
	defs[0].Params[0].Shape, defs[1].Result = leanexport.Shape{}, leanexport.Shape{}
	ran := map[string]bool{}
	run := func(d *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		ran[d.Name] = true
		return scaleRun(false)(d, cases)
	}
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 20, Run: run, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || !ran["scale"] || ran["shift"] || ran["origin"] {
		t.Fatalf("ran %v: %v", ran, rep.Problems())
	}
	if s := rep.Summary(); s != "compared with Go: scale on 20 inputs (seed 5)" {
		t.Errorf("summary %q", s)
	}
	want := []string{
		"not compared with Go: shift (f.wsk:6), as its parameter p is of the type Point, which the comparison does not draw yet",
		"not compared with Go: origin (f.wsk:10), as its result is of the type Point, which the comparison does not read yet",
	}
	if got := rep.LeftOut(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("left out:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// With every definition left out, nothing is compared, and nothing fails.
func TestEveryDefinitionLeftOutIsNoFailure(t *testing.T) {
	t.Parallel()
	f, defs := exported(t, scaleWhisker)
	defs[0].Params[0].Shape = leanexport.Shape{}
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 20, Run: scaleRun(false)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || rep.Summary() != "compared with Go: no definition (seed 5)" ||
		len(rep.LeftOut()) != 1 || !strings.Contains(rep.LeftOut()[0], "scale (f.wsk:1), as its parameter x is of the type Int, which the comparison does not draw yet") {
		t.Errorf("%s\n%q", rep.Summary(), rep.LeftOut())
	}
}

// fakeLean is a lean program, a shell script that runs script in the folder
// it is started in, where the lines go.
func fakeLean(t *testing.T, script string) string {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	bin := filepath.Join(t.TempDir(), "lean")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// Each input has a time of its own: inputs that each take most of it are all
// evaluated, though together they take many times as long, and so is a Lean
// that takes most of its own time to take the definitions.
func TestEachInputHasATimeOfItsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	t.Parallel()
	// A second or more of each time is left over, for a loaded machine.
	bin := fakeLean(t, "sleep 1\necho start >> "+outFile+"\nfor i in 0 1 2 3 4 5; do sleep 0.8; printf '%s\\tok\\n' $i >> "+outFile+"; done\n")
	ev, err := RunEval(bin, t.TempDir(), "")(context.Background(), "", Limits{Start: 2 * time.Second, PerInput: 2 * time.Second})
	if err != nil || ev.Stuck || ev.NotStarted || len(ev.Lines) != 7 {
		t.Errorf("err %v, %+v", err, ev)
	}
}

// A Lean that does not take the definitions in the time it has for that is
// stopped there, and the comparison fails, naming the definitions it was to
// evaluate.
func TestALeanThatDoesNotTakeTheDefinitionsInTimeIsStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	t.Parallel()
	bin := fakeLean(t, "exec sleep 60\n")
	start := time.Now()
	ev, err := RunEval(bin, t.TempDir(), "")(context.Background(), "", Limits{Start: 500 * time.Millisecond, PerInput: time.Minute})
	if err != nil || !ev.NotStarted || ev.Stuck || len(ev.Lines) != 0 {
		t.Errorf("err %v, %+v", err, ev)
	}
	f, defs := exported(t, scaleWhisker)
	_, err = Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 5, Run: scaleRun(false),
		Eval: RunEval(bin, t.TempDir(), ""), Start: 500 * time.Millisecond})
	if err == nil || err.Error() != "lean did not take the definitions within 500ms, so it evaluated none of scale (f.wsk:1)" {
		t.Errorf("err %v", err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("Lean was not stopped: %s", took)
	}
}

// shrinkFrom makes the input args of the only definition of src smaller, as
// Compare does once it differs there.
func shrinkFrom(t *testing.T, c Config, args ...rt.Value) (d *Difference, stuck string) {
	t.Helper()
	gens, left := gensOf(&c.Defs[0])
	if left != "" {
		t.Fatal(left)
	}
	d, stuck, err := c.shrink(context.Background(), &target{def: &c.Defs[0], gens: gens}, args)
	if err != nil {
		t.Fatal(err)
	}
	return d, stuck
}

// Each argument has smaller inputs of its own tried: one whose first
// argument has many does not keep the next from being made smaller.
func TestEveryArgumentOfADifferenceIsMadeSmaller(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, "fn pick(x Int, y Int) Int {\n  if y > 10 { y * 10 } else { y }\n}\n")
	run := func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i, c := range cases {
			x, y := c[0].(*rt.Int).Val, c[1].(*rt.Int).Val
			switch {
			case y > (1<<63-1)/10:
				out[i] = Outcome{Stopped: true, Kind: "overflow", Message: "error: Integer overflow"}
			case x == math.MinInt64 && y > 10:
				out[i] = Outcome{Value: strconv.FormatInt(y+1, 10)}
			case y > 10:
				out[i] = Outcome{Value: strconv.FormatInt(y*10, 10)}
			default:
				out[i] = Outcome{Value: strconv.FormatInt(y, 10)}
			}
		}
		return out, nil
	}
	c := Config{File: f, Defs: defs, Run: run, Eval: eval, PerInput: InputTimeout, Start: StartTimeout}
	d, stuck := shrinkFrom(t, c, rt.NewInt(math.MinInt64), rt.NewInt(1000))
	if stuck != "" || d.Input != "x = -9223372036854775808, y = 11" {
		t.Errorf("difference %+v, stuck %q", d, stuck)
	}
}

// An input Lean does not evaluate in time while a difference is made smaller
// is reported, with the definition, beside the smallest difference found.
func TestAnInputLeanDoesNotEvaluateWhileShrinkingIsReported(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, scaleWhisker)
	f, err := leanprove.Read(strings.Replace(f.Source, "pure (x * 10)", "if x == 20 then pure (Id.run do\n      let mut a : Nat := 0\n      for i in [0:2000000000] do\n        a := a + i\n      return x * 10 + (a - a)) else pure (x * 10)", 1))
	if err != nil {
		t.Fatal(err)
	}
	c := Config{File: f, Defs: defs, Seed: 5, Run: scaleRun(true), Eval: eval, PerInput: stuckAfter, Start: StartTimeout}
	start := time.Now()
	d, stuck := shrinkFrom(t, c, rt.NewInt(40))
	if d == nil || d.Input != "x = 40" || stuck != "x = 20" {
		t.Errorf("difference %+v, stuck %q", d, stuck)
	}
	rep := &Report{Seed: 5, PerInput: stuckAfter, Defs: []DefReport{{Def: &defs[0], Difference: d, ShrinkStuck: stuck}}}
	want := []string{
		"differs from Go: scale (f.wsk:1) on x = 40: Go returns 41, Lean returns 400 (seed 5)",
		"not evaluated by Lean: scale (f.wsk:1) on x = 20 did not end within 3s while the difference was made smaller, so it is not compared with Go (seed 5)",
	}
	if p := rep.Problems(); strings.Join(p, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(p, "\n"), strings.Join(want, "\n"))
	}
	if took := time.Since(start); took > time.Minute {
		t.Errorf("Lean was not stopped: %s", took)
	}
}

// An input Lean does not evaluate in time after one that still differs, in
// the same round, is reported too, and shrinking goes on from the one that
// differs.
func TestAnInputLeanDoesNotEvaluateAfterOneThatDiffersIsReported(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, scaleWhisker)
	// From x = 40 the inputs tried are 0, 20, 30, ...: 20 differs, and Lean
	// does not end on 30.
	f, err := leanprove.Read(strings.Replace(f.Source, "pure (x * 10)", "if x == 30 then pure (Id.run do\n      let mut a : Nat := 0\n      for i in [0:2000000000] do\n        a := a + i\n      return x * 10 + (a - a)) else pure (x * 10)", 1))
	if err != nil {
		t.Fatal(err)
	}
	c := Config{File: f, Defs: defs, Seed: 5, Run: scaleRun(true), Eval: eval, PerInput: stuckAfter, Start: StartTimeout}
	d, stuck := shrinkFrom(t, c, rt.NewInt(40))
	if d == nil || d.Input != "x = 11" || stuck != "x = 30" {
		t.Errorf("difference %+v, stuck %q", d, stuck)
	}
}

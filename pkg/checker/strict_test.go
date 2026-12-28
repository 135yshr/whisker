package checker_test

import (
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/whisker"
)

// strictErrs checks src, strict or not, with the Go packages given (or none),
// and answers the errors, one to a line.
func strictErrs(t *testing.T, src string, strict bool, gp types.GoPackages) string {
	t.Helper()
	var opts []checker.Option
	if strict {
		opts = append(opts, checker.WithStrict())
	}
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp))
	}
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v\n%s", perrs, src)
	}
	_, errs := checker.New(opts...).Check(prog)
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	return b.String()
}

// strictCase is one program. wantWsk is what strict mode must say, and
// looseWsk what the checker says without it; "" means no errors at all.
type strictCase struct {
	name     string
	wsk      string
	gp       types.GoPackages
	wantWsk  string
	looseWsk string
}

func runStrictCases(t *testing.T, cases []strictCase) {
	t.Helper()
	for _, tc := range cases {
		check := func(t *testing.T, strict bool, want string) {
			t.Helper()
			got := strictErrs(t, tc.wsk, strict, tc.gp)
			switch {
			case want == "" && got != "":
				t.Errorf("strict=%v: unexpected errors:\n%s", strict, got)
			case want != "" && !strings.Contains(got, want):
				t.Errorf("strict=%v: errors = %q, want one containing %q", strict, got, want)
			}
		}
		t.Run(tc.name+"/strict", func(t *testing.T) { check(t, true, tc.wantWsk) })
		t.Run(tc.name+"/loose", func(t *testing.T) { check(t, false, tc.looseWsk) })
	}
}

func TestStrictModeRefusesCallsOfUnknownValues(t *testing.T) {
	t.Parallel()
	const (
		wskCall = "function f is pure, so it cannot call g, whose type is not known, so it cannot be shown to have no side effects (give it a type, for instance by reading it with decode); declare it as effect fn"
	)
	runStrictCases(t, []strictCase{
		{name: "a call of an untyped parameter",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  g(x)\n}\n",
			wantWsk: wskCall},
		{name: "a call of an untyped variable",
			wsk:     "fn f(x Int) Int {\n  g := {\"k\": 1}[\"k\"]\n  g(x)\n}\n",
			wantWsk: wskCall},
		{name: "a pipe into an untyped parameter",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  x |> g\n}\n",
			wantWsk: wskCall},
		{name: "a pipe into a call of an untyped parameter",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  x |> g(1)\n}\n",
			wantWsk: wskCall},
		{name: "a call of a call's result",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  g(x)(x)\n}\n",
			wantWsk: "cannot call g(x)"},
		{name: "a member of an untyped value",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  g.run(x)\n}\n",
			wantWsk: "cannot call g.run, whose type is not known"},
		{name: "a pipe into a member of an untyped value",
			wsk:     "fn f(g Dynamic, x Int) Int {\n  x |> g.run\n}\n",
			wantWsk: "cannot call g.run, whose type is not known"},
		{name: "an untyped function handed to map",
			wsk:     "fn f(g Dynamic, xs List[Int]) List[Int] {\n  map(xs, g)\n}\n",
			wantWsk: "cannot call map with g, whose type is not known"},
		{name: "an untyped function handed to decodeMap, which takes it first",
			wsk:     "fn f(g Dynamic) Decoder[Int] {\n  decodeMap(g, asInt)\n}\n",
			wantWsk: "cannot call decodeMap with g, whose type is not known"},
		{name: "an untyped decoder handed to decodeMap is no call",
			wsk: "fn f(d Dynamic) Decoder[Int] {\n  decodeMap(fn(x Int) { x + 1 }, d)\n}\n"},
		{name: "an untyped list handed to map is no call",
			wsk: "fn f(xs Dynamic) List[Int] {\n  map(xs, fn(x Int) { x + 1 })\n}\n"},
		{name: "a call in a contract clause",
			wsk:     "fn f(g Dynamic, x Int) Int\n  requires g(x) > 0\n{\n  x\n}\n",
			wantWsk: "a contract clause must be pure, so it cannot call g, whose type is not known"},
		{name: "an unmarked lambda becomes one with effects",
			wsk:     "fn apply(h fn(Int) Int, x Int) Int { h(x) }\nfn f(g Dynamic, x Int) Int {\n  apply(fn(y Int) { g(y) }, x)\n}\n",
			wantWsk: "expected fn(Int) Int but got"},
		{name: "an untyped value handed to a pure function type",
			wsk:     "fn apply(h fn(Int) Int, x Int) Int { h(x) }\nfn f(g Dynamic, x Int) Int {\n  apply(g, x)\n}\n",
			wantWsk: "Argument 1: g has no known type, so it cannot be shown to be a pure function"},
		{name: "an untyped value handed to a function type with effects",
			wsk: "effect fn apply(h effect fn(Int) Int, x Int) Int { h(x) }\nfn f(g Dynamic, x Int) {\n  apply(g, x)\n}\n",
			// apply has effects, so a pure f may not call it; that is not new.
			wantWsk:  "cannot call apply, which has side effects",
			looseWsk: "cannot call apply, which has side effects"},
	})
}

func TestStrictModeAcceptsWhatIsShownToBePure(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "fully typed pure code",
			wsk: "fn double(x Int) Int { x * 2 }\nfn f(xs List[Int], h fn(Int) Int) List[Int] {\n  map(xs, h) |> map(double)\n}\nfn g(x Int) Int { f([x], double)[0] + len([1]) }\n"},
		{name: "an effect function may call an unknown value",
			wsk: "effect fn f(g Dynamic, x Int) Int {\n  g(x)\n  x |> g\n  g.run(x)\n}\n"},
		{name: "the top level may call an unknown value",
			wsk: "g := {\"k\": 1}[\"k\"]\nprint(g(1))\nprint(1 |> g)\n"},
		{name: "a test may call an unknown value",
			wsk: "fn testA(g Dynamic) {\n  g(1)\n}\n"},
		{name: "a lambda marked as having effects may call an unknown value",
			wsk: "effect fn apply(h effect fn(Int) Int, x Int) Int { h(x) }\neffect fn f(g Dynamic, x Int) Int {\n  apply(effect fn(y Int) { g(y) }, x)\n}\n"},
		{name: "a pure function may read a dynamic value with a decoder",
			wsk: "fn f(v Dynamic) Result[Int, String] {\n  decode(asInt, v)\n}\n"},
	})
}

// A value of no known type, or an effect builtin, may not be bound, returned or
// stored where a pure function type is declared either: it would be called as
// a pure function afterwards.
func TestStrictModeRefusesAnUnknownValueWhereAPureFunctionIsDeclared(t *testing.T) {
	t.Parallel()
	const noType = "has no known type, so it cannot be shown to be a pure function of type "
	runStrictCases(t, []strictCase{
		{name: "an untyped value bound to a pure function type",
			wsk:     "fn run(g Dynamic) Int {\n  f fn(Int) Int := g\n  f(1)\n}\n",
			wantWsk: "the binding f: g " + noType + "fn(Int) Int; give it a type, for instance by reading it with decode, or declare the binding as effect fn(Int) Int"},
		{name: "an untyped value bound to a function type with effects",
			wsk: "effect fn run(g Dynamic) Int {\n  f effect fn(Int) Int := g\n  f(1)\n}\n"},
		{name: "an effect builtin bound to a pure function type",
			wsk:      "fn run() Unit {\n  f fn(String) Unit := print\n  f(\"a\")\n}\n",
			wantWsk:  "the binding f: expected fn(String) Unit but got print, which has side effects",
			looseWsk: "the binding f: expected fn(String) Unit but got print, which has side effects"},
		{name: "a known pure function and a lambda bound to a pure function type",
			wsk: "fn double(x Int) Int { x * 2 }\nfn run() Int {\n  f fn(Int) Int := double\n  g fn(Int) Int := fn(x Int) { x + 1 }\n  f(1) + g(1)\n}\n"},
		{name: "an untyped value returned as a pure function type",
			wsk:     "fn pick(g Dynamic) fn(Int) Int { g }\n",
			wantWsk: "the result of pick: g " + noType + "fn(Int) Int; give it a type, for instance by reading it with decode, or declare the result as effect fn(Int) Int"},
		{name: "an untyped value in a branch returned as a pure function type",
			wsk:     "fn pick(g Dynamic, c Bool) fn(Int) Int {\n  if c { g } else { fn(x Int) { x } }\n}\n",
			wantWsk: "the result of pick: g " + noType},
		{name: "an untyped value returned as a function type with effects",
			wsk: "effect fn pick(g Dynamic) effect fn(Int) Int { g }\n"},
		{name: "a known pure function returned as a pure function type",
			wsk: "fn double(x Int) Int { x * 2 }\nfn pick() fn(Int) Int { double }\nfn lam() fn(Int) Int { fn(x Int) { x + 1 } }\n"},
		{name: "an untyped value stored in a field of a pure function type",
			wsk:     "type Box struct { f fn(Int) Int }\nfn mk(g Dynamic) Box { Box(g) }\n",
			wantWsk: "field f of Box: g " + noType + "fn(Int) Int; give it a type, for instance by reading it with decode, or declare the field as effect fn(Int) Int"},
		{name: "an untyped value stored in a variant of a pure function type",
			wsk:     "type Op struct {\n  Run(f fn(Int) Int)\n  Stop\n}\nfn mk(g Dynamic) Op { Run(g) }\n",
			wantWsk: "field f of Run: g " + noType},
		{name: "an untyped value stored in a field of a function type with effects",
			wsk: "type Box struct { f effect fn(Int) Int }\nfn mk(g Dynamic) Box { Box(g) }\n"},
		{name: "an untyped value put in a field by an update",
			wsk:     "type Box struct { f fn(Int) Int }\nfn set(b Box, g Dynamic) Box { { b | f: g } }\n",
			wantWsk: "field f of Box: g " + noType},
		{name: "a known pure function stored in a field",
			wsk: "type Box struct { f fn(Int) Int }\nfn double(x Int) Int { x * 2 }\nfn mk() Box { Box(double) }\nfn lam() Box { Box(fn(x Int) { x }) }\n"},
		{name: "an untyped value in a list of pure functions",
			wsk:     "fn mk(g Dynamic) List[fn(Int) Int] {\n  fs List[fn(Int) Int] := [g]\n  fs\n}\n",
			wantWsk: "the binding fs: g " + noType},
	})
}

// A value of no known type is refused where the type holds a pure function
// anywhere inside it, not only where it is one.
func TestStrictModeRefusesAnUnknownValueWhereAPureFunctionIsHeld(t *testing.T) {
	t.Parallel()
	const noType = "has no known type, so it cannot be shown to hold only pure functions of type "
	runStrictCases(t, []strictCase{
		{name: "an untyped value bound as a list of pure functions",
			wsk:     "fn run(g Dynamic) Int {\n  xs List[fn(Int) Int] := g\n  len(xs)\n}\n",
			wantWsk: "the binding xs: g " + noType + "List[fn(Int) Int]; give it a type, for instance by reading it with decode"},
		{name: "an untyped value passed as an Option of a pure function",
			wsk:     "fn use(o Option[fn(Int) Int]) Int { 1 }\nfn run(g Dynamic) Int { use(g) }\n",
			wantWsk: "Argument 1: g " + noType + "Option[fn(Int) Int]"},
		{name: "an untyped value returned as a tuple holding a pure function",
			wsk:     "fn pick(g Dynamic) (Int, fn(Int) Int) { g }\n",
			wantWsk: "the result of pick: g " + noType + "(Int, fn(Int) Int)"},
		{name: "an untyped value stored in a field of a struct holding a pure function",
			wsk:     "type Inner struct { f fn(Int) Int }\ntype Outer struct { inner Inner }\nfn mk(g Dynamic) Outer { Outer(g) }\n",
			wantWsk: "field inner of Outer: g " + noType + "Inner"},
		{name: "an untyped value returned as a function that returns a pure function",
			wsk:     "fn pick(g Dynamic) fn(Int) fn(Int) Int { g }\n",
			wantWsk: "the result of pick: g has no known type"},
		{name: "an untyped value bound as a list of ints",
			wsk: "fn run(g Dynamic) Int {\n  xs List[Int] := g\n  len(xs)\n}\n"},
		{name: "an untyped value bound as a list of functions with effects",
			wsk: "effect fn run(g Dynamic) Int {\n  xs List[effect fn(Int) Int] := g\n  len(xs)\n}\n"},
		{name: "an untyped value stored in a struct with no function inside",
			wsk: "type Inner struct { n Int }\ntype Outer struct { inner Inner }\nfn mk(g Dynamic) Outer { Outer(g) }\n"},
	})
}

// An effect builtin handed as a value to a parameter of a pure function type
// has no function type to compare, so only strict mode refuses it.
func TestStrictModeRefusesAnEffectBuiltinAsAPureFunctionValue(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "print as a value for a pure function type",
			wsk:      "fn run(f fn(Int) Unit, x Int) Unit { f(x) }\neffect fn main() {\n  run(print, 1)\n}\n",
			wantWsk:  "Argument 1: expected fn(Int) Unit but got print, which has side effects",
			looseWsk: "Argument 1: expected fn(Int) Unit but got print, which has side effects"},
		{name: "an untyped value piped into a pure function type",
			wsk:     "fn run(f fn(Int) Unit) Unit { f(1) }\neffect fn main(g Dynamic) {\n  g |> run\n}\n",
			wantWsk: "Argument 1: g has no known type, so it cannot be shown to be a pure function of type fn(Int) Unit"},
		{name: "an untyped value inside an if, for a pure function type",
			wsk:     "fn run(f fn(Int) Unit) Unit { f(1) }\neffect fn main(g Dynamic, c Bool) {\n  run(if c { g } else { g })\n}\n",
			wantWsk: "Argument 1: the value has no known type, so it cannot be shown to be a pure function"},
		{name: "print as a value for a function type with effects",
			wsk: "effect fn run(f effect fn(Int) Unit, x Int) Unit { f(x) }\neffect fn main() {\n  run(print, 1)\n}\n"},
	})
}

func TestStrictModeRefusesAMethodOfAGoValue(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "a pure function calls a method of a Go value",
			gp:      callGo,
			wsk:     "import go \"strings\"\nfn f(b strings.Builder) strings.Builder {\n  b.grow(1)\n}\n",
			wantWsk: "function f is pure, so it cannot call b.grow, a method of a Go value, which cannot be shown to have no side effects; declare it as effect fn"},
		{name: "a pipe into a method of a Go value",
			gp:      callGo,
			wsk:     "import go \"strings\"\nfn f(b strings.Builder) strings.Builder {\n  1 |> b.grow\n}\n",
			wantWsk: "cannot call b.grow, a method of a Go value"},
		{name: "a method of a Go value bound to a name and called",
			gp:      callGo,
			wsk:     "import go \"strings\"\nfn f(b strings.Builder) strings.Builder {\n  m := b.grow\n  m(1)\n}\n",
			wantWsk: "function f is pure, so it cannot call m, which has side effects"},
		{name: "an effect function calls a method of a Go value",
			gp:  callGo,
			wsk: "import go \"strings\"\neffect fn f(b strings.Builder) strings.Builder {\n  b.grow(1)\n}\n"},
	})
}

// strictErrsWithin is strictErrs that fails the test when it does not answer
// in time: a recursive generic type must not make the check loop.
func strictErrsWithin(t *testing.T, src string) string {
	t.Helper()
	done := make(chan string, 1)
	go func() { done <- strictErrs(t, src, true, nil) }()
	select {
	case got := <-done:
		return got
	case <-time.After(5 * time.Second):
		t.Fatalf("the strict check did not finish in 5s")
		return ""
	}
}

// A generic type that instantiates itself with ever larger arguments is looked
// into once, so the check ends; a pure function given as a type argument is
// still found.
func TestStrictModeTerminatesOnAnExpandingGenericType(t *testing.T) {
	t.Parallel()
	const holds = "cannot be shown to hold only pure functions of type "
	for _, tc := range []struct {
		name, wsk, want string
	}{
		{"an expanding type",
			"type Nest[T] struct { next List[Nest[List[T]]] }\nfn f(g Dynamic) Int {\n  x Nest[Int] := g\n  0\n}\n",
			""},
		{"an expanding type holding a function argument",
			"type Nest[T] struct { next List[Nest[List[T]]] }\nfn f(g Dynamic) Int {\n  x Nest[fn(Int) Int] := g\n  0\n}\n",
			holds},
		{"a generic field given a pure function",
			"type Box[T] struct { v T }\nfn f(g Dynamic) Int {\n  x Box[fn(Int) Int] := g\n  0\n}\n",
			holds},
		{"a generic field given an int",
			"type Box[T] struct { v T }\nfn f(g Dynamic) Int {\n  x Box[Int] := g\n  0\n}\n",
			""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := strictErrsWithin(t, tc.wsk)
			switch {
			case tc.want == "" && got != "":
				t.Errorf("unexpected errors:\n%s", got)
			case tc.want != "" && !strings.Contains(got, tc.want):
				t.Errorf("errors = %q, want one containing %q", got, tc.want)
			}
		})
	}
}

// A value whose type is only partly unknown is refused where the type holds a
// pure function at the unknown place.
func TestStrictModeRefusesAPartlyUnknownValueWhereAPureFunctionIsHeld(t *testing.T) {
	t.Parallel()
	const partly = "holds values of no known type, so it cannot be shown to hold only pure functions of type "
	runStrictCases(t, []strictCase{
		{name: "a list of unknowns bound as a list of pure functions",
			wsk:     "fn run(xs List[Dynamic]) Int {\n  ys List[fn(Int) Int] := xs\n  0\n}\n",
			wantWsk: "the binding ys: xs " + partly + "List[fn(Int) Int]; give it a type, for instance by reading it with decode"},
		{name: "a list of unknowns passed as a list of pure functions",
			wsk:     "fn use(fs List[fn(Int) Int]) Int { 1 }\nfn run(xs List[Dynamic]) Int { use(xs) }\n",
			wantWsk: "Argument 1: xs " + partly + "List[fn(Int) Int]"},
		{name: "a tuple with an unknown member returned as a tuple holding a pure function",
			wsk:     "fn pick(g Dynamic) (Int, fn(Int) Int) { (0, g) }\n",
			wantWsk: "the result of pick: (0, g) " + partly + "(Int, fn(Int) Int)"},
		{name: "a list of unknowns bound as a list of ints",
			wsk: "fn run(xs List[Dynamic]) Int {\n  ys List[Int] := xs\n  0\n}\n"},
		{name: "a list of unknowns bound as a list of unknowns",
			wsk: "fn run(xs List[Dynamic]) Int {\n  ys List[Dynamic] := xs\n  0\n}\n"},
		{name: "a function giving back an unknown, bound as one giving back a pure function",
			wsk:     "fn run(h fn(Int) Dynamic) Int {\n  k fn(Int) fn(Int) Int := h\n  0\n}\n",
			wantWsk: "the binding k: h gives back a value of no known type, so it cannot be shown to be a pure function of type fn(Int) fn(Int) Int"},
		{name: "a function taking an unknown, bound as one taking a pure function",
			wsk: "fn run(h fn(Dynamic) Int) Int {\n  k fn(fn(Int) Int) Int := h\n  0\n}\n"},
		{name: "a lambda without annotations passed as a pure function",
			wsk: "fn run(xs List[Int]) List[Int] { map(xs, fn(x) { x + 1 }) }\n"},
		{name: "a list of unknowns bound as a list of functions with effects",
			wsk: "effect fn run(xs List[Dynamic]) Int {\n  ys List[effect fn(Int) Int] := xs\n  0\n}\n"},
	})
}

// A builtin named has no function type, and a pure one is pure all the same.
func TestStrictModeAllowsAComposedPureBuiltin(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "two pure builtins", wsk: "fn f() {\n  g := upper >> trim\n  _ := g(\" a \")\n}\n"},
		{name: "two pure builtins the other way", wsk: "fn f() {\n  g := trim << upper\n  _ := g(\" a \")\n}\n"},
		{name: "an unknown value with a pure builtin", wsk: "fn f(h Dynamic) {\n  g := upper >> h\n  _ := g(\"a\")\n}\n",
			wantWsk: "which has side effects"},
	})
}

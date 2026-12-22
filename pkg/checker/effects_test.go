package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// effectErrs checks src as Whisker and answers the errors, one to a line.
func effectErrs(t *testing.T, src string) string {
	t.Helper()
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v\n%s", perrs, src)
	}
	_, errs := checker.New().Check(prog)
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	return b.String()
}

type effectCase struct {
	name string
	wsk  string
	// want is what the errors must contain; "" means there must be none.
	want string
}

func runEffectCases(t *testing.T, cases []effectCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := effectErrs(t, tc.wsk)
			if tc.want == "" {
				if got != "" {
					t.Errorf("unexpected errors:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("errors = %q, want one containing %q", got, tc.want)
			}
		})
	}
}

func TestStrictEffectsCalls(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "a pure function cannot print",
			wsk:  "fn f(x Int) Int {\n  print(x)\n  x\n}\n",
			want: "function f is pure, so it cannot call print, which has side effects; declare it as effect fn"},
		{name: "an effect function can print",
			wsk: "effect fn f(x Int) Int {\n  print(x)\n  x\n}\n"},
		{name: "the top level can print",
			wsk: "print(1)\nexit(0)\n"},
		{name: "exit is an effect",
			wsk:  "fn f() {\n  exit(1)\n}\n",
			want: "cannot call exit"},
		{name: "an assertion is an effect",
			wsk:  "fn f(x Int) {\n  assert(x > 0)\n}\n",
			want: "cannot call assert"},
		{name: "a test is an effect without the marker",
			wsk: "fn testA() {\n  assert(1 == 1)\n  print(1)\n}\nfn exampleB() {\n  print(1)\n}\n"},
		{name: "Err makes a value and is pure",
			wsk: "fn f(x Int) Result[Int, String] {\n  Err(\"no\")\n}\n"},
		{name: "a pure function cannot call an effect function",
			wsk:  "effect fn show(x Int) {\n  print(x)\n}\nfn f(x Int) {\n  show(x)\n}\n",
			want: "function f is pure, so it cannot call show, which has side effects"},
		{name: "an effect function can call one",
			wsk: "effect fn show(x Int) {\n  print(x)\n}\neffect fn f(x Int) {\n  show(x)\n}\nshow(1)\n"},
		{name: "a pure function can call a pure one",
			wsk: "fn double(x Int) Int { x * 2 }\nfn f(x Int) Int { double(x) + len([1]) }\n"},
		{name: "a pipe into an effect builtin is a call",
			wsk:  "fn f(x Int) {\n  x |> print\n}\n",
			want: "cannot call print"},
	})
}

func TestStrictEffectsPackages(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "a pure function cannot use a Go package",
			wsk:  "import go \"strings\"\nfn f(s String) String {\n  strings.toUpper(s)\n}\n",
			want: "cannot call strings.toUpper"},
		{name: "an effect function can use a Go package",
			wsk: "import go \"strings\"\neffect fn f(s String) String {\n  strings.toUpper(s)\n}\n"},
	})
}

func TestStrictEffectsFunctionValues(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "naming an effect function in a pure body is allowed",
			wsk: "effect fn show(x Int) {\n  print(x)\n}\nfn pick() effect fn(Int) {\n  show\n}\n"},
		{name: "an effect function is not a pure argument",
			wsk:  "effect fn show(x Int) {\n  print(x)\n}\nfn twice(f fn(Int), x Int) {\n  f(x)\n}\ntwice(show, 1)\n",
			want: "Argument 1: expected fn(Int) but got effect fn(Int)"},
		{name: "an effect function fits an effect parameter",
			wsk: "effect fn show(x Int) {\n  print(x)\n}\neffect fn twice(f effect fn(Int), x Int) {\n  f(x)\n  f(x)\n}\ntwice(show, 1)\n"},
		{name: "a pure function fits an effect parameter",
			wsk: "fn inc(x Int) Int { x + 1 }\neffect fn run(f effect fn(Int) Int, x Int) {\n  print(f(x))\n}\nrun(inc, 1)\n"},
		{name: "a pure function cannot call an effect parameter",
			wsk:  "fn run(f effect fn(Int), x Int) {\n  f(x)\n}\n",
			want: "cannot call f, which has side effects"},
		{name: "an effect function is not a pure binding",
			wsk:  "effect fn show(x Int) {\n  print(x)\n}\nf fn(Int) := show\n",
			want: "declared as fn(Int)"},
		{name: "an effect function is not a pure result",
			wsk:  "effect fn show(x Int) {\n  print(x)\n}\nfn pick() fn(Int) {\n  show\n}\n",
			want: "side effects"},
		{name: "an effect function is not a pure struct field",
			wsk:  "effect fn show(x Int) {\n  print(x)\n}\ntype H struct { f fn(Int) }\nh := H(show)\n",
			want: "side effects"},
		{name: "an effect function can be mapped in an effect context",
			wsk: "effect fn show(x Int) Int {\n  print(x)\n  x\n}\nprint(map([1], show))\neffect fn f() {\n  print(map([1], show))\n}\n"},
		{name: "mapping an effect function is an effect",
			wsk:  "effect fn show(x Int) Int {\n  print(x)\n  x\n}\nfn f() List {\n  map([1], show)\n}\n",
			want: "function f is pure, so it cannot call map with a function that has side effects"},
		{name: "mapping an effect builtin is an effect",
			wsk:  "fn f() {\n  map([1], print)\n}\n",
			want: "cannot call map with a function that has side effects"},
		{name: "each takes effects",
			wsk: "effect fn show(x Int) {\n  print(x)\n}\neach([1], show)\neach([1], fn(x Int) { print(x) })\n"},
		{name: "filter and fold and flatMap take the effect of the callback",
			wsk:  "fn f() {\n  filter([1], fn(x Int) { print(x)\n true })\n}\nfn g() {\n  fold([1], 0, fn(a Int, x Int) { print(x)\n a })\n}\nfn h() {\n  flatMap([1], fn(x Int) { print(x)\n [x] })\n}\n",
			want: "function h is pure, so it cannot call flatMap with a function that has side effects"},
		{name: "a lambda that maps an effect function is an effect lambda",
			wsk:  "fn f() {\n  g := fn(xs List) { map(xs, print) }\n  g([1])\n}\n",
			want: "function f is pure, so it cannot call g, which has side effects"},
		{name: "decodeMap and decodeMap2 and decodeAndThen take the effect of the callback",
			wsk:  "fn f() Decoder[Int] {\n  decodeMap(fn(x Int) { print(x)\n x }, asInt)\n}\n",
			want: "function f is pure, so it cannot call decodeMap with a function that has side effects"},
		{name: "decodeMap3 takes the effect of the callback",
			wsk:  "fn f() Decoder[Int] {\n  decodeMap3(fn(a Int, b Int, c Int) { print(a)\n a }, asInt, asInt, asInt)\n}\n",
			want: "function f is pure, so it cannot call decodeMap3 with a function that has side effects"},
		{name: "decodeAndThen takes the effect of the callback",
			wsk:  "fn f() Decoder[Int] {\n  decodeAndThen(fn(x Int) { print(x)\n decodeSucceed(x) }, asInt)\n}\n",
			want: "function f is pure, so it cannot call decodeAndThen with a function that has side effects"},
		{name: "a pure function may build and apply decoders",
			wsk: "fn f(v Dynamic) Result[Int, String] {\n  decode(field(\"a\", asInt), v)\n}\n"},
		{name: "a pure lambda can be mapped",
			wsk: "print(map([1], fn(x Int) { x * 2 }))\n"},
		{name: "an unknown value may be called",
			// Nothing is known of f, so what it does cannot be judged: the
			// gradual escape hatch.
			wsk: "fn run() {\n  g := fn(f) { f(1) }\n  g(print)\n}\n"},
	})
}

func TestStrictEffectsLambdas(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "a lambda that prints is inferred to have effects",
			wsk: "f := fn(x Int) { print(x) }\nf(1)\neach([1], f)\n"},
		{name: "an inferred effect lambda cannot be called by a pure function",
			wsk:  "fn g() {\n  f := fn(x Int) { print(x) }\n  f(1)\n}\n",
			want: "function g is pure, so it cannot call f, which has side effects"},
		{name: "defining an effect lambda in a pure body is allowed",
			wsk: "fn g() effect fn(Int) {\n  fn(x Int) { print(x) }\n}\n"},
		{name: "an inferred effect lambda can be mapped at the top level",
			wsk: "print(map([1], fn(x Int) { print(x) }))\n"},
		{name: "an inferred effect lambda cannot be mapped in a pure function",
			wsk:  "fn f() {\n  map([1], fn(x Int) { print(x) })\n}\n",
			want: "function f is pure, so it cannot call map with a function that has side effects"},
		{name: "an inferred effect lambda is not a pure parameter",
			wsk:  "fn twice(f fn(Int), x Int) {\n  f(x)\n}\ntwice(fn(x Int) { print(x) }, 1)\n",
			want: "side effects"},
		{name: "a marked lambda has effects",
			wsk:  "fn f() {\n  map([1], effect fn(x Int) { 1 })\n}\n",
			want: "cannot call map with a function that has side effects"},
		{name: "a lambda that calls a pure function stays pure",
			wsk: "fn d(x Int) Int { x * 2 }\nf := fn(x Int) { d(x) }\nprint(map([1], f))\nfn g() Int { f(2) }\n"},
		{name: "a pure function may be given where an effect function is wanted",
			wsk: "effect fn run(f effect fn(Int) Int) {\n  print(f(1))\n}\nrun(fn(x Int) { x })\n"},
		{name: "an arm is part of the function around it",
			wsk:  "fn f(s String) Result[Int, String] {\n  Err(\"x\")\n}\nfn g(s String) Int {\n  match f(s) {\n    Ok(v) => v,\n    Err(e) => { print(e)\n 0 }\n  }\n}\n",
			want: "function g is pure, so it cannot call print"},
	})
}

func TestStrictEffectsContracts(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "a contract clause is pure even in an effect function",
			wsk:  "effect fn show(x Int) Bool {\n  true\n}\neffect fn f(x Int) Int\n  requires show(x)\n{\n  x\n}\n",
			want: "a contract clause must be pure, so it cannot call show"},
	})
}

// A failure is a value, so a pure function may be declared to fail and may
// make one.
func TestAPureFunctionMayFailUnderStrictEffects(t *testing.T) {
	t.Parallel()
	if got := effectErrs(t, "fn f(x Int) Result[Int, String] {\n  if x < 0 { Err(\"neg\") } else { Ok(x) }\n}\n"); got != "" {
		t.Errorf("unexpected errors:\n%s", got)
	}
}

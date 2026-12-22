package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// proves checks that src's f is proved, and counter that it has a counterexample.
func proves(t *testing.T, src string) {
	t.Helper()
	if rep := solveWith(t, mustTranslate(t, src, "f")); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v\n%s", rep, src)
	}
}

func counter(t *testing.T, src, detail string) verify.Report {
	t.Helper()
	rep := solveWith(t, mustTranslate(t, src, "f"))
	if rep.Status != verify.Counterexample || (detail != "" && rep.Detail != detail) {
		t.Errorf("want a counterexample %q, got %+v\n%s", detail, rep, src)
	}
	return rep
}

func refused(t *testing.T, src, want string) {
	t.Helper()
	_, err := translate(t, src, "f")
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want a refusal with %q, got %v\n%s", want, err, src)
	}
}

func TestALambdaBoundToALocalAndCalledIsInlined(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 1\n{\n  g := fn(y) { y + 1 }\n  g(x)\n}\n")
	counter(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 2\n{\n  g := fn(y) { y + 1 }\n  g(x)\n}\n", "")
}

func TestALambdaCalledWhereItIsWritten(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x * 2\n{\n  fn(y) { y * 2 }(x)\n}\n")
}

func TestALambdaPipedInto(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 3\n{\n  inc := fn(y) { y + 3 }\n  x |> inc\n}\n")
}

func TestALambdaCapturesTheValuesWhereItWasWritten(t *testing.T) {
	t.Parallel()
	// A local is captured with the value it had.
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + x + 1\n{\n  n := x + 1\n  add := fn(y) { y + n }\n  add(x)\n}\n")
	// A parameter is captured too.
	proves(t, "fn f(x Int, k Int) Int\n  requires x > 0 && x < 100 && k > 0 && k < 100\n  ensures result == x + k\n{\n  add := fn(y) { y + k }\n  add(x)\n}\n")
}

func TestALambdaWithABlockBody(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + x + 1\n{\n  g := fn(y) {\n    z := y + y\n    z + 1\n  }\n  g(x)\n}\n")
}

func TestALambdaThatTakesAFunction(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 2\n{\n  inc := fn(y) { y + 1 }\n  twice := fn(g, y) { g(g(y)) }\n  twice(inc, x)\n}\n")
}

func TestAnAliasOfAFunction(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 1\n{\n  g := fn(y) { y + 1 }\n  h := g\n  h(x)\n}\n")
}

// An overflow in the body of a lambda is raised where it is applied, under the
// path condition there.
func TestAnOverflowInALambdaIsAnObligationWhereItIsApplied(t *testing.T) {
	t.Parallel()
	src := "fn f(x Int) Int\n  ensures result == result\n{\n  g := fn(y) { y + 1 }\n  g(x)\n}\n"
	rep := counter(t, src, "x = 9223372036854775807")
	if !strings.Contains(rep.Violates, "does not overflow") {
		t.Errorf("%+v", rep)
	}
	// Applied only where x is small, the same lambda cannot overflow.
	proves(t, "fn f(x Int) Int\n  ensures result == result\n{\n  g := fn(y) { y + 1 }\n  if x < 100 && x > 0 { g(x) } else { 0 }\n}\n")
	// A division in a lambda is a divisor obligation, on the branch it is applied in.
	counter(t, "fn f(x Int, d Int) Int\n  ensures result == result\n{\n  q := fn(y) { x / y }\n  q(d)\n}\n", "")
	proves(t, "fn f(x Int, d Int) Int\n  requires x > 0 && x < 100\n  ensures result == result\n{\n  q := fn(y) { x / y }\n  if d > 0 { q(d) } else { 0 }\n}\n")
}

func TestANamedFunctionUsedAsAValueIsAppliedByItsContract(t *testing.T) {
	t.Parallel()
	const g = "fn g(n Int) Int\n  requires n > 0 && n < 100\n  ensures result == n + 1\n{\n  n + 1\n}\n\n"
	proves(t, g+"fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 1\n{\n  h := g\n  h(x)\n}\n")
	// The requires of g is proved where it is applied.
	rep := counter(t, g+"fn f(x Int) Int\n  ensures result == result\n{\n  h := g\n  h(x)\n}\n", "")
	if rep.Violates == "" || !strings.Contains(rep.Violates, "requires") {
		t.Errorf("%+v", rep)
	}
	// Applied by a lambda that is given it.
	proves(t, g+"fn f(x Int) Int\n  requires x > 0 && x < 100\n  ensures result == x + 1\n{\n  ap := fn(h, y) { h(y) }\n  ap(g, x)\n}\n")
}

func TestAFunctionTypedParameterIsAnUninterpretedFunction(t *testing.T) {
	t.Parallel()
	// Whatever pure function g is, applying it twice to the same value agrees.
	proves(t, "fn f(g fn(Int) Int, x Int) Bool\n  ensures result\n{\n  g(x) == g(x)\n}\n")
	proves(t, "fn f(g fn(Int) Int, x Int, y Int) Bool\n  requires x == y\n  ensures result\n{\n  g(x) == g(y)\n}\n")
	// Nothing else is known of it.
	counter(t, "fn f(g fn(Int) Int, x Int) Bool\n  ensures result\n{\n  g(x) > 0\n}\n", "")
	// It may take and return a list and a bool, and be called in a contract.
	proves(t, "fn f(p fn(Int) Bool, x Int) Bool\n  ensures result == p(x)\n{\n  p(x)\n}\n")
	proves(t, "fn f(g fn(List[Int]) Int, xs List[Int]) Int\n  ensures result == g(xs)\n{\n  g(xs)\n}\n")
	// Counted with a lambda around it.
	proves(t, "fn f(g fn(Int) Int, x Int) Bool\n  ensures result\n{\n  h := fn(y) { g(y) }\n  h(x) == g(x)\n}\n")
}

func TestOtherUsesOfAFunctionValueAreRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, want string }{
		"returned":   {"fn f(x Int) Int\n  ensures result == result\n{\n  g := fn(y) { y }\n  _ := g\n  1\n}\n", "used other than where it is applied"},
		"lambda arg": {"fn k(h fn(Int) Int) Int\n  ensures result == result\n{\n  h(1)\n}\n\nfn f(x Int) Int\n  ensures result == result\n{\n  k(fn(y) { y })\n}\n", "passing a function to another function is not supported"},
		"discarded":  {"fn f(x Int) Int\n  ensures result == result\n{\n  _ := fn(y) { y }\n  1\n}\n", "a lambda ("},
		"effect":     {"fn f(g effect fn(Int) Int, x Int) Int\n  ensures result == result\n{\n  1\n}\n", "side effects"},
		"tuple arg":  {"fn f(g fn((Int, Int)) Int, x Int) Int\n  ensures result == result\n{\n  1\n}\n", "takes a tuple"},
		"dict arg":   {"fn f(g fn(List[Dict[Int]]) Int, x Int) Int\n  ensures result == result\n{\n  1\n}\n", "not supported"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.src, c.want)
		})
	}
}

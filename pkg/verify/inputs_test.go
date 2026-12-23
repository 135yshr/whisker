package verify_test

import (
	"errors"
	"math"
	"os/exec"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
	"github.com/135yshr/whisker/runtime/rt"
)

// inputsOf asks the solver for up to n inputs of fn, a function of src, that
// satisfy its requires, in half of solverTime: about a second on an idle
// machine, with room for the tests that run in parallel.
func inputsOf(t *testing.T, src, fn string, n int) ([][]rt.Value, error) {
	t.Helper()
	return inputsWithin(t, src, fn, n, solverTime/2)
}

// inputsWithin is inputsOf with the solver given timeout for them all.
func inputsWithin(t *testing.T, src, fn string, n int, timeout time.Duration) ([][]rt.Value, error) {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == fn {
			return verify.Inputs(prog, info, f, z3, n, timeout)
		}
	}
	t.Fatalf("no function %s", fn)
	return nil, nil
}

func intOf(v rt.Value) int64 {
	n, _ := rt.TryAsInt(v)
	return n
}

// Each input the solver finds satisfies the requires, and no two are the
// same.
func TestInputsSatisfyTheRequires(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, `fn f(n Int, xs List[Int]) Int
  requires n % 1000 == 7 && len(xs) > 2
  requires n > 0
  ensures result > 0
{
  n
}
`, "f", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("got %d inputs: %v", len(got), got)
	}
	seen := map[string]bool{}
	for _, args := range got {
		n, xs := intOf(args[0]), args[1].(*rt.List)
		if n%1000 != 7 || n <= 0 || len(xs.Items) <= 2 {
			t.Errorf("n = %d, xs = %s does not satisfy the requires", n, xs)
		}
		key := args[0].String() + " " + args[1].String()
		if seen[key] {
			t.Errorf("%s twice", key)
		}
		seen[key] = true
	}
}

// Some of the inputs are pinned to the edges: 0, the limits, the empty list.
func TestInputsArePinnedToTheEdges(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, `fn g(n Int, xs List[Int]) Int
  requires n >= 0
  requires len(xs) < 3
  ensures result >= 0
{
  n
}
`, "g", 10)
	if err != nil {
		t.Fatal(err)
	}
	var zero, top, empty bool
	for _, args := range got {
		zero = zero || intOf(args[0]) == 0
		top = top || intOf(args[0]) == math.MaxInt64
		empty = empty || len(args[1].(*rt.List).Items) == 0
		if intOf(args[0]) < 0 || len(args[1].(*rt.List).Items) >= 3 {
			t.Errorf("%v does not satisfy the requires", args)
		}
	}
	if !zero || !top || !empty {
		t.Errorf("no 0 (%v), largest Int (%v) or empty list (%v) in %v", zero, top, empty, got)
	}
}

// A requires that calls another function is satisfied as that function is,
// and floats are finite.
func TestInputsFollowTheFunctionsTheRequiresCalls(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, `fn isEven(n Int) Bool {
  n % 2 == 0
}

fn h(n Int, x Float, u UInt, s String) Int
  requires isEven(n) && n > 1000
  requires x > 0.5 && x < 0.75
  requires u >= 3u
  requires s == "abc"
  ensures result > 0
{
  n
}
`, "h", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no inputs")
	}
	for _, args := range got {
		n, x := intOf(args[0]), args[1].(*rt.Float).Val
		u, s := args[2].(*rt.UInt).Val, args[3].(*rt.String).Val
		if n%2 != 0 || n <= 1000 || x <= 0.5 || x >= 0.75 || u < 3 || s != "abc" {
			t.Errorf("%v does not satisfy the requires", args)
		}
	}
}

// A function the requires calls that calls itself is opened a few times
// inside itself, so that the inputs satisfy it as it is.
func TestInputsSatisfyARecursiveFunctionOfTheRequires(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, `fn isSorted(xs List[Int]) Bool {
  match xs {
    [] => true,
    [a, ..rest] => match rest {
      [] => true,
      [b, .._] => a <= b && isSorted(rest)
    }
  }
}

fn first(xs List[Int]) Int
  requires len(xs) > 2 && isSorted(xs)
  ensures result <= xs[1]
{
  xs[0]
}
`, "first", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 5 {
		t.Fatalf("only %d inputs: %v", len(got), got)
	}
	for _, args := range got {
		xs := args[0].(*rt.List).Items
		sorted := len(xs) > 2
		for i := 1; i < len(xs); i++ {
			sorted = sorted && intOf(xs[i-1]) <= intOf(xs[i])
		}
		if !sorted {
			t.Errorf("%v does not satisfy the requires", args[0])
		}
	}
}

// The time given is for all the inputs together: a test that is built waits
// no longer than that for the solver, whatever it is asked.
func TestInputsAreFoundWithinTheTimeGiven(t *testing.T) {
	t.Parallel()
	got, err := inputsWithin(t, "fn f(n Int) Int\n  requires n % 1000 == 7\n  ensures result > 0\n{\n  n\n}\n", "f", 10, time.Nanosecond)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

// A function with a parameter that is a function gets no inputs: the solver
// makes no value for it, and an input with a value missing is no input.
func TestNoInputsForAFunctionParameter(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, "fn f(g fn(Int) Int, n Int) Int\n  requires n > 0\n  ensures result > 0\n{\n  n\n}\n", "f", 5)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

// No input satisfies a requires that contradicts itself.
func TestNoInputsSatisfyAContradiction(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, "fn f(n Int) Int\n  requires n > 0 && n < 0\n  ensures result > 0\n{\n  n\n}\n", "f", 5)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

// A requires verify does not translate gives no inputs, and says why.
func TestInputsOfARequiresThatIsNotTranslated(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, "fn f(n Int) Int\n  requires len(toString(n)) == 12\n  ensures result == n\n{\n  n\n}\n", "f", 5)
	var unsupported *verify.Unsupported
	if len(got) != 0 || !errors.As(err, &unsupported) {
		t.Errorf("got %v, %v", got, err)
	}
}

// A long list the solver gives shares its tails with let, and is read through
// them: an input of thirty items is one input like any other.
func TestInputsReadALongListThroughItsLets(t *testing.T) {
	t.Parallel()
	got, err := inputsOf(t, `fn f(xs List[Int]) Int
  requires len(xs) == 30
  ensures result >= 0
{
  0
}
`, "f", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no inputs")
	}
	for _, in := range got {
		if n := intOf(rt.Len(in[0])); n != 30 {
			t.Errorf("an input of %d items: %v", n, in)
		}
	}
}

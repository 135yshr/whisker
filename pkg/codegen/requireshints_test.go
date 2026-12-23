package codegen_test

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/runtime/rt"
)

// shapesSource has requires clauses of every shape a trial reads, and some it
// does not.
const shapesSource = `fn isOk(n Int) Bool {
  n > 1
}

fn f(n Int, lo Int, hi Int, xs List[Int], x Float, u UInt, c Rune, s String, m Int) Int
  requires n >= 0 && n < 100
  requires lo <= hi
  requires len(xs) > 5
  requires 0.5 < x
  requires u <= 10u
  requires c >= 'a'
  requires n != 3
  requires isOk(n)
  requires len(s) > 2
  requires m > 0 - 9223372036854775807
  requires 5 >= len(xs)
  requires lo > n
  requires lo == m
  ensures result >= 0
{
  n
}
`

// The bounds and orders a function's requires states in simple shapes are
// handed to its trial, to narrow the generators; the rest are not.
func TestATrialIsHandedTheShapesOfTheRequires(t *testing.T) {
	t.Parallel()
	code, notTried := generateTrial(t, shapesSource, "f")
	if notTried["f"] != "" {
		t.Fatalf("f is not tried: %s", notTried["f"])
	}
	for _, want := range []string{
		`rt_testing.Bound(0, ">=", rt.NewInt(0))`,
		`rt_testing.Bound(0, "<", rt.NewInt(100))`,
		`rt_testing.Order(1, "<=", 2)`,
		`rt_testing.LenBound(3, ">", 5)`,
		`rt_testing.Bound(4, ">", rt.NewFloat(0.5))`,
		`rt_testing.Bound(5, "<=", rt.NewUInt(10))`,
		`rt_testing.Bound(6, ">=", rt.NewRune(97))`,
		`rt_testing.Bound(8, ">", rt.NewInt(-9223372036854775807))`,
		`rt_testing.LenBound(3, "<=", 5)`,
		`rt_testing.Order(0, "<", 1)`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("missing %s in:\n%s", want, code)
		}
	}
	if n := strings.Count(code, "rt_testing.Bound(") + strings.Count(code, "rt_testing.LenBound(") + strings.Count(code, "rt_testing.Order("); n != 10 {
		t.Errorf("%d hints, want 10:\n%s", n, code)
	}
}

// The inputs the solver finds for a function are handed to its trial, as Go
// values, to run first; one that Go cannot write is left out.
func TestATrialIsHandedTheInputsTheSolverFound(t *testing.T) {
	t.Parallel()
	prog, ti := check(t, `fn g(n Int, xs List[String], x Float, u UInt, c Rune, b Bool) Int
  requires n > 7
  ensures result > 0
{
  n
}
`, "f.wsk")
	g := codegen.New()
	g.SetTypeInfo(ti)
	var asked []string
	g.SetInputSolver(func(fn *ast.FuncStmt, info *checker.TypeInfo) [][]rt.Value {
		if info != ti {
			t.Errorf("asked with other type information")
		}
		asked = append(asked, fn.Name)
		return [][]rt.Value{
			{rt.NewInt(8), rt.NewList(rt.NewString("a\xff"), rt.NewString("")), rt.NewFloat(0.25), rt.NewUInt(math.MaxUint64), rt.NewRune('a'), rt.NewBool(true)},
			{rt.NewInt(9), rt.NewList(), rt.NewFloat(math.Copysign(0, -1)), rt.NewUInt(0), rt.NewRune(0), rt.NewBool(false)},
		}
	})
	code, _, err := g.GenerateTrial(prog, []string{"g"})
	if err != nil {
		t.Fatal(err)
	}
	want := `rt_testing.Solved(rt.NewInt(8), rt.NewList(rt.NewString("a\xff"), rt.NewString("")), rt.NewFloat(0.25), rt.NewUInt(18446744073709551615), rt.NewRune(97), rt.NewBool(true))`
	if !strings.Contains(code, want) {
		t.Errorf("missing %s in:\n%s", want, code)
	}
	if strings.Contains(code, "rt.NewInt(9)") {
		t.Errorf("an input with -0.0 is written:\n%s", code)
	}
	if len(asked) != 1 || asked[0] != "g" {
		t.Errorf("asked of %v", asked)
	}
}

// A len the program defines is not the length of a list, and a requires that
// calls it narrows nothing: the trial keeps every list and lets the requires
// refuse what it refuses.
func TestALenOfTheProgramsOwnNarrowsNothing(t *testing.T) {
	t.Parallel()
	src := "fn len(xs List[Int]) Int {\n  0\n}\n\n" +
		"fn f(xs List[Int]) List[Int]\n  requires len(xs) == 0\n  ensures result == []\n{\n  xs\n}\n"
	code, notTried := generateTrial(t, src, "f")
	if notTried["f"] != "" {
		t.Fatalf("f is not tried: %s", notTried["f"])
	}
	if strings.Contains(code, "rt_testing.LenBound(") {
		t.Errorf("a length hint from a len of the program's own:\n%s", code)
	}
}

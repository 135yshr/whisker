package codegen_test

import (
	"strings"
	"testing"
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

package verify_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A function that calls itself on an integer that decreases from a lower bound
// its requires gives is proved by induction on that integer: the call is
// replaced by the function's own contract once the solver has shown the
// argument is below the parameter and not below the bound.
func TestRecursionOnADecreasingInteger(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, fn string }{
		"sum to n":       {"fn sumTo(n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n == 0 { true } else { sumTo(n - 1) }\n}\n", "sumTo"},
		"strict bound":   {"fn down(n Int) Bool\n  requires n > 0\n  ensures result == true\n{\n  if n == 1 { true } else { down(n - 1) }\n}\n", "down"},
		"negative bound": {"fn up(n Int) Bool\n  requires n >= -5\n  ensures result == true\n{\n  if n <= -5 { true } else { up(n - 1) }\n}\n", "up"},
		"step of two":    {"fn two(n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n < 2 { true } else { two(n - 2) }\n}\n", "two"},
		"other param":    {"fn g(a Int, n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n == 0 { true } else { g(a, n - 1) }\n}\n", "g"},
		"unsigned":       {"fn u(n UInt) Bool\n  ensures result == true\n{\n  if n == 0u { true } else { u(n - 1u) }\n}\n", "u"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := mustTranslate(t, tc.src, tc.fn)
			decrease := 0
			for _, o := range v.Obligations {
				if o.Kind == "decrease" {
					decrease++
				}
			}
			if decrease != 1 {
				t.Errorf("want one decrease obligation, got %d", decrease)
			}
			if len(v.Calls) != 0 {
				t.Errorf("calls %v: the function's own contract is not a callee's", v.Calls)
			}
			if rep := solveWith(t, v); rep.Status != verify.Proved {
				t.Errorf("should be proved: %+v", rep)
			}
		})
	}
}

// The issue's example is translated, with the decrease and the overflow of
// n * fact(n - 1) as obligations of their own (z3 takes ten seconds over the
// multiplication, so no unit test waits on it).
func TestFactIsTranslated(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn fact(n Int) Int\n  requires n >= 0\n  ensures result >= 1\n{\n  if n == 0 { 1 } else { n * fact(n - 1) }\n}\n", "fact")
	kinds := map[string]int{}
	for _, o := range v.Obligations {
		kinds[o.Kind]++
	}
	if kinds["decrease"] != 1 || kinds["overflow"] < 2 || kinds["call"] != 1 || kinds["ensures"] != 1 {
		t.Errorf("obligations %v", kinds)
	}
}

// An argument that does not decrease, that can go below the bound, or that has
// no bound is never proved.
func TestRecursionThatDoesNotDecreaseIsNotProved(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"below the bound": "fn f(n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n == 100 { true } else { f(n - 1) }\n}\n",
		"increases":       "fn f(n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n == 0 { true } else { f(n + 1) }\n}\n",
		"no lower bound":  "fn f(n Int) Bool\n  ensures result == true\n{\n  if n == 0 { true } else { f(n - 1) }\n}\n",
		"upper bound":     "fn f(n Int) Bool\n  requires n <= 10\n  ensures result == true\n{\n  if n == 0 { true } else { f(n - 1) }\n}\n",
		"same argument":   "fn f(n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  f(n)\n}\n",
		"other param":     "fn f(a Int, n Int) Bool\n  requires n >= 0\n  ensures result == true\n{\n  if n == 0 { true } else { f(a - 1, n) }\n}\n",
		"two measures":    "fn f(a Int, b Int) Bool\n  requires a >= 0\n  requires b >= 0\n  ensures result == true\n{\n  if a == 0 { true } else { if b == 0 { f(a - 1, b + 5) } else { f(a + 5, b - 1) } }\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v, err := translate(t, src, "f")
			var u *verify.Unsupported
			if errors.As(err, &u) {
				if !strings.Contains(u.Reason, "recursion") {
					t.Errorf("want recursion refused, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if rep := solveWith(t, v); rep.Status == verify.Proved {
				t.Errorf("must not be proved: %+v", rep)
			}
		})
	}
}

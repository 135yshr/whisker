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

// What the solver finds where a function calls itself rests on what the call
// promises, not on what it returns, and an integer that does not fall at a call
// breaks no contract. So neither is a counterexample until the calls, opened,
// show the function breaks its contract on that input: each of these keeps its
// contract on every input the solver can be made to find.
func TestACounterexampleThatRestsOnASelfCallIsNotReportedUnconfirmed(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, fn string }{
		"no measure tried falls": {"fn near(n Int) Int\n  requires n >= -100 && n <= 100\n  ensures result == 7\n{\n  if n == 0 { 7 } else { if n > 0 { near(-n) } else { near(-n - 1) } }\n}\n", "near"},
		"with no ensures":        {"fn near(n Int) Int\n  requires n >= -100 && n <= 100\n{\n  if n == 0 { 7 } else { if n > 0 { near(-n) } else { near(-n - 1) } }\n}\n", "near"},
		"a promise too weak":     {"fn sum(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result >= n\n{\n  if n == 0 { 0 } else { n + sum(n - 1) }\n}\n", "sum"},
		"never the value":        {"fn twice(n Int) Int\n  requires n >= 0 && n <= 50\n  ensures result != 7\n{\n  if n == 0 { 0 } else { 2 + twice(n - 1) }\n}\n", "twice"},
		"the rest of a list":     {"fn count(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [_, ..rest] => 1 + count(rest)\n  }\n}\n", "count"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := solveWith(t, mustTranslate(t, tc.src, tc.fn)); rep.Status != verify.Unknown || len(rep.Args) == 0 {
				t.Errorf("want unknown, with the input kept for a run, got %+v", rep)
			}
		})
	}
}

// One the calls, opened, do break on is still reported, by what the function
// returns and not only at the end of the recursion.
func TestACounterexampleThroughASelfCallIsConfirmed(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, fn string }{
		"the end":            {"fn f(n Int) Int\n  requires n >= 0\n  ensures result > 0\n{\n  if n == 0 { 0 } else { f(n - 1) }\n}\n", "f"},
		"a call":             {"fn f(n Int) Int\n  requires n >= 0 && n <= 50\n  ensures result <= 9\n{\n  if n == 0 { 0 } else { if n == 5 { 100 + f(n - 1) } else { min9(f(n - 1)) } }\n}\n\nfn min9(n Int) Int { if n < 9 { n } else { 9 } }\n", "f"},
		"the rest of a list": {"fn zero(xs List[Int]) Int\n  ensures result == len(xs)\n{\n  match xs {\n    [] => 0,\n    [_, ..rest] => zero(rest)\n  }\n}\n", "zero"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := solveWith(t, mustTranslate(t, tc.src, tc.fn)); rep.Status != verify.Counterexample {
				t.Errorf("want a counterexample, got %+v", rep)
			}
		})
	}
}

// Where the first integer a call changes does not fall at every call, or none
// has a lower bound, a measure is looked for: a parameter that falls or rises,
// the length of a list or a string, or several of them, compared as the words
// of a dictionary are.
func TestRecursionOnAnotherMeasure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, fn string }{
		"the second parameter falls": {`fn gcd(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result >= 0
{
  if b == 0 { a } else { gcd(b, a % b) }
}
`, "gcd"},
		"a parameter rises": {`fn upto(i Int, n Int) Int
  requires i >= 0 && i <= n && n <= 1000
  ensures result == n
{
  if i == n { i } else { upto(i + 1, n) }
}
`, "upto"},
		"either end moves": {`fn bin(lo Int, hi Int, x Int) Int
  requires lo >= 0 && hi >= lo && hi <= 1000000
  ensures result >= 0
{
  if lo == hi { lo } else {
    mid := lo + (hi - lo) / 2
    if x <= mid { bin(lo, mid, x) } else { bin(mid + 1, hi, x) }
  }
}
`, "bin"},
		"one or the other falls": {`fn subGcd(a Int, b Int) Int
  requires a > 0 && b > 0
  ensures result > 0
{
  if a == b { a } else { if a > b { subGcd(a - b, b) } else { subGcd(a, b - a) } }
}
`, "subGcd"},
		"two, as a dictionary has them": {`fn ackr(m Int, n Int) Int
  requires m >= 0 && n >= 0 && n <= 10
  ensures result >= 0 && result <= 10
{
  if m == 0 { n } else { if n == 0 { ackr(m - 1, 1) } else { ackr(m - 1, ackr(m, n - 1)) } }
}
`, "ackr"},
		"with no lower bound": {`fn noBound(n Int) Int
  ensures result == 0
{
  if n <= 0 { 0 } else { noBound(n - 1) }
}
`, "noBound"},
		"along a list": {`fn find(xs List[Int], i Int) Int
  requires i >= 0
  ensures result >= 0
{
  if i >= len(xs) { 0 } else { find(xs, i + 1) }
}
`, "find"},
		"along a string": {`fn skipSpace(s String, i Int) Int
  requires i >= 0
  ensures result >= i
{
  if i >= len(s) { i } else { skipSpace(s, i + 1) }
}
`, "skipSpace"},
		"two lists": {`fn merge(xs List[Int], ys List[Int]) Int
  ensures result >= 0
{
  match (xs, ys) {
    ([], _) => 0,
    (_, []) => 0,
    ([x, ..r], [y, ..s]) => if x < y { merge(r, ys) } else { merge(xs, s) }
  }
}
`, "merge"},
		"a call on its own result": {`fn m91(n Int) Int
  ensures (n > 100 && result == n - 10) || (n <= 100 && result == 91)
{
  if n > 100 { n - 10 } else { m91(m91(n + 11)) }
}
`, "m91"},
		"a quotient": {`fn digits(n Int, base Int) Int
  requires n >= 0 && base >= 2
  ensures result >= 0 && result <= 100 
{
  if n < base { 1 } else { min100(digits(n / base, base)) }
}

fn min100(n Int) Int { if n < 100 { n } else { 100 } }
`, "digits"},
		"a remainder in a function given to map": {`fn clos(i Int, n Int, xs List[Int]) Int
  requires i >= 0 && n >= 0
  ensures result == 7
{
  if i >= n { 7 } else {
    ys := map(xs, fn(x) { if x > 0 && i > 0 { x % i } else { 0 } })
    clos(i + 1, n, ys)
  }
}
`, "clos"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := solveWith(t, mustTranslate(t, tc.src, tc.fn)); rep.Status != verify.Proved {
				t.Errorf("should be proved: %+v", rep)
			}
		})
	}
}

// Where a measure is found and the contract does not hold, or none is found,
// nothing is proved, and what no measure is read off the source of is skipped.
func TestWhatIsWrongIsNotProvedOnAnotherMeasure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		src, fn string
		skipped bool
	}{
		"swaps for ever": {`fn loop(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result == 7
{
  if a == 0 && b == 0 { 7 } else { loop(b, a) }
}
`, "loop", false},
		"kept in the end": {`fn stuck(a Int, n Int) Int
  requires a >= 0 && n >= 0
  ensures result == 7
{
  if a == 0 { 7 } else { if n > 0 { stuck(a, n - 1) } else { stuck(a, n) } }
}
`, "stuck", false},
		"a false promise": {`fn wrongGcd(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result <= 5
{
  if b == 0 { a } else { wrongGcd(b, a % b) }
}
`, "wrongGcd", false},
		"lists that take turns": {`fn swap(xs List[Int], ys List[Int]) Int
  ensures result == 7
{
  match (xs, ys) {
    ([], _) => 0,
    (_, []) => 0,
    ([x, ..r], [y, ..s]) => if x < y { swap(r, xs) } else { swap(ys, s) }
  }
}
`, "swap", true},
		"on what it was given": {`fn forever(n Int) Int
  ensures false
{
  forever(n)
}
`, "forever", true},
		"nested on the same": {`fn nest(n Int) Int
  requires n >= 0
  ensures result < 0
{
  if n == 0 { 0 - 1 } else { nest(nest(n)) }
}
`, "nest", true},
		"a negative divisor": {`fn negGcd(a Int, b Int) Int
  ensures result >= 0
{
  if b == 0 { a } else { negGcd(b, a % b) }
}
`, "negGcd", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.skipped {
				wantNoMeasure(t, tc.src, tc.fn)
				return
			}
			if rep := solveWith(t, mustTranslate(t, tc.src, tc.fn)); rep.Status == verify.Proved || rep.Status == verify.Skipped {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

// An input that breaks the contract is said, where it is found on the measure
// looked for before the call that is to fall was asked about.
func TestACounterexampleOnAnotherMeasureIsReported(t *testing.T) {
	t.Parallel()
	rep := solveWith(t, mustTranslate(t, "fn upDiv(i Int, n Int) Int\n  requires n >= 0 && n <= 10\n{\n  if i >= n { 100 / (n - 5) } else { upDiv(i + 1, n) }\n}\n", "upDiv"))
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the divisor in 100 / (n - 5) is not zero") {
		t.Errorf("got %+v", rep)
	}
}

// wantNoMeasure checks that fn of src is skipped for its recursion: at once,
// where a call changes nothing a measure is of, or when none is found.
func wantNoMeasure(t *testing.T, src, fn string) {
	t.Helper()
	v, err := translateIn(t, src, fn)
	reason := ""
	if err != nil {
		reason = err.Error()
	} else if rep := solveWith(t, v); rep.Status == verify.Skipped {
		reason = rep.Detail
	}
	if !strings.Contains(reason, "recursion") {
		t.Errorf("want %s skipped for its recursion, got %q", fn, reason)
	}
}

package cli

import (
	"strings"
	"testing"
)

// What a property's run does where the solver's numbers do otherwise is not
// proved away: each property proved here passes `whisker test`, and each that
// fails it is not proved. A Float division by zero stops a run, and a constant
// -1.0 * 0.0 is 0.0 in the Go it is compiled to.
func TestVerifyAgreesWithTheRunOnFloats(t *testing.T) {
	t.Parallel()
	needZ3(t)
	source := `fn inv(x Float) Float {
  1.0 / x
}

fn twice(x Float) Float {
  inv(x) + inv(x)
}

fn folded() Float {
  -1.0 * 0.0
}

fn times(x Float) Float {
  -1.0 * x
}

fn intDiv(x Int, y UInt) Int
  requires x != 0
{
  100 / x + len([y / 2u])
}

fn half(x Float) Float {
  x / 2.0
}

fn needs(x Float) Float
  requires x != 0.0
{
  1.0 / x
}
`
	for name, tc := range map[string]struct {
		body string
		// want is how the line of the property starts.
		want string
	}{
		"a callee that divides": {"fn p(x Float) {\n  assert(inv(x) == inv(x) || x != x)\n}\n",
			"unknown: property propZZ (it relies on the contract of inv, which is not proved)"},
		"a callee of a callee": {"fn p(x Float) {\n  assert(twice(x) == twice(x) || x != x)\n}\n",
			"unknown: property propZZ (it relies on the contract of twice, which is not proved)"},
		"a callee that requires a divisor": {"fn p(x Float) {\n  if x != 0.0 {\n    y := needs(x)\n    assert(y == y || y != y)\n  }\n}\n",
			"proved: property propZZ"},
		"a callee that requires a divisor it is not given": {"fn p(x Float) {\n  assert(needs(x) == needs(x) || x != x)\n}\n",
			"counterexample: property propZZ ("},
		"a function passed on": {"fn p(x Float) {\n  _ := map([x], inv)\n  assert(true)\n}\n",
			"skipped: property propZZ ("},
		"its own division": {"fn p(x Float) {\n  assert(1.0 / x == 1.0 / x || x != x)\n}\n",
			"counterexample: property propZZ ("},
		"a division in a lambda": {"fn p(x Float) {\n  _ := filter([1], fn(n Int) { 1.0 / x > 0.0 })\n  assert(true)\n}\n",
			"counterexample: property propZZ ("},
		"a divisor kept from zero": {"fn p(x Float) {\n  if x != 0.0 {\n    assert(1.0 / x == 1.0 / x || x != x)\n  }\n}\n",
			"proved: property propZZ"},
		"integer division in a callee": {"fn p(x Int) {\n  if x != 0 {\n    assert(intDiv(x, 4u) == intDiv(x, 4u))\n  }\n}\n",
			"proved: property propZZ"},
		"a divisor that is not zero": {"fn p(x Float) {\n  assert(half(x) == half(x) || x != x)\n}\n",
			"proved: property propZZ"},
		"constant arithmetic": {"fn p(x Int) {\n  assertEq(folded(), times(0.0))\n}\n",
			"skipped: property propZZ ("},
		"-0.0 as written": {"fn p(x Float) {\n  assertEq(x, -0.0)\n}\n",
			"skipped: property propZZ ("},
	} {
		test := strings.Replace(tc.body, "fn p(", "fn propZZ(", 1)
		out, _ := verifyPair(t, source, test)
		if got := lineOf(out, "propZZ"); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: want %q:\n%s", name, tc.want, out)
		}
		if strings.HasPrefix(tc.want, "proved") {
			if said, ok := testRun(t, source, test); !ok {
				t.Errorf("%s: whisker test fails what verify proved:\n%s", name, said)
			}
		}
	}
}

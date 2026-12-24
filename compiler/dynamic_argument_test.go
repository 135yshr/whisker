package compiler_test

import (
	"strings"
	"testing"
)

// An argument whose type the checker does not know is held to the parameter's
// when the program runs, whether or not the function reads it: the binary and
// the playground stop with the same report (#286).
func TestAnArgumentOfUnknownTypeIsHeldToTheParameters(t *testing.T) {
	t.Parallel()
	const intGotString = "expected int but got String"
	tests := []struct{ name, src, want string }{
		{"not read", "fn k(x Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  k(d[\"a\"])\n}\nprint(g(1))\n", intGotString},
		{"a UInt is no Int", "fn k(x Int) Int { x }\nfn g(n Int) Int {\n  d := {\"a\": 1u}\n  k(d[\"a\"])\n}\nprint(g(1))\n", "expected int but got UInt"},
		{"second, by a binding", "fn k(a Int, x String) Int { a }\nfn g(n Int) Int {\n  d := {\"a\": n}\n  y := d[\"a\"]\n  k(1, y)\n}\nprint(g(1))\n", "expected string but got Int"},
		{"piped", "fn k(x Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  d[\"a\"] |> k\n}\nprint(g(1))\n", intGotString},
		{"at the top level", "fn k(x Int) Int { 7 }\nd := {\"a\": \"s\"}\nprint(k(d[\"a\"]))\n", intGotString},
		{"held by a partial application", "fn k(x Int, y Int) Int { y }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  f := k(d[\"a\"])\n  n\n}\nprint(g(1))\n", intGotString},
		{"given to a partial application", "fn k(x Int, y Int) Int { x }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  f := k(1)\n  f(d[\"a\"])\n}\nprint(g(1))\n", intGotString},
		{"piped into a partial application", "fn k(x Int, y Int) Int { y }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  f := d[\"a\"] |> k\n  n\n}\nprint(g(1))\n", intGotString},
		{"held at the top level", "fn k(x Int, y Int) Int { y }\nd := {\"a\": \"s\"}\nf := k(d[\"a\"])\nprint(7)\n", intGotString},
		{"by way of a function value", "fn k(x Int, y Int) Int { y }\nd := {\"a\": \"s\"}\nh := k\nf := h(d[\"a\"])\nprint(f(1))\n", intGotString},
		{"by way of a function bound to a name", "fn k(x Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  h := k\n  h(d[\"a\"])\n}\nprint(g(1))\n", intGotString},
		{"by way of a partial application of one", "fn k(x Int, y Int) Int { y }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  h := k\n  f := h(d[\"a\"])\n  f(1)\n}\nprint(g(1))\n", intGotString},
		{"before the next argument is worked out", "fn k(x Int, y Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  k(d[\"a\"], n / (n - n))\n}\nprint(g(1))\n", intGotString},
		{"after the one before it is", "fn k(x Int, y Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  k(n / (n - n), d[\"a\"])\n}\nprint(g(1))\n", "Division by zero"},
		{"before the next in a partial application", "fn k(x Int, y Int, z Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  f := k(d[\"a\"], n / (n - n))\n  7\n}\nprint(g(1))\n", intGotString},
		{"before the next in a partial application at the top level", "fn k(x Int, y Int, z Int) Int { 7 }\nn := 1\nd := {\"a\": \"s\"}\nf := k(d[\"a\"], n / (n - n))\nprint(7)\n", intGotString},
		{"after the one before it is, in one at the top level", "fn k(x Int, y Int, z Int) Int { 7 }\nn := 1\nd := {\"a\": \"s\"}\nf := k(n / (n - n), d[\"a\"])\nprint(7)\n", "Division by zero"},
		{"before the next in a pipe", "fn k(x Int, y Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  d[\"a\"] |> k(n / (n - n))\n}\nprint(g(1))\n", intGotString},
		{"before the next in a tail call", "fn g(n Int, x Int, y Int) Int {\n  d := {\"a\": \"s\"}\n  if n == 0 { 7 } else { g(d[\"a\"], x / (x - x), y) }\n}\nprint(g(1, 1, 1))\n", intGotString},
		{"before the next at the top level", "fn k(x Int, y Int) Int { 7 }\nd := {\"a\": \"s\"}\nprint(k(d[\"a\"], 1 / (len([1]) - 1)))\n", intGotString},
		{"after the rest, through a name", "fn k(x Int, y Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  h := k\n  h(d[\"a\"], n / (n - n))\n}\nprint(g(1))\n", "Division by zero"},
		{"in a callback", "fn k(x Int) Int { 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  len(map([d[\"a\"]], k))\n}\nprint(g(1))\n", intGotString},
		{"in a tail call", "fn g(n Int, x Int) Int {\n  d := {\"a\": \"s\"}\n  if n == 0 { 7 } else { g(n - 1, d[\"a\"]) }\n}\nprint(g(1, 1))\n", intGotString},
		{"before the contract", "fn k(x Int) Int\n  requires x > 0\n{ 7 }\nfn g(n Int) Int {\n  d := {\"a\": \"s\"}\n  k(d[\"a\"])\n}\nprint(g(1))\n", intGotString},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bin, in := runBinary(t, tt.src), runInterp(t, tt.src)
			if bin != in {
				t.Errorf("binary %+v\nplayground %+v", bin, in)
			}
			if !strings.Contains(bin.stderr, tt.want) || bin.status == 0 || bin.stdout != "" {
				t.Errorf("got %+v, want it stopped with %q", bin, tt.want)
			}
		})
	}
}

// A name of the function's own that holds the function it hides is a binding
// like any other: what it is given is held to its types when the function is
// entered, not where the partial application is written (#286).
func TestANameThatHidesTheFunctionItHoldsIsABinding(t *testing.T) {
	t.Parallel()
	const src = "fn k(x Int, y Int) Int { y }\neffect fn g() {\n  k := k\n  d := {\"a\": \"s\"}\n  f := k(d[\"a\"])\n  print(7)\n}\ng()\n"
	want := defectOutcome{stdout: "7\n"}
	if bin, in := runBinary(t, src), runInterp(t, src); bin != want || in != want {
		t.Errorf("binary %+v\nplayground %+v\nwant %+v", bin, in, want)
	}
}

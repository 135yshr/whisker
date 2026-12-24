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

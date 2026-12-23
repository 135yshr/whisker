package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/desugar"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

func typeClauseErrors(t *testing.T, src string) []string {
	t.Helper()
	prog, perrs := whisker.New(lexer.New(src, "t.wsk").Tokens()).Parse()
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	desugar.Program(prog)
	desugar.Values(prog)
	_, errs := checker.New().Check(prog)
	var out []string
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

func TestTypeClausesThatHold(t *testing.T) {
	cases := map[string]string{
		"fields, functions and bindings": `fn ordered(lo Int, hi Int) Bool { lo <= hi }
limit := 1000
type Range struct { lo Int, hi Int }
  requires ordered(lo, hi)
  requires "RANGE-2": hi < limit
print(Range(1, 2))
`,
		"a generic type": `type Pair[T ordered] struct { a T, b T }
  requires a <= b
print(Pair(1, 2))
`,
		"a constructor as a value": `type P struct { x Int }
  requires x > 0
print(map([1, 2], P))
`,
		"a value of another type with clauses": `type A struct { x Int }
  requires x > 0
type B struct { y Int }
  requires A(y).x > 0
print(B(1))
`,
		"a binding of the type itself": `type P struct { x Int }
  requires x >= 0
origin := P(0)
print(origin)
`,
		"an update of another type": `type O struct { x Int }
type P struct { x Int }
  requires ({ O(x) | x: 1 }).x > 0
print(P(1))
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if errs := typeClauseErrors(t, src); len(errs) > 0 {
				t.Errorf("errors: %q", errs)
			}
		})
	}
}

func TestTypeClausesThatAreRefused(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"not a bool": {"type R struct { x Int }\n  requires x + 1\n",
			"t.wsk:2:14: error: A contract must be a bool, got Int in the requires clause of R"},
		"an effect": {"effect fn loud(x Int) Bool {\n  print(x)\n  true\n}\ntype R struct { x Int }\n  requires loud(x)\n",
			"a contract clause must be pure"},
		"result": {"type R struct { x Int }\n  requires result > 0\n",
			"result can only be used in an ensures clause"},
		"a try": {"fn f(x Int) Option[Bool] { Some(true) }\ntype R struct { x Int }\n  requires f(x)?\n",
			"? cannot be used here"},
		"an unknown name": {"type R struct { x Int }\n  requires y > 0\n", "undefined variable y"},
		"itself": {"type R struct { x Int }\n  requires R(x).x > 0\n",
			"a requires clause of R makes a value of R: checking that value would check the clause again, for ever"},
		"itself, as a value": {"type R struct { x Int }\n  requires len(map([x], R)) > 0\n",
			"a requires clause of R makes a value of R:"},
		"itself, piped": {"type R struct { x Int }\n  requires (x |> R).x > 0\n",
			"a requires clause of R makes a value of R:"},
		"itself, through functions": {`fn build(x Int) R { R(x) }
fn ok(x Int) Bool { build(x).x > 0 }
type R struct { x Int }
  requires ok(x)
`, "a requires clause of R makes a value of R through ok and build:"},
		"itself, through a binding": {`type R struct { x Int }
  requires make(x).x > 0
make := fn(x Int) { R(x) }
`, "a requires clause of R makes a value of R through make:"},
		"itself, through a function's clause": {`type R struct { x Int }
  requires ok(x)
fn ok(x Int) Bool
  requires R(x).x > 0
{ true }
`, "a requires clause of R makes a value of R through ok:"},
		"itself, by an update": {`fn zero(r R) R { { r | x: 0 } }
type R struct { x Int }
  requires zero(origin).x == 0
origin := R(0)
`, "a requires clause of R makes a value of R through zero:"},
		"two types": {`type A struct { x Int }
  requires B(x).y > 0
type B struct { y Int }
  requires A(y).x > 0
`, "a requires clause of A makes a value of A through B:"},
		"an ID twice": {"fn f(x Int) Int\n  requires \"A-1\": x > 0\n{ x }\ntype R struct { x Int }\n  requires \"A-1\": x > 0\n",
			`requirement ID "A-1" is given to two clauses, the requires clause of f at line 2 and the requires clause of R at line 5`},
		"a nested type": {"fn f() Int {\n  type R struct { x Int }\n    requires x > 0\n  1\n}\n",
			"a type with requires clauses is declared at the top level"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			errs := typeClauseErrors(t, tc.src)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors = %q, want %q", errs, tc.want)
			}
		})
	}
}

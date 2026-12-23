package whisker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

func parseSource(t *testing.T, src string) (*ast.Program, []*whisker.ParseError) {
	t.Helper()
	return whisker.New(lexer.New(src, "t.wsk").Tokens()).Parse()
}

func structNamed(t *testing.T, prog *ast.Program, name string) *ast.StructStmt {
	t.Helper()
	for _, s := range prog.Stmts {
		if k, ok := s.(*ast.StructStmt); ok && k.Name == name {
			return k
		}
	}
	t.Fatalf("no struct %s", name)
	return nil
}

func clauses(k *ast.StructStmt) []string {
	var out []string
	for i, e := range k.Requires {
		s := ast.ExprString(e)
		if id := k.RequiresID(i); id != "" {
			s = id + ": " + s
		}
		out = append(out, s)
	}
	return out
}

func TestAStructTakesRequiresClauses(t *testing.T) {
	cases := map[string]struct {
		src  string
		want []string
	}{
		"lines": {"type R struct { lo Int, hi Int }\n  requires lo <= hi\n  requires \"RANGE-2\": hi < 1000\n",
			[]string{"lo <= hi", "RANGE-2: hi < 1000"}},
		"same line":        {"type R struct { lo Int, hi Int } requires lo <= hi requires hi < 9\n", []string{"lo <= hi", "hi < 9"}},
		"brace then lines": {"type R struct {\n  lo Int\n  hi Int\n}\n\nrequires lo <= hi\n", []string{"lo <= hi"}},
		"a comparison of a string": {"type R struct { s String }\n  requires \"abc\" == s\n",
			[]string{`"abc" == s`}},
		"parenthesised":                                     {"type R struct { lo Int, hi Int }\n  requires(lo <= hi)\n", []string{"lo <= hi"}},
		"a binding after it":                                {"type R struct { lo Int }\nrequires := 4\n", nil},
		"a typed binding after it":                          {"type R struct { lo Int }\nrequires Int := 4\n", nil},
		"a list type binding after it":                      {"type R struct { lo Int }\nrequires List[Int] := [1]\n", nil},
		"a call of a function named requires":               {"type R struct { lo Int }\nrequires(1)\nfn requires(x Int) Int { x }\n", nil},
		"a pipe from a binding named requires":              {"requires := 1\ntype R struct { lo Int }\nrequires |> print\n", nil},
		"a pipe from a typed binding named requires":        {"requires Int := 1\ntype R struct { lo Int }\nrequires |> print\n", nil},
		"a pipe from a list type binding named requires":    {"requires List[Int] := [1]\ntype R struct { lo Int }\nrequires |> print\n", nil},
		"a pipe from a destructured binding named requires": {"(a, requires) := (1, 2)\ntype R struct { lo Int }\nrequires |> print\n", nil},
		"a call of a later typed binding named requires":    {"type R struct { lo Int }\nrequires(1)\nrequires fn(Int) Int := fn(x Int) { x }\n", nil},
		"parentheses beside an unrelated destructuring":     {"type R struct { lo Int, hi Int }\n  requires(lo <= hi)\n(a, b) := (1, 2)\n", []string{"lo <= hi"}},
		"clause, then a statement":                          {"type R struct { lo Int }\n  requires lo > 0\nprint(R(1))\n", []string{"lo > 0"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			prog, errs := parseSource(t, tc.src)
			if len(errs) > 0 {
				t.Fatalf("errors: %v", errs)
			}
			got := clauses(structNamed(t, prog, "R"))
			if strings.Join(got, "; ") != strings.Join(tc.want, "; ") {
				t.Errorf("clauses = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOnlyAStructTakesClauses(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"ensures": {"type R struct { lo Int }\n  ensures lo > 0\n",
			"t.wsk:2:3: error: a type takes requires clauses, not ensures: write what holds of every value of R with requires"},
		"a sum": {"type S struct { A, B }\n  requires true\n",
			"t.wsk:2:3: error: only a struct takes requires clauses, and S is a type with variants"},
		"a new type": {"type Age Int\n  requires true\n",
			"t.wsk:2:3: error: only a struct takes requires clauses, and Age is a new type"},
		"a new type on one line": {"type Age Int requires true\n",
			"t.wsk:1:14: error: only a struct takes requires clauses, and Age is a new type"},
		"an alias": {"type N = Int\n  requires true\n  requires false\n",
			"t.wsk:2:3: error: only a struct takes requires clauses, and N is an alias"},
		"no expression": {"type R struct { lo Int }\n  requires\n",
			"t.wsk:2:3: error: expected an expression after requires"},
		"an empty ID": {"type R struct { lo Int }\n  requires \"\": lo > 0\n",
			"t.wsk:2:12: error: a requirement ID cannot be empty: write one between the quotes, or leave out the ID and its colon"},
		"more on the line": {"type R struct { lo Int }\n  requires lo > 0 print(1)\n",
			`t.wsk:2:19: error: expected end of line but got a name ("print")`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, errs := parseSource(t, tc.src)
			if len(errs) != 1 || errs[0].Error() != tc.want {
				t.Errorf("errors = %v, want one: %s", errs, tc.want)
			}
		})
	}
}

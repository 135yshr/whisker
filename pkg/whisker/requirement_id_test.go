package whisker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
)

func TestAClauseCarriesARequirementID(t *testing.T) {
	t.Parallel()
	fn := funcs(t, `fn f(s String) Bool
  requires "PASSWORD-1": len(s) > 0
  ensures "PASSWORD-2": result
  ensures "abc" == s
{
  s == "abc"
}
`)[0]
	if len(fn.Requires) != 1 || len(fn.Ensures) != 2 {
		t.Fatalf("requires=%d ensures=%d", len(fn.Requires), len(fn.Ensures))
	}
	if got := fn.RequiresID(0); got != "PASSWORD-1" {
		t.Errorf("requires ID = %q, want PASSWORD-1", got)
	}
	if got := fn.EnsuresID(0); got != "PASSWORD-2" {
		t.Errorf("ensures[0] ID = %q, want PASSWORD-2", got)
	}
	if ast.ExprString(fn.Ensures[0]) != "result" {
		t.Errorf("ensures[0] = %s, want result", ast.ExprString(fn.Ensures[0]))
	}
	// A string followed by == is an expression: the clause has no ID.
	if got := fn.EnsuresID(1); got != "" {
		t.Errorf("ensures[1] ID = %q, want none", got)
	}
	if got := ast.ExprString(fn.Ensures[1]); got != `"abc" == s` {
		t.Errorf("ensures[1] = %s", got)
	}
}

func TestAClauseWithNoIDHasNone(t *testing.T) {
	t.Parallel()
	fn := funcs(t, absWhisker)[0]
	if fn.RequiresID(0) != "" || fn.EnsuresID(0) != "" {
		t.Errorf("IDs = %q, %q, want none", fn.RequiresID(0), fn.EnsuresID(0))
	}
	// Past the clauses there are none either.
	if fn.RequiresID(5) != "" || fn.EnsuresID(-1) != "" {
		t.Error("an index past the clauses has an ID")
	}
}

func TestARequirementIDOnOneLine(t *testing.T) {
	t.Parallel()
	fn := funcs(t, "fn f(x Int) Int requires \"A-1\": x > 0 ensures \"A-2\": result > 0 {\n  x\n}\n")[0]
	if fn.RequiresID(0) != "A-1" || fn.EnsuresID(0) != "A-2" {
		t.Errorf("IDs = %q, %q", fn.RequiresID(0), fn.EnsuresID(0))
	}
}

func TestAnEmptyRequirementIDIsASyntaxError(t *testing.T) {
	t.Parallel()
	_, errs := parse("fn f(x Int) Int\n  ensures \"\": result > 0\n{\n  x\n}\n")
	if len(errs) == 0 {
		t.Fatal("expected a syntax error")
	}
	if errs[0].Pos.Line != 2 || !strings.Contains(errs[0].Message, "requirement ID") {
		t.Errorf("error = %v", errs[0])
	}
}

func TestARequirementIDNeedsAnExpression(t *testing.T) {
	t.Parallel()
	_, errs := parse("fn f(x Int) Int\n  ensures \"A-1\":\n{\n  x\n}\n")
	if len(errs) == 0 {
		t.Fatal("expected a syntax error")
	}
	if errs[0].Pos.Line != 2 || !strings.Contains(errs[0].Message, "expected an expression after") {
		t.Errorf("error = %v", errs[0])
	}
}

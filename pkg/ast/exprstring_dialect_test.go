package ast_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// firstRequires parses a program and answers the first clause of its first
// function.
func firstRequires(t *testing.T, src string) ast.Expr {
	t.Helper()
	prog, errs := whisker.Parse(src, "t.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	fn := prog.Stmts[0].(*ast.FuncStmt)
	if len(fn.Requires) == 0 {
		t.Fatal("no clause")
	}
	return fn.Requires[0]
}

// A clause is quoted in the program's own words: a builtin is written as
// Whisker spells it.
func TestAClauseNamesBuiltinsInWhiskersSpelling(t *testing.T) {
	tests := []struct {
		src  string
		want string
	}{
		{"fn f(xs List) Int\n  requires len(filter(xs, fn(x) { x > 0 })) > 1\n{\n  1\n}\n",
			"len(filter(xs, …)) > 1"},
		{"fn f(xs List) Int\n  requires contains(xs, 1) && len(map(xs, fn(x) { x })) > 0\n{\n  1\n}\n",
			"contains(xs, 1) && len(map(xs, …)) > 0"},
		{"fn f(xs List) Int\n  requires xs |> len > 0\n{\n  1\n}\n",
			"(xs |> len) > 0"},
	}
	for _, tt := range tests {
		if got := ast.ExprStringIn(firstRequires(t, tt.src), dialect.Whisker); got != tt.want {
			t.Errorf("clause = %q, want %q", got, tt.want)
		}
	}
}

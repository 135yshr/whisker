package whisker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/whisker"
)

func TestAnInvariantOfAGoLoopIsRead(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"invariant lib.sum at \"lib/lib.go:12\"\n  s >= 0 && i <= len(xs)\nfn f() Int { 1 }\n",
		"invariant lib.sum at \"lib/lib.go:12\" s >= 0 && i <= len(xs)\nfn f() Int { 1 }\n",
	} {
		prog := parseWsk(t, src)
		s, ok := prog.Stmts[0].(*ast.InvariantStmt)
		if !ok {
			t.Fatalf("%q: got %T", src, prog.Stmts[0])
		}
		if s.Target() != "lib.sum" || s.At != "lib/lib.go:12" || ast.ExprString(s.Cond) != "s >= 0 && i <= len(xs)" {
			t.Errorf("%q: got %s at %q: %s", src, s.Target(), s.At, ast.ExprString(s.Cond))
		}
		if s.AtPos.Line != 1 || s.AtPos.Column != 22 {
			t.Errorf("%q: at is at %v", src, s.AtPos)
		}
		if _, ok := prog.Stmts[1].(*ast.FuncStmt); !ok {
			t.Errorf("%q: then %T", src, prog.Stmts[1])
		}
	}
}

// invariant is a word of its own only where an invariant is written: a
// variable of that name is still one.
func TestInvariantIsAWordOnlyWhereAnInvariantIsWritten(t *testing.T) {
	t.Parallel()
	prog := parseWsk(t, "invariant := 1\nprint(invariant)\n")
	if v, ok := prog.Stmts[0].(*ast.VarStmt); !ok || v.Name != "invariant" {
		t.Errorf("got %#v", prog.Stmts[0])
	}
}

func TestAnInvariantThatIsNotWrittenWholeIsAnError(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, want string }{
		{"invariant lib.sum \"lib/lib.go:12\"\n  s >= 0\n", "expected at and the Go file and line of the loop, as at \"lib/lib.go:12\""},
		{"invariant lib.sum at\n  s >= 0\n", "expected"},
		{"invariant lib.sum at \"lib/lib.go:12\"\n", "expected an expression after invariant lib.sum at \"lib/lib.go:12\""},
		{"fn f() Int {\n  invariant lib.sum at \"lib/lib.go:12\"\n    s >= 0\n  1\n}\n", "an invariant can only be written at the top level of a program, not in a function"},
	} {
		_, errs := whisker.Parse(c.src, "p.wsk")
		var got []string
		for _, e := range errs {
			got = append(got, e.Error())
		}
		if !strings.Contains(strings.Join(got, "\n"), c.want) {
			t.Errorf("%q: got %q, want %q", c.src, got, c.want)
		}
	}
}

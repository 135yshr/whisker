package verify_test

import (
	"testing"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/checker"
	"github.com/135yshr/whisker-site/pkg/dialect"
	"github.com/135yshr/whisker-site/pkg/verify"
	"github.com/135yshr/whisker-site/pkg/whisker"
)

// A group of functions that call each other is translated together: each call
// of a member has a decrease obligation, and the members are listed as the
// group, not as callees proved on their own.
func TestMutualRecursionIsTranslatedAsAGroup(t *testing.T) {
	src := "fn isEven(n Int) Bool\n  requires n >= 0\n{\n  if n == 0 { true } else { isOdd(n - 1) }\n}\nfn isOdd(n Int) Bool\n  requires n >= 0\n{\n  if n == 0 { false } else { isEven(n - 1) }\n}\n"
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	info, cerrs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	if len(cerrs) > 0 {
		t.Fatal(cerrs)
	}
	var fns []*ast.FuncStmt
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok {
			fns = append(fns, f)
		}
	}
	vs, err := verify.TranslateGroup(prog, info, fns, verify.WithDialect(dialect.Whisker))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 {
		t.Fatalf("want two verifications, got %d", len(vs))
	}
	for i, v := range vs {
		other := fns[1-i].Name
		if len(v.Calls) != 0 || len(v.Group) != 1 || v.Group[0] != other {
			t.Errorf("%s: calls %v group %v", v.Func, v.Calls, v.Group)
		}
		decrease := 0
		for _, o := range v.Obligations {
			if o.Kind == "decrease" {
				decrease++
			}
		}
		if decrease != 1 {
			t.Errorf("%s: want one decrease obligation, got %d", v.Func, decrease)
		}
		if rep := solveWith(t, v); rep.Status != verify.Proved {
			t.Errorf("%s: %+v", v.Func, rep)
		}
	}
}

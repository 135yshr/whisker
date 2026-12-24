package whisker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

func TestParseModel(t *testing.T) {
	src := "model bank.Counter for Dict[Int]\n  get = tallyGet\n\n  // why\n  add = tallyAdd\nmodel := 1\n"
	prog, errs := whisker.New(lexer.New(src, "main.wsk").Tokens()).Parse()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if len(prog.Stmts) != 2 {
		t.Fatalf("got %d statements", len(prog.Stmts))
	}
	m, ok := prog.Stmts[0].(*ast.ModelStmt)
	if !ok || m.Target() != "bank.Counter" || m.State == nil || len(m.Methods) != 2 {
		t.Fatalf("got %#v", prog.Stmts[0])
	}
	if m.Methods[1].Method != "add" || m.Methods[1].Func != "tallyAdd" {
		t.Errorf("got %#v", m.Methods[1])
	}
}

// model is a contextual word, so it can name a binding of a type of a package.
func TestParseABindingNamedModel(t *testing.T) {
	prog, errs := whisker.New(lexer.New("model url.URL := u\n", "main.wsk").Tokens()).Parse()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if v, ok := prog.Stmts[0].(*ast.VarStmt); !ok || v.Name != "model" {
		t.Fatalf("got %#v", prog.Stmts[0])
	}
}

func TestParseModelErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"model bank.Counter\n  get = g\n", "expected for and the type of the model's state"},
		{"model bank.Counter for Int\nprint(1)\n", "model bank.Counter has no method"},
		{"fn f() Int {\n  model bank.Counter for Int\n    get = g\n  1\n}\n", "only be written at the top level"},
	}
	for _, tc := range cases {
		_, errs := whisker.New(lexer.New(tc.src, "main.wsk").Tokens()).Parse()
		var all strings.Builder
		for _, e := range errs {
			all.WriteString(e.Error() + "\n")
		}
		if !strings.Contains(all.String(), tc.want) {
			t.Errorf("%q: want %q, got %s", tc.src, tc.want, all.String())
		}
	}
}

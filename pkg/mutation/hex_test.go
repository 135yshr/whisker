package mutation_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/mutation"
)

// A hexadecimal literal is mutated by its value, as any other literal is, and
// the mutant is described in decimal.
func TestEnumerateHexLiteral(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src    string
		descIn string
	}{
		{"x := 0x7e", "int 126→0 at"},
		{"x := 0x0", "int 0→1 at"},
		{"x := 0xffu", "uint 255→0 at"},
	} {
		var ms []mutation.Mutant
		for _, m := range mutation.Enumerate(parse(t, tc.src)) {
			if m.Kind == mutation.IntBoundary {
				ms = append(ms, m)
			}
		}
		if len(ms) != 1 || !strings.Contains(ms[0].Description, tc.descIn) {
			t.Errorf("%s: mutants %v, want one described %q", tc.src, ms, tc.descIn)
		}
	}
	prog := parse(t, "x := 0x7e")
	lit := prog.Stmts[0].(*ast.VarStmt).Value.(*ast.IntLit)
	m := mutation.Enumerate(prog)[0]
	m.Apply()
	if lit.Value != 0 {
		t.Errorf("applied to %d, want 0", lit.Value)
	}
	m.Undo()
	if lit.Value != 0x7e {
		t.Errorf("undone to %d, want 126", lit.Value)
	}
}

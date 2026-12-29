package verify_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A solver that answers the same to everything stands for one that does not
// decide whether a branch is taken.
func TestDeadBranchesNotDecided(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	t.Parallel()
	prog, errs := whisker.Parse("fn f(x Int) Int\n{ if x > 10 { 1 } else { 2 } }\n", "a.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	info, terrs := checker.New().Check(prog)
	if len(terrs) > 0 {
		t.Fatal(terrs)
	}
	var fn *ast.FuncStmt
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok {
			fn = f
		}
	}
	v, err := verify.Translate(prog, info, fn)
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"unknown", "unknown; echo '(:rlimit 4000000000)'"} {
		z3 := filepath.Join(t.TempDir(), "z3")
		script := "#!/bin/sh\ncat >/dev/null\necho " + answer + "\n"
		if err := os.WriteFile(z3, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		dead, err := v.DeadBranches(z3, verify.Limit{}, true)
		if err != nil || len(dead) != 0 {
			t.Errorf("%s: got %v, %v, want no dead branch", answer, dead, err)
		}
	}
	// The branches are shown to be dead, and z3 crashes where it is asked
	// whether they are because no input meets the requires: on its last call.
	z3 := filepath.Join(t.TempDir(), "z3")
	calls := filepath.Join(filepath.Dir(z3), "calls")
	script := "#!/bin/sh\ncat >/dev/null\necho x >> '" + calls + "'\nif [ $(wc -l < '" + calls + "') -gt 2 ]; then echo 'ASSERTION VIOLATION'; exit 1; fi\necho unsat\n"
	if err := os.WriteFile(z3, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if dead, err := v.DeadBranches(z3, verify.Limit{}, true); err != nil || len(dead) != 0 {
		t.Errorf("a crash at the end: got %v, %v, want no dead branch", dead, err)
	}
}

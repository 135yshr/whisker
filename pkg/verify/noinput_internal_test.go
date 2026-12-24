package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// All that is asked of the solver to show that there is no input, and to name
// the clauses, takes one timeout, not one for each question. What is found
// stands when the time runs out while the clauses are named.
func TestNoInputIsAskedInOneTimeout(t *testing.T) {
	t.Parallel()
	const clauses = 60
	var src strings.Builder
	src.WriteString("fn f(x Int) Int\n")
	for i := range clauses {
		fmt.Fprintf(&src, "  requires x != %d\n", i)
	}
	src.WriteString("  ensures result == 1\n{ 1 }\n")
	prog, perrs := whisker.Parse(src.String(), "a.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatal(cerrs)
	}
	v, err := Translate(prog, info, prog.Stmts[len(prog.Stmts)-1].(*ast.FuncStmt))
	if err != nil {
		t.Fatal(err)
	}
	// A solver that takes its time, and says that nothing meets anything.
	dir := t.TempDir()
	z3, asked := filepath.Join(dir, "z3"), filepath.Join(dir, "asked")
	script := "#!/bin/sh\ncat >/dev/null\necho asked >>'" + asked + "'\nsleep 0.2\necho unsat\n"
	if err = os.WriteFile(z3, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(v, z3, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != Unknown || !rep.NoInput {
		t.Fatalf("got %+v", rep)
	}
	lines, err := os.ReadFile(asked)
	if err != nil {
		t.Fatal(err)
	}
	// Each question takes a fifth of a second or more, so fifteen fit in the
	// time, after the one that proves the function.
	if n := strings.Count(string(lines), "\n"); n > 20 {
		t.Errorf("the solver was asked %d times", n)
	}
}

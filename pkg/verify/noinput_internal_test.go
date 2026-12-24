package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// countingSolver is a solver that takes a fifth of a second for each question, and
// says that nothing meets anything. asked is how many it was put.
func countingSolver(t *testing.T) (z3 string, asked func() int) {
	t.Helper()
	dir := t.TempDir()
	z3, log := filepath.Join(dir, "z3"), filepath.Join(dir, "asked")
	script := "#!/bin/sh\ncat >/dev/null\necho asked >>'" + log + "'\nsleep 0.2\necho unsat\n"
	if err := os.WriteFile(z3, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return z3, func() int {
		lines, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(lines), "\n")
	}
}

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
	z3, asked := countingSolver(t)
	rep, err := Run(v, z3, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != Unknown || !rep.NoInput {
		t.Fatalf("got %+v", rep)
	}
	// Each question takes a fifth of a second or more, so fifteen fit in the
	// time, after the one that proves the function.
	if n := asked(); n > 20 {
		t.Errorf("the solver was asked %d times", n)
	}
}

// The proofs of the lemmas of encoding/json that wait for their turn are not
// put to the solver once the time is out, and those lemmas are not relied on.
func TestJSONLemmasShareADeadline(t *testing.T) {
	t.Parallel()
	z3, asked := countingSolver(t)
	atOnce := max(1, runtime.GOMAXPROCS(0))
	v := &Verification{}
	for i := range 40 * atOnce {
		v.jsonSide = append(v.jsonSide, jsonSideProof{key: fmt.Sprintf("k%d", i), script: fmt.Sprintf("(echo \"%d\")", i)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	failed, err := v.jsonFailed(ctx, z3, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if n := asked(); n > 10*atOnce || len(failed) < len(v.jsonSide)-n {
		t.Errorf("the solver was asked %d of %d, %d failed", n, len(v.jsonSide), len(failed))
	}
}

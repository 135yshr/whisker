package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// loggingSolver is a solver that says that nothing meets anything. work is the
// limit of each question it was put, in order.
func loggingSolver(t *testing.T) (z3 string, work func() []uint64) {
	t.Helper()
	dir := t.TempDir()
	z3, log := filepath.Join(dir, "z3"), filepath.Join(dir, "asked")
	script := "#!/bin/sh\ncat >/dev/null\necho \"$1\" >>'" + log + "'\necho unsat\n"
	if err := os.WriteFile(z3, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return z3, func() []uint64 {
		lines, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var out []uint64
		for l := range strings.Lines(string(lines)) {
			n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(l), "rlimit="), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
}

// The questions that name the clauses share the limit of one question, however
// many clauses there are.
func TestTheClausesNoInputMeetsShareOneLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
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
	z3, work := loggingSolver(t)
	rep, err := Run(v, z3, Limit{Steps: 3000})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != Unknown || !rep.NoInput {
		t.Fatalf("got %+v", rep)
	}
	// The proof, whether there is an input, and a question for each clause.
	limits := work()
	if len(limits) != 2+clauses {
		t.Fatalf("the solver was asked %d times, want %d", len(limits), 2+clauses)
	}
	var naming uint64
	for _, w := range limits[2:] {
		naming += w
	}
	if whole := uint64(3000); limits[0] != whole || limits[1] != whole || naming > whole {
		t.Errorf("limits %v, want %d, %d and at most %d for the rest", limits, whole, whole, whole)
	}
}

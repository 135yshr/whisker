package interpreter_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// ParDefect is a parallel whose second function divides by zero and whose third
// breaks a contract: the one reported is the second's, as the compiled program
// reports it.
const ParDefect = "fn inv(x Int) Int\n  requires x != 0\n{\n  10 / x\n}\nzero := 0\nprint(parallel(fn() { 1 }, fn() { 1 / zero }, fn() { inv(0) }))\n"

// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestParReportsTheDefectOfTheLeftmostFunctionInThePlayground(t *testing.T) {
	f := failureOf(t, ParDefect)
	if !f.Defect {
		t.Fatalf("not a defect: %+v", f)
	}
	if want := "playground.wsk:7:37: error: Division by zero"; f.Message != want {
		t.Errorf("message = %q, want %q, as the compiled program reports it", f.Message, want)
	}
}

// The playground answers parallel with the tuple the compiled program does.
func TestParPrintsInThePlaygroundWhatTheCompiledProgramPrints(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../testdata/whisker/par.wsk")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../testdata/whisker/par.golden")
	if err != nil {
		t.Fatal(err)
	}
	prog, perrs := whisker.Parse(string(src), "par.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	var out bytes.Buffer
	in := interpreter.New(&out)
	in.SetTypeInfo(ti)
	if err := in.RunSafe(prog); err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.String() != string(want) {
		t.Errorf("printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

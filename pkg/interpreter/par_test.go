package interpreter_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// The playground calls the functions of par2 .. par8 one after another, and
// prints what the compiled program prints.
func TestParNPrintsInThePlaygroundWhatTheCompiledProgramPrints(t *testing.T) {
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

// ParNDefect is a par3 whose second and third functions both raise a defect:
// the one reported is the second's, the leftmost.
const ParNDefect = "fn inv(x Int) Int\n  requires x != 0\n{\n  10 / x\n}\nzero := len([])\nprint(par3(fn() { 1 }, fn() { 1 / zero }, fn() { inv(0) }))\n"

func TestParNReportsTheDefectOfTheLeftmostFunctionInThePlayground(t *testing.T) {
	for range 20 {
		f := failureOf(t, ParNDefect)
		if !f.Defect {
			t.Fatalf("not a defect: %+v", f)
		}
		if !strings.HasPrefix(f.Message, "playground.wsk:7:33: ") || !strings.Contains(f.Message, "Division by zero") {
			t.Fatalf("message = %q, want the second function's division by zero, at 7:33, as the compiled program reports it", f.Message)
		}
	}
}

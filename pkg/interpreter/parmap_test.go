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

// The playground runs parMap one element after another, and prints what the
// compiled program prints.
func TestParMapPrintsInThePlaygroundWhatTheCompiledProgramPrints(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../testdata/whisker/parmap.wsk")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../testdata/whisker/parmap.golden")
	if err != nil {
		t.Fatal(err)
	}
	prog, perrs := whisker.Parse(string(src), "parmap.wsk")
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

// ParMapDefect is a parMap in which the elements at index 1 and 3 break the
// contract: the one reported is index 1's, as map would report it.
const ParMapDefect = "fn inv(x Int) Int\n  requires x % 10 != 0\n{\n  10 / (x % 10)\n}\nprint(parMap([1, 10, 2, 20], inv))\n"

// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestParMapReportsTheDefectOfTheLowestIndexInThePlayground(t *testing.T) {
	f := failureOf(t, ParMapDefect)
	if !f.Defect {
		t.Fatalf("not a defect: %+v", f)
	}
	if !strings.Contains(f.Message, "x = 10") || strings.Contains(f.Message, "x = 20") {
		t.Errorf("message = %q, want index 1's (x = 10)", f.Message)
	}
	if !strings.HasPrefix(f.Message, "playground.wsk:6:1: contract violated: inv requires x % 10 != 0") {
		t.Errorf("message = %q, want it at the parMap call, 6:1, as the compiled program reports it", f.Message)
	}
}

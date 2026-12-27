package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// TryContracts builds the program once and tries the contract of each
// function asked for on generated inputs: one that breaks is answered with the
// smallest input found and the seed, one that holds with the cases run, and
// one that cannot be tried with why.
func TestTryContractsTriesEachFunction(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "fn next(x Int) Int\n  requires x < 1000\n  ensures result > x + 1\n{\n  x + 1\n}\n\n" +
		"fn same(x Int) Int\n  ensures result == x\n{\n  x\n}\n\n" +
		"fn first(xs List[Int]) Option[Int]\n  ensures true\n{\n  None\n}\n\n" +
		"fn seven() Int\n  ensures result == 7\n{\n  7\n}\n"
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := whiskerCompiler().TryContracts(path, readSource(t, path), []string{"next", "same", "seven"}, 7, 50)
	if err != nil {
		t.Fatal(err)
	}
	next := got.Trials["next"]
	if next.Outcome != rttesting.TrialFailed || next.Args != "x = 0" || next.Breaks != "ensures result > x + 1" || next.Seed != 7 {
		t.Errorf("next: %+v", next)
	}
	if same := got.Trials["same"]; same.Outcome != rttesting.TrialPassed || same.Cases != 50 {
		t.Errorf("same: %+v", same)
	}
	if _, tried := got.Trials["first"]; tried {
		t.Error("first was not asked for, and was tried")
	}
	if !strings.Contains(got.NotTried["seven"], "no parameters") || len(got.Trials) != 2 {
		t.Errorf("trials %v, not tried %v", got.Trials, got.NotTried)
	}
}

// A trial is a run, and a run of the program must not have its effects: only
// declarations, and bindings that call nothing, are kept, as RunCall keeps
// them. A function that relies on a binding with a call does not build, and
// the trial of the whole program is an error.
func TestTryContractsDoesNotRunTheTopLevel(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	src := "import go \"os\"\n\n" +
		"limit := 10\n\n" +
		"fn capped(x Int) Int\n  ensures result <= limit\n{\n  if x > limit { limit } else { x }\n}\n\n" +
		"os.mkdir(\"" + filepath.ToSlash(marker) + "\", 493)\n"
	path := filepath.Join(dir, "a.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := whiskerCompiler().TryContracts(path, readSource(t, path), []string{"capped"}, 7, 20)
	if err != nil {
		t.Fatal(err)
	}
	if capped := got.Trials["capped"]; capped.Outcome != rttesting.TrialPassed {
		t.Errorf("capped: %+v", capped)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the top level ran")
	}
}

// A function whose run ends the process, as a stack that overflows does, is
// not tried, and says how the run ended; the others are tried all the same,
// each in a run of its own.
func TestTryContractsKeepsOnAfterARunThatEndsTheProcess(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	// Frames large enough for the stack to end before the steps of an input do.
	src := "import go \"example.com/app/lib\"\n\nfn deep(n Int) Int\n  ensures result >= 0\n{\n  lib.down(n)\n}\n\n" +
		"fn same(x Int) Int\n  ensures result == x\n{\n  x\n}\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "a.wsk")
	for name, text := range map[string]string{
		"a.wsk": src, "go.mod": "module example.com/app\n\ngo 1.27\n",
		"lib/taken.go": "package lib\n\n// The name the build would import the counter as.\nfunc whiskerSteps() {}\n\nvar _ = whiskerSteps\n",
		"lib/lib.go":   "package lib\n\nfunc Down(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\tvar a, b, c [64]int\n\ta[n%64] = n\n\tb[n%64] = n\n\tc[n%64] = n\n\treturn Down(n-1) + a[(n+1)%64] + b[(n+1)%64] + c[(n+1)%64]\n}\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := whiskerCompiler().TryContracts(path, readSource(t, path), []string{"deep", "same"}, 7, 20)
	if err != nil {
		t.Fatal(err)
	}
	if same := got.Trials["same"]; same.Outcome != rttesting.TrialPassed {
		t.Errorf("same: %+v", same)
	}
	if !strings.Contains(got.NotTried["deep"], "stack") {
		t.Errorf("deep: %q, trials %v", got.NotTried["deep"], got.Trials)
	}
}

// With nothing to try, nothing is built: the answer comes without the Go
// toolchain, so it runs under -short too.
func TestTryContractsWithNothingToTryBuildsNothing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte("fn seven() Int\n  ensures result == 7\n{\n  7\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := compilerIn(withEnv("PATH=")).TryContracts(path, readSource(t, path), []string{"seven"}, 7, 20)
	if err != nil || len(got.Trials) != 0 || got.NotTried["seven"] == "" {
		t.Errorf("got %+v, %v", got, err)
	}
}

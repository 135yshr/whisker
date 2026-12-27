package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// runWithCompanion builds m_test.wsk beside m.wsk, as `whisker test` does, and
// runs it. It returns the output and whether the run failed.
func runWithCompanion(t *testing.T, source, test string, env ...string) (output string, failed bool) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.wsk"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(dir, "m_test.wsk")
	if err := os.WriteFile(testPath, []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, goenv.Exe("m.bin"))
	if err := whiskerCompiler().BuildTest(testPath, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(isolatedEnv(), env...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err != nil
}

const anyTest = "testNothing := test(\"test_nothing\", fn() {\n  assert(true)\n})\n"

func TestContractOfAPureFunctionIsTriedAutomatically(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, `
fn clamp(x Int) Int
  requires x > 0
  ensures result >= 0
  ensures result <= 100
{
  if x > 100 { 100 } else { x }
}
`, anyTest)
	if failed || !strings.Contains(out, "PASS: contract of clamp (100 cases)") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

func TestABrokenContractIsFalsifiedAndShrunk(t *testing.T) {
	t.Parallel()
	src := `
fn bad(x Int) Int
  ensures result >= 0
{
  if x >= 10 { 0 - 1 } else { 0 }
}
`
	out, failed := runWithCompanion(t, src, anyTest, "WHISKER_PROP_SEED=7")
	if !failed {
		t.Fatalf("should fail:\n%s", out)
	}
	for _, want := range []string{"FAIL: contract of bad", "x = 10", "seed: 7"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestInputsThatBreakRequiresAreDroppedNotCounted(t *testing.T) {
	t.Parallel()
	// Half of all ints are positive, so 100 valid cases need about 200 tries.
	out, failed := runWithCompanion(t, "fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  x\n}\n", anyTest)
	if failed || !strings.Contains(out, "(100 cases)") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

func TestAContractThatAlmostNothingSatisfiesIsSkipped(t *testing.T) {
	t.Parallel()
	// x % 1000 == 7 is no shape a trial reads, so nearly every input is
	// dropped; the skip names the clause that dropped them.
	out, failed := runWithCompanion(t, "fn f(x Int) Int\n  requires x % 1000 == 7\n  ensures result > 0\n{\n  x\n}\n", anyTest)
	if failed {
		t.Errorf("a skip is not a failure:\n%s", out)
	}
	if !strings.Contains(out, "SKIP: contract of f") || !strings.Contains(out, "(1 skipped)") ||
		!strings.Contains(out, "most were refused by requires x % 1000 == 7") {
		t.Errorf("want a SKIP:\n%s", out)
	}
}

// The bounds and orders a requires states narrow the generators, so a
// contract that almost no random input satisfies is still tried in full.
func TestTheShapesOfTheRequiresNarrowTheInputs(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, `
fn f(n Int, lo Int, hi Int, xs List[Int], x Float) Int
  requires n == 123456789
  requires 0 <= lo && lo < hi && hi < 10
  requires len(xs) > 15
  requires x > 1000000.0
  ensures result == n
{
  n
}
`, anyTest)
	if failed || !strings.Contains(out, "PASS: contract of f (100 cases)") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

func TestOnlyPureFunctionsWithGeneratableParamsAreTried(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, `
effect fn impure(x Int) Int
  ensures result >= 0
{
  0 - 1
}
fn takesADict(b Dict) Int
  ensures result >= 0
{
  0 - 1
}
fn noEnsures(x Int) Int
  requires x > 0
{
  x
}
`, anyTest)
	if failed || strings.Contains(out, "contract of impure") || strings.Contains(out, "contract of noEnsures") ||
		strings.Contains(out, "PASS: contract of") || strings.Contains(out, "FAIL: contract of") {
		t.Errorf("none of these should be tried:\n%s", out)
	}
	// One whose parameter cannot be generated is not tried, and the run says
	// so rather than leave it out without a word.
	if !strings.Contains(out, "SKIP: contract of takesADict - cannot generate a value of type Dict") {
		t.Errorf("takesADict is not reported as skipped:\n%s", out)
	}
}

func TestContractChecksFollowSeedAndPropCount(t *testing.T) {
	t.Parallel()
	out, _ := runWithCompanion(t, "fn f(x Int) Int\n  ensures result == x\n{\n  x\n}\n", anyTest, "WHISKER_PROP_COUNT=7")
	if !strings.Contains(out, "PASS: contract of f (7 cases)") {
		t.Errorf("-prop-count should apply:\n%s", out)
	}
}

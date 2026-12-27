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

// A prop function is told by its name: propA is registered as a property, with
// its parameters and the types generated for them.
func TestPropFunctionIsRegisteredByItsName(t *testing.T) {
	t.Parallel()
	src := "fn propA(x Int, s String) {\n  seed(1, \"a\")\n  assert(x == x)\n}\n"
	out, err := whiskerCompiler().CompileTestToGo(src, "p_test.wsk")
	if err != nil {
		t.Fatal(err)
	}
	want := `rt_testing.Prop("propA", []string{"x", "s"}, []string{"int", "string"}, [][]rt.Value{{rt.NewInt(1), rt.NewString("a")}}`
	if !strings.Contains(out, want) {
		t.Errorf("generated Go lacks %q:\n%s", want, out)
	}
}

// runProps builds a test file and runs its binary with the given environment,
// the way `whisker test -seed -prop-count` does. It returns what the binary
// printed and whether it exited with a failure.
func runProps(t *testing.T, src string, env ...string) (out string, failed bool) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "p_test.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, goenv.Exe("p.bin"))
	if err := whiskerCompiler().BuildTest(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(isolatedEnv(), env...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err != nil
}

func TestPropPassesAndReportsTheCaseCount(t *testing.T) {
	t.Parallel()
	out, failed := runProps(t, `
fn propOrderIsSymmetric(a Int, b Int) {
  assert((a < b) == (b > a))
}
testPlain := test("test_plain", fn() {
  assert(1 == 1)
})
`)
	if failed {
		t.Fatalf("should pass:\n%s", out)
	}
	for _, want := range []string{"PASS: propOrderIsSymmetric (100 cases)", "PASS: test_plain", "All 2 tests passed"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestPropCountFlagAndSeedAreHonoured(t *testing.T) {
	t.Parallel()
	src := `
fn propOk(a Int) {
  assert(a == a)
}
`
	out, _ := runProps(t, src, "WHISKER_PROP_COUNT=500")
	if !strings.Contains(out, "(500 cases)") {
		t.Errorf("want 500 cases:\n%s", out)
	}
	if out, failed := runProps(t, src, "WHISKER_PROP_COUNT=0"); !failed || !strings.Contains(out, "error:") {
		t.Errorf("count 0 should be a error: error:\n%s", out)
	}
}

func TestPropFailureIsShrunkAndReportsTheSeed(t *testing.T) {
	t.Parallel()
	src := `
fn propSmall(x Int) {
  assert(x < 10, "too big")
}
`
	out, failed := runProps(t, src, "WHISKER_PROP_SEED=42")
	if !failed {
		t.Fatalf("should fail:\n%s", out)
	}
	for _, want := range []string{"FAIL: propSmall", "x = 10", "original: x = ", "seed: 42", "too big"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	again, _ := runProps(t, src, "WHISKER_PROP_SEED=42")
	if again != out {
		t.Errorf("same seed, different report:\n%s\n---\n%s", out, again)
	}
}

func TestPropExamplesRunFirstAndAreNotCounted(t *testing.T) {
	t.Parallel()
	out, failed := runProps(t, `
fn propExample(x Int, y Int) {
  seed(3, 4)
  assert(!(x == 3 && y == 4))
}
`, "WHISKER_PROP_SEED=1")
	if !failed || !strings.Contains(out, "falsified by an example") {
		t.Errorf("the example (3, 4) should fail first:\n%s", out)
	}
	ok, failed := runProps(t, `
fn propExample(x Int) {
  seed(3)
  assert(true)
}
`)
	if failed || !strings.Contains(ok, "(100 cases)") {
		t.Errorf("examples must not count toward 100:\n%s", ok)
	}
}

func TestPropHandledErrIsNotAFailure(t *testing.T) {
	t.Parallel()
	out, failed := runProps(t, `
fn refuseZero(x Int) Result[Int, String] {
  if x == 0 {
    Err("zero")
  } else {
    Ok(x)
  }
}

fn propRecovered(x Int) {
  r := unwrapOr(refuseZero(0), 0)
  assert(r == 0)
}
`)
	if failed {
		t.Errorf("a recovered Err is not a failure:\n%s", out)
	}
}

func TestPropRejectsWhatItCannotGenerate(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"no annotation": {"fn propA(x) {\n assert(true)\n}\n", "type annotation"},
		"no parameters": {"fn propB() {\n assert(true)\n}\n", "takes no parameters"},
		"bad type":      {"fn propC(x Dict) {\n assert(true)\n}\n", "cannot be generated"},
		"seed arity":    {"fn propD(x Int) {\n seed(1, 2)\n assert(true)\n}\n", "seed 1 has 2 values but function takes 1 parameters"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := whiskerCompiler().CompileTestToGo(tc.src, "p_test.wsk")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

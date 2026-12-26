package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
)

// whisker test asks z3, when it is on the PATH, for inputs that satisfy the
// requires of each function whose contract it tries, and runs them first.
func TestWhiskerTestUsesTheSolverOnThePath(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	needZ3(t)
	dir := t.TempDir()
	src := "fn f(n Int) Int\n  requires n % 1000 == 7\n  ensures result % 1000 == 7\n{\n  n\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "m.wsk"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(dir, "m_test.wsk")
	if err := os.WriteFile(testPath, []byte("testNothing := test(\"test_nothing\", fn() {\n  assert(true)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := compiler.New(nil)
	_ = useSolver(c)
	bin := filepath.Join(dir, "m.bin")
	if err := c.BuildTest(testPath, bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "WHISKER_PROP_COUNT=10")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil || !strings.Contains(out.String(), "PASS: contract of f (10 cases, 10 from z3)") {
		t.Errorf("%v:\n%s", err, out.String())
	}
}

// What z3 was interrupted at in one file is not said of the next, one that
// does not compile included.
func TestAnInterruptionIsNotSaidOfTheNextFile(t *testing.T) {
	// Not parallel: it sets the PATH.
	short.Skip(t)
	killedOn(t, "bv9999 ")
	dir := t.TempDir()
	const test = "testNothing := test(\"test_nothing\", fn() {\n  assert(true)\n})\n"
	for name, text := range map[string]string{
		"a.wsk":      "fn f(n Int) Int\n  requires n > 9999\n  ensures result > 0\n{\n  n\n}\n",
		"a_test.wsk": test,
		"b_test.wsk": test + "testBad := 1 + \"a\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := compiler.New(nil)
	if err := useSolver(c); err != nil {
		t.Fatal(err)
	}
	if err := c.BuildTest(filepath.Join(dir, "a_test.wsk"), filepath.Join(dir, "a.bin")); err != nil {
		t.Fatal(err)
	}
	if c.SolveStopped()["f"] == "" {
		t.Fatalf("got %v, want f", c.SolveStopped())
	}
	if err := c.BuildTest(filepath.Join(dir, "b_test.wsk"), filepath.Join(dir, "b.bin")); err == nil {
		t.Fatal("b_test.wsk was built")
	}
	if got := c.SolveStopped(); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

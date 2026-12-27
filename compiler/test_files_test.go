package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/goenv"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func buildAndRun(t *testing.T, c *compiler.Compiler, path string, extraEnv ...string) (string, error) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), goenv.Exe("t.bin"))
	if err := c.BuildTest(path, bin); err != nil {
		return "", err
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// 3-D07: errors in a test file are reported at the test file's own line, and
// errors in the companion at the companion's file and line.
func TestCompanionErrorPositions(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"math.wsk":      "fn add(a Int, b Int) Int {\n  a + b\n}\n\n\n\n\n\n\n\nbad := 1 + \"x\"\n",
		"math_test.wsk": "testOk := test(\"test_ok\", fn() {\n  assertEq(1, 1)\n})\nprint(undefinedThing)\n",
	})
	_, err := buildAndRun(t, whiskerCompiler(), filepath.Join(dir, "math_test.wsk"))
	if err == nil {
		t.Fatal("expected a compile error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "math_test.wsk:4:7") {
		t.Errorf("test-file error should be at math_test.wsk:4:7, got:\n%s", msg)
	}
	if !strings.Contains(msg, "math.wsk:11") {
		t.Errorf("companion error should be at math.wsk:11, got:\n%s", msg)
	}
}

// 3-D08: coverage includes the code under test, with positions per file.
func TestCompanionCoverage(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"m.wsk":      "fn used(x Int) Int {\n  x + 1\n}\nfn unused(x Int) Int {\n  x + 2\n}\n",
		"m_test.wsk": "testUsed := test(\"test_used\", fn() {\n  assertEq(used(1), 2)\n})\n",
	})
	profile := filepath.Join(dir, "cover.out")
	c := whiskerCompiler()
	c.EnableCoverage(profile)
	if _, err := buildAndRun(t, c, filepath.Join(dir, "m_test.wsk"), "WHISKER_COVERPROFILE="+profile); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "m.wsk:2.") || !strings.Contains(got, "m.wsk:5.") {
		t.Errorf("profile should cover m.wsk statements:\n%s", got)
	}
	if !strings.Contains(got, "m.wsk:5.5,5.6 1 0") {
		t.Errorf("unused function body should be recorded as not hit:\n%s", got)
	}
}

// 3-D21: a fuzz parameter that cannot be fuzzed is refused up front.
func TestFuzzRefusesUnfuzzableParameter(t *testing.T) {
	t.Parallel()
	src := "fn fuzzList(xs List) {\n  seed([1, 2])\n}\n"
	_, _, _, err := whiskerCompiler().CompileFuzzToGo(src, "x_fuzz.wsk")
	if err == nil || !strings.Contains(err.Error(), "cannot be fuzzed") {
		t.Errorf("want a cannot-be-fuzzed error, got %v", err)
	}
}

func whiskerCompiler() *compiler.Compiler {
	c := compiler.New(nil)
	return c
}

// compilerIn is whiskerCompiler with its commands started in env.
func compilerIn(env []string) *compiler.Compiler {
	c := whiskerCompiler()
	c.SetEnv(env)
	return c
}

// In Whisker the output-comparing test is an example function: a bare "//" is an empty
// line, and an empty Output block means no output.
func TestWhiskerExampleOutputBlocks(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"a_test.wsk": "fn exampleBlank() {\n  print(\"a\")\n  print(\"\")\n  print(\"b\")\n  // Output:\n  // a\n  //\n  // b\n}\n" +
			"fn exampleSilent() {\n  x := 1\n  // Output:\n}\n",
	})
	out, err := buildAndRun(t, whiskerCompiler(), filepath.Join(dir, "a_test.wsk"))
	if err != nil {
		t.Fatalf("example_ should pass: %v\n%s", err, out)
	}
	if !strings.Contains(out, "PASS: exampleBlank") || !strings.Contains(out, "PASS: exampleSilent") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

// An example function with no Output block is refused.
func TestWhiskerExampleWithoutOutputBlock(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"a_test.wsk": "fn exampleMisplaced() {\n  print(\"x\")\n}\n// Output:\n// x\n",
	})
	_, err := buildAndRun(t, whiskerCompiler(), filepath.Join(dir, "a_test.wsk"))
	if err == nil || !strings.Contains(err.Error(), "has no // Output: block") {
		t.Errorf("want missing-Output error, got %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "catwalk") {
		t.Errorf("Whisker's error must not say catwalk: %v", err)
	}
}

// Whisker keeps no migration period: a catwalk_ function is an error that
// says to rename it, not a function that silently goes unrun.
func TestWhiskerRetiredOutputPrefixIsAnError(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"a_test.wsk": "effect fn catwalk_greeting() {\n  print(\"hi\")\n  // Output:\n  // hi\n}\n",
	})
	_, err := buildAndRun(t, whiskerCompiler(), filepath.Join(dir, "a_test.wsk"))
	if err == nil {
		t.Fatal("want an error for catwalk_greeting in a Whisker test file")
	}
	if !strings.Contains(err.Error(), "write exampleGreeting") {
		t.Errorf("error should say to write exampleGreeting, got %v", err)
	}
}

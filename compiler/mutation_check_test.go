package compiler_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureStdout runs f and answers what it wrote to standard output.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	os.Stdout = old
	return <-done
}

// `whisker test -mutate` generates code from a program that no checker has seen
// unless it is run: a `?` is only a match once the checker has desugared it.
// Without the checker the generated code has no `?` to run.
func TestMutationRunsTheCheckerSoATryIsDesugared(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "guard.wsk")
	test := filepath.Join(dir, "guard_test.wsk")
	if err := os.WriteFile(src, []byte(`fn check(x Int) Result[Int, String] {
  if x < 0 {
    Err("negative")
  } else {
    Ok(7)
  }
}
fn twice(x Int) Result[Int, String] {
  v := check(x)?
  Ok(v * 2)
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(test, []byte(`testTwice := test("test_twice", fn() {
  assertEq(unwrapOr(twice(1), 0), 14)
  assertEq(unwrapOr(twice(-5), 99), 99)
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	var runErr error
	out := captureStdout(t, func() {
		runErr = whiskerCompiler().RunMutationTest(src, []string{test})
	})
	if runErr != nil {
		t.Fatalf("RunMutationTest: %v\n%s", runErr, out)
	}
	if !strings.Contains(out, "Survived:") {
		t.Errorf("no report:\n%s", out)
	}
	// The rest of the block after a ? is the program's own, so it is mutated.
	if strings.Contains(out, "Total mutants: 0") {
		t.Errorf("no mutants were made of the code after a ?:\n%s", out)
	}
}

// runMutation writes a source and its test to a directory, runs mutation
// testing and answers the report.
func runMutation(t *testing.T, source, test string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "unit.wsk")
	tst := filepath.Join(dir, "unit_test.wsk")
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tst, []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	var runErr error
	out := captureStdout(t, func() {
		runErr = whiskerCompiler().RunMutationTest(src, []string{tst})
	})
	if runErr != nil {
		t.Fatalf("RunMutationTest: %v\n%s", runErr, out)
	}
	return out
}

// With type information a typed function is generated from typed code, which
// has to honor the mutants too: a test that checks the sum kills them both.
func TestMutationKillsMutantsInATypedFunction(t *testing.T) {
	out := runMutation(t,
		"fn add(a Int, b Int) Int {\n  a + b\n}\n",
		"testAdd := test(\"test_add\", fn() {\n  assertEq(add(2, 3), 5, \"sum\")\n})\n")
	if !strings.Contains(out, "Total mutants: 2") || !strings.Contains(out, "Killed: 2") || !strings.Contains(out, "Survived: 0") {
		t.Errorf("want both mutants killed:\n%s", out)
	}
}

// A returned Err is an ordinary value, and the test that expects it kills the
// mutants that change it.
func TestMutationKillsMutantsAroundAReturnedErr(t *testing.T) {
	out := runMutation(t,
		"fn check(x Int) Result[Int, String] {\n  if x < 0 {\n    Err(\"neg\")\n  } else {\n    Ok(x + 1)\n  }\n}\n",
		"testCheck := test(\"test_check\", fn() {\n  assertEq(check(1), Ok(2))\n  assertEq(check(-5), Err(\"neg\"))\n  assertEq(check(0), Ok(1))\n})\n")
	if !strings.Contains(out, "Survived: 0") {
		t.Errorf("want every mutant killed:\n%s", out)
	}
}

// A list pattern's length is mutated in a match a function returns, which is
// generated as statements rather than as a value: a test that tells the lengths
// apart kills the mutants.
func TestMutationKillsListLengthSwaps(t *testing.T) {
	out := runMutation(t,
		"fn shape(xs List[Int]) String {\n  match xs {\n    [] => \"none\",\n    [a] => \"one\",\n    [a, .._] => \"many\"\n  }\n}\n",
		"testShape := test(\"test_shape\", fn() {\n  assertEq(shape([]), \"none\")\n  assertEq(shape([1]), \"one\")\n  assertEq(shape([1, 2]), \"many\")\n})\n")
	// [] and [a] match longer lists; [a, .._] matches one element only.
	if strings.Count(out, "let list pattern") != 0 || !strings.Contains(out, "Total mutants: 7") || !strings.Contains(out, "Survived: 0") {
		t.Errorf("want the three length swaps, the three strings and the return all killed:\n%s", out)
	}
}

// The literals a pattern compares with and the elements of a tuple are
// mutated, and a test that reads them kills the mutants.
func TestMutationKillsMutantsInPatternsAndTuples(t *testing.T) {
	out := runMutation(t,
		"fn first(xs List[Int]) (Int, String) {\n  match xs {\n    [7, .._] => (1, \"seven\"),\n    _ => (0, \"other\")\n  }\n}\n",
		"testFirst := test(\"test_first\", fn() {\n  assertEq(first([7, 3]), (1, \"seven\"))\n  assertEq(first([0]), (0, \"other\"))\n  assertEq(first([]), (0, \"other\"))\n})\n")
	if strings.Contains(out, "Total mutants: 0") || !strings.Contains(out, "Survived: 0") {
		t.Errorf("want every mutant killed:\n%s", out)
	}
}

// A match a function returns is generated as statements, each arm returning on
// its own; replacing what is returned has to reach it all the same.
func TestMutationReplacesAReturnedMatch(t *testing.T) {
	out := runMutation(t,
		"fn sign(x Int) Int {\n  match x {\n    0 => 0,\n    _ => 1\n  }\n}\nfn count(xs List[Int]) Int {\n  match xs {\n    [] => 0,\n    [_, ..rest] => 1 + count(rest)\n  }\n}\nfn last(xs List[Int], d Int) Int {\n  match xs {\n    [] => d,\n    [x, ..rest] => last(rest, x)\n  }\n}\n",
		"testSign := test(\"test_sign\", fn() {\n  assertEq(sign(0), 0)\n  assertEq(sign(5), 1)\n  assertEq(count([4, 4, 4]), 3)\n  assertEq(last([1, 2, 3], 9), 3)\n  assertEq(last([], 9), 9)\n})\n")
	if strings.Contains(out, "replace return with nil") || !strings.Contains(out, "Survived: 0") {
		t.Errorf("want every mutant killed, the returned matches included:\n%s", out)
	}
}

// A program that does not check is not mutated: the checker's errors come back.
func TestMutationReportsWhatTheCheckerRefuses(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bad.wsk")
	test := filepath.Join(dir, "bad_test.wsk")
	if err := os.WriteFile(src, []byte("fn f(x Int) Int {\n  x + 1\n}\nn Int := \"a\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(test, []byte("testF := test(\"test_f\", fn() {\n  assertEq(f(1), 2)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var runErr error
	captureStdout(t, func() {
		runErr = whiskerCompiler().RunMutationTest(src, []string{test})
	})
	if runErr == nil || !strings.Contains(runErr.Error(), "bad.wsk:4:") {
		t.Errorf("error = %v, want the type error", runErr)
	}
}

package compiler_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RunCall runs one function of a program on the arguments it is given, built
// as `whisker run` builds it: what the program's top level does is left out,
// a broken contract or a division by zero is what the run says, and a run
// that returns says nothing.
func TestRunCallRunsOneFunction(t *testing.T) {
	src := "fn next(n Int) Int\n  ensures result > n + 1\n{\n  n + 1\n}\n\n" +
		"fn ratio(a Int, b Int) Int {\n  a / b\n}\n\n" +
		"fn total(xs List[UInt]) UInt {\n  fold(xs, 0u, fn(acc, x) { acc + x })\n}\n\n" +
		"print(\"the top level\")\n_ := ratio(1, 0)\n"
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c := whiskerCompiler()
	for _, tc := range []struct {
		fn   string
		args []string
		want string
	}{
		{"next", []string{"1"}, "a.wsk:1:1: contract violated: next ensures result > n + 1"},
		{"ratio", []string{"1", "0"}, "Division by zero"},
		{"ratio", []string{"4", "2"}, ""},
		{"total", []string{"[1u, 18446744073709551614u]"}, ""},
	} {
		said, err := c.RunCall(path, tc.fn, tc.args)
		if err != nil {
			t.Fatalf("%s%v: %v", tc.fn, tc.args, err)
		}
		if tc.want == "" && said != "" || !strings.Contains(said, tc.want) {
			t.Errorf("%s%v: got %q, want %q", tc.fn, tc.args, said, tc.want)
		}
	}
}

// The top level is where a program has effects, and a run that confirms a
// counterexample must not have them: only declarations, and bindings that call
// nothing, are kept. The run is not in the program's directory either.
func TestRunCallDoesNotRunTheTopLevel(t *testing.T) {
	dir := t.TempDir()
	// Each effect makes a directory named by its whole path, so it is seen
	// wherever the run is.
	mk := func(name string) string {
		return fmt.Sprintf("os.mkdir(%q, 493)", filepath.Join(dir, name))
	}
	src := "import go \"os\"\n\n" +
		"limit := 10\n\n" +
		"fn capped(n Int) Int\n  ensures result < limit\n{\n  n + limit\n}\n\n" +
		"made := " + mk("made-by-a-binding") + "\n" +
		"(a, b) := (" + mk("made-by-a-tuple") + ", 1)\n" +
		"m := {\"k\": " + mk("made-by-a-dict") + "}\n" +
		"(n, _) := ({\"k\": " + mk("made-by-a-dict-in-a-tuple") + "}, 1)\n" +
		"if true {\n  _ := " + mk("made-by-an-if") + "\n}\n" +
		"print(made, a, b, m, n)\n"
	path := filepath.Join(dir, "a.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	said, err := whiskerCompiler().RunCall(path, "capped", []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "contract violated: capped ensures result < limit") {
		t.Errorf("the run said %q", said)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "a.wsk" {
			t.Errorf("the run made %s", e.Name())
		}
	}
}

// A kept binding that stops the program stops it before the function is
// called, so what the run says is not about the function: it is an error.
func TestRunCallThatStopsBeforeTheCallIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wsk")
	src := "zero := 0\nbad := 1 / zero\n\nfn id(n Int) Int {\n  n\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	said, err := whiskerCompiler().RunCall(path, "id", []string{"1"})
	if err == nil || !strings.Contains(err.Error(), "the program stopped before id was called: ") ||
		!strings.Contains(err.Error(), "Division by zero") {
		t.Fatalf("said %q, error %v", said, err)
	}
}

// A call that does not build is an error, not something the run said.
func TestRunCallThatDoesNotBuildIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte("fn id(n Int) Int {\n  n\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if said, err := whiskerCompiler().RunCall(path, "id", []string{"\"x\""}); err == nil {
		t.Fatalf("no error; the run said %q", said)
	}
}

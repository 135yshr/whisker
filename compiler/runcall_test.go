package compiler_test

import (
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

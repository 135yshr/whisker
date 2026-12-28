package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/dialect"
)

// What verify proves of lists built with append holds when the program runs,
// on every input tried, and what is false of them is not proved. The facts said
// to the solver of append take an induction it does not check (see
// pkg/verify/appendlemmas.go), so the runs are what hold them to the program.
func TestVerifyProvesOfAppendWhatRunsKeep(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	needZ3(t)
	b, err := os.ReadFile("../../testdata/verifywatch/append.wsk")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	out, code := verifyFile(t, dialect.Whisker, src, "-strict")
	for _, name := range []string{"added", "two", "positive", "evens", "mapped", "largest", "kept", "filled", "under"} {
		if !strings.Contains(out, "proved: "+name+"\n") {
			t.Errorf("%s is not proved, code %d:\n%s", name, code, out)
		}
	}
	for _, name := range []string{"lost", "first", "odds", "zero"} {
		if !strings.Contains(out, "counterexample: "+name+" (") {
			t.Errorf("%s has no counterexample:\n%s", name, out)
		}
	}

	// A contract broken stops the program.
	var calls strings.Builder
	lists := []string{"[]", "[0]", "[10]", "[-1, 11]", "[12, 3, 10]", "[9, 9, 100, -100, 10]"}
	for i, xs := range lists {
		fmt.Fprintf(&calls, "  print(len(added(%s, %d)))\n  print(len(kept(%s)))\n", xs, i-2, xs)
	}
	calls.WriteString("  print(len(under(50, 7)))\n  print(len(two(1, -1)))\n  print(len(filled(0, 50, [])))\n")
	for _, n := range []int{0, 1, 2, 3, 17, 50} {
		for _, f := range []string{"positive", "evens", "mapped", "largest"} {
			fmt.Fprintf(&calls, "  print(len(%s(%d)))\n", f, n)
		}
	}
	path := filepath.Join(t.TempDir(), "f.wsk")
	if err := os.WriteFile(path, []byte(src+"\neffect fn main() {\n"+calls.String()+"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if stdout, stderr, err := runLeanTool(t, os.Environ(), "run", path); err != nil {
		t.Fatalf("a contract said to be proved is broken by a run: %v\n%s%s", err, stdout, stderr)
	}
}

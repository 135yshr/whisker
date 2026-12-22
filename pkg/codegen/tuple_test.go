package codegen_test

import (
	"strings"
	"testing"
)

func TestTupleLiteralAndPatternGenerate(t *testing.T) {
	t.Parallel()
	code := generateTyped(t, `fn swap(p (Int, String)) (String, Int) {
  match p { (a, b) => (b, a) }
}
(x, y) := swap((1, "a"))
`)
	for _, want := range []string{"rt.NewTuple(", "rt.MatchTuple(", "rt.TupleElem(", "rt.TupleOf("} {
		if !strings.Contains(code, want) {
			t.Errorf("expected %q in:\n%s", want, code)
		}
	}
}

// A self tail call in an arm that takes a tuple apart is a jump, not a frame.
func TestTailCallInATupleArmIsALoop(t *testing.T) {
	t.Parallel()
	code := generateTyped(t, `fn count(p (Int, Int)) Int {
  match p {
    (0, acc) => acc,
    (n, acc) => count((n - 1, acc + 1))
  }
}`)
	for _, want := range []string{"__tail:", "continue __tail", "rt.MatchTuple("} {
		if !strings.Contains(code, want) {
			t.Errorf("expected %q in:\n%s", want, code)
		}
	}
}

func TestPartitionCallsTheRuntime(t *testing.T) {
	t.Parallel()
	code := generateTyped(t, "(oks, errs) := partition([Ok(1), Err(\"x\")])\n")
	if !strings.Contains(code, "rt.Partition(") {
		t.Errorf("expected rt.Partition in:\n%s", code)
	}
}

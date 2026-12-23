package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A call of a fn on itself, or of its group, that does not make the measure
// fall is not one its contract is assumed of: otherwise what the contract
// says could make the path to the call impossible, and the failed decrease
// with it. clamp(11) and even(11) call themselves for ever.
func TestWhiskerRecursionAssumesItsContractOnlyWhereTheMeasureFalls(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "rec.wsk")
	src := "fn clamp(n Int) Int\n  requires n >= 0\n  ensures result <= 10 && n <= 10\n{\n  if n <= 10 { n } else { clamp(n + 0) }\n}\n\n" +
		"fn even(n Int) Bool\n  requires n >= 0\n  ensures n <= 10\n{\n  if n <= 10 { true } else { odd(n + 0) }\n}\n\n" +
		"fn odd(n Int) Bool\n  requires n >= 0\n  ensures n <= 10\n{\n  if n <= 10 { false } else { even(n + 0) }\n}\n\n" +
		"print(clamp(5))\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errs, code := verifyIn(t, path)
	if code != 1 || strings.Contains(out, "proved: ") || !strings.Contains(out, "counterexample: clamp (n = ") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A fn that calls itself on the rest of one list and, elsewhere, on the rest
// of another, passing the first back whole, need not stop: swap([1], [])
// calls swap([], [1]), which calls swap([1], []). It is not proved.
func TestListRecursionHasOneListAsItsMeasure(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "swap.wsk")
	src := "fn swap(xs List[Int], ys List[Int]) Int\n  requires len(xs) + len(ys) > 0\n  ensures false\n{\n  match xs {\n    [a, ..r] => swap(r, xs)\n    [] => match ys {\n      [b, ..s] => swap(ys, s)\n      [] => 0\n    }\n  }\n}\n\nprint(1)\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errs, _ := verifyIn(t, path)
	if strings.Contains(out, "proved: ") || !strings.Contains(out, "on the rest of xs and on the rest of ys, and a proof by induction has one measure") {
		t.Fatalf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

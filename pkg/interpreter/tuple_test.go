package interpreter

import (
	"strings"
	"testing"
)

func TestTupleValuesPrintAndCompare(t *testing.T) {
	t.Parallel()
	got := run(t, `p := (1, "a")
print(p)
print(p == (1, "a"))
print(p == (2, "a"))
print((1, (2, 3)))
print(((1, 2), [3]) == ((1, 2), [3]))
print(())
`)
	want := "(1, a)\ntrue\nfalse\n(1, (2, 3))\ntrue\n()\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTupleBindingTakesApart(t *testing.T) {
	t.Parallel()
	got := run(t, `(a, b) := (1, "x")
((c, d), _) := ((2, 3), 4)
print(a, b, c + d)
effect fn f() {
  (p, q) := (10, 20)
  print(p + q)
}
f()
(b2, a2) := (b, a)
print(b2, a2)
`)
	if want := "1 x 5\n30\nx 1\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTuplePatternsMatchByPosition(t *testing.T) {
	t.Parallel()
	prelude := `fn classify(p (Int, Int)) String {
  match p {
    (0, 0) => "origin",
    (0, _) => "y axis",
    (_, 0) => "x axis",
    (a, b) if a == b => "diagonal",
    (_, _) => "elsewhere"
  }
}
`
	for body, want := range map[string]string{
		`print(classify((0, 0)))`: "origin",
		`print(classify((0, 4)))`: "y axis",
		`print(classify((4, 0)))`: "x axis",
		`print(classify((3, 3)))`: "diagonal",
		`print(classify((3, 4)))`: "elsewhere",
	} {
		if got := strings.TrimSpace(run(t, prelude+body)); got != want {
			t.Errorf("%q printed %q, want %q", body, got, want)
		}
	}
}

func TestTuplePatternWithResultsIsExhaustive(t *testing.T) {
	t.Parallel()
	src := `fn both(a Result[Int, String], b Result[Int, String]) String {
  match (a, b) {
    (Ok(x), Ok(y)) => "ok " + toString(x + y),
    (Err(e), Ok(_)) => "first: " + e,
    (Ok(_), Err(e)) => "second: " + e,
    (Err(e1), Err(e2)) => "both: " + e1 + e2
  }
}
print(both(Ok(1), Ok(2)))
print(both(Err("a"), Ok(2)))
print(both(Ok(1), Err("b")))
print(both(Err("a"), Err("b")))
`
	want := "ok 3\nfirst: a\nsecond: b\nboth: ab\n"
	if got := run(t, src); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSelfTailCallInATupleArm(t *testing.T) {
	t.Parallel()
	got := run(t, `fn count(p (Int, Int)) Int {
  match p {
    (0, acc) => acc,
    (n, acc) => count((n - 1, acc + 1))
  }
}
print(count((100000, 0)))
`)
	if strings.TrimSpace(got) != "100000" {
		t.Errorf("got %q", got)
	}
}

func TestPartitionSplitsInOrder(t *testing.T) {
	t.Parallel()
	got := run(t, `(oks, errs) := partition([Ok(1), Err("a"), Ok(2), Err("b")])
print(oks)
print(errs)
(a, b) := partition([])
print(a, b)
(allOk, none) := partition([Ok(1), Ok(2)])
print(allOk, none)
`)
	if want := "[1, 2]\n[a, b]\n[] []\n[1, 2] []\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPartitionOfSomethingElseIsADefect(t *testing.T) {
	t.Parallel()
	_, err := runErr(t, "fn f(xs Dynamic) Dynamic { partition(xs) }\nprint(f([1, 2]))\n")
	if err == nil || !strings.Contains(err.Error(), "partition") {
		t.Errorf("got %v", err)
	}
}

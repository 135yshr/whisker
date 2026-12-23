package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

func indexObligations(v *verify.Verification) (n int) {
	for _, o := range v.Obligations {
		if o.Kind == "index" {
			n++
		}
	}
	return n
}

// xs[0] is translated with a recursive nth over the list datatype, and asks
// whether the index can be out of range.
func TestIndexingAListIsTranslatedAndProved(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn first(xs List[Int]) Int\n  requires len(xs) > 0\n  ensures result == result\n{\n  xs[0]\n}\n",
	} {
		v := mustTranslate(t, src, "first")
		wantScript(t, v, "define-fun-rec nth_")
		if indexObligations(v) != 1 {
			t.Errorf("want one index obligation: %+v", v.Obligations)
		}
		if rep := solveWith(t, v); rep.Status != verify.Proved {
			t.Errorf("the list is not empty, so xs[0] is in range: %+v", rep)
		}
	}
}

// Without a lower bound the index can be out of range: that is a counterexample
// of the index and not of the ensures, and a negative index is out of range too.
func TestAnIndexThatCanBeOutOfRangeIsACounterexample(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn at(xs List[Int], i Int) Int\n  requires i < len(xs)\n  ensures result == result\n{\n  xs[i]\n}\n", "at")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample {
		t.Fatalf("i may be negative: %+v", rep)
	}
	if !strings.Contains(rep.Violates, "xs[i] is in range") {
		t.Errorf("the reason names the index: %+v", rep)
	}
	v = mustTranslate(t, "fn at(xs List[Int], i Int) Int\n  requires i >= 0\n  requires i < len(xs)\n  ensures result == result\n{\n  xs[i]\n}\n", "at")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("i is in range: %+v", rep)
	}
}

// The element is the one nth reads: the second element.
func TestTheElementIsTheOneAtTheIndex(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn second(xs List[Int]) Int\n  requires len(xs) > 1\n  ensures match xs {\n    [_, b, .._] => result == b\n    _ => false\n  }\n{\n  xs[1]\n}\n", "second")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("%+v", rep)
	}
}

// An index behind a guard counts only where it is reached.
func TestAnIndexBehindAGuardCountsOnlyWhereItIsReached(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn f(xs List[Int]) Int\n  ensures result == result\n{\n  if len(xs) > 0 { xs[0] } else { 0 }\n}\n", "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("%+v", rep)
	}
}

// An index in an ensures clause is an obligation, like a divisor in one.
func TestAnIndexInAnEnsuresClauseIsAnObligation(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn f(xs List[Int]) Int\n  ensures xs[0] == xs[0]\n{\n  0\n}\n", "f")
	if indexObligations(v) == 0 {
		t.Fatalf("the index of a clause is an obligation: %+v", v.Obligations)
	}
	if rep := solveWith(t, v); rep.Status != verify.Counterexample {
		t.Errorf("xs may be empty: %+v", rep)
	}
}

// The runtime stops on a UInt index of a list, whatever its value. The checker
// refuses one it can see; where the type is lost to it and not to the
// translator, as for the parameter of a lambda, nothing is proved of the function.
func TestAUIntIndexTheCheckerDoesNotSeeIsNotProved(t *testing.T) {
	t.Parallel()
	_, err := translate(t, "fn f(u UInt) Int\n  requires u == 0u\n  ensures result == 7\n{\n  f := fn(i) { [7][i] }\n  f(u)\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "is a UInt, on which the program stops") {
		t.Errorf("want the UInt index refused, got %v", err)
	}
}

// An element of a list of tuples is held in a datatype: indexing reads it back
// as a tuple that a binding takes apart.
func TestIndexingAListOfTuples(t *testing.T) {
	t.Parallel()
	ok := mustTranslate(t, "fn first(xs List[(Int, Int)]) Int\n  requires len(xs) > 0\n  ensures result == result\n{\n  (a, b) := xs[0]\n  a\n}\n", "first")
	if rep := solveWith(t, ok); rep.Status != verify.Proved {
		t.Errorf("want proved: %+v", rep)
	}
	bad := mustTranslate(t, "fn first(xs List[(Int, Int)]) Int\n  requires len(xs) > 0\n  ensures result > 0\n{\n  (a, b) := xs[0]\n  a\n}\n", "first")
	if rep := solveWith(t, bad); rep.Status != verify.Counterexample {
		t.Errorf("the first element can be (0, 0): %+v", rep)
	}
}

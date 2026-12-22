package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

func TestDictsReadByAVariableKey(t *testing.T) {
	t.Parallel()
	rep := verifyDictSrc(t, "fn f(d Dict[Int], k String) Bool\n  ensures get(d, k) == None\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, "k = ") || strings.Contains(rep.Detail, "d = {}") {
		t.Fatalf("want a dict that holds the key, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn f(k String) Int\n  requires k == \"a\"\n  ensures result == 3\n{\n  e := {\"a\": 3, \"b\": 4}\n  e[k]\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn f(k String) Int\n  ensures result == 3\n{\n  e := {\"a\": 3, \"b\": 4}\n  e[k]\n}\n", "f")
	if rep.Status != verify.Counterexample {
		t.Fatalf("want a counterexample, got %+v", rep)
	}
}

func TestADictPassedToACallee(t *testing.T) {
	t.Parallel()
	const g = "fn g(d Dict[Int]) Int\n  ensures result >= 0\n{\n  unwrapOr(get(d, \"a\"), 0)\n}\n"
	if rep := verifyDictSrc(t, g+"fn f(d Dict[Int]) Int\n  ensures result >= 0\n{\n  g(d)\n}\n", "f"); rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
	if rep := verifyDictSrc(t, g+"fn f(d Dict[Int]) Int\n  ensures result >= 1\n{\n  g(d)\n}\n", "f"); rep.Status != verify.Counterexample {
		t.Fatalf("want a counterexample, got %+v", rep)
	}
}

// What a dict stands for in a script is what get answers with, so the two meet
// in one sort.
func TestGetOfADictIsAnOption(t *testing.T) {
	t.Parallel()
	rep := verifyDictSrc(t, "fn f(d Dict[Int]) Bool\n  ensures result\n{\n  match get(d, \"a\") {\n    Some(n) => n == n\n    None => true\n  }\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

func skipped(r *leanexport.Result) map[string]string {
	m := map[string]string{}
	for _, s := range r.Skipped {
		m[s.Func] = s.Reason
	}
	return m
}

func TestAValuePatternIsAComparisonNotABinding(t *testing.T) {
	r := export(t, "fn f(n Int, k Int) Int {\n  match n {\n    k => 1,\n    _ => 0\n  }\n}\n", leanexport.Options{})
	if strings.Contains(r.Source, "| k =>") || !strings.Contains(r.Source, "== k") {
		t.Errorf("k is a parameter and must be compared:\n%s", r.Source)
	}
}

func TestHypothesesDoNotHideParameters(t *testing.T) {
	r := export(t, "fn f(h1 Int) Int\n  requires h1 > 0\n  ensures result == h1\n{\n  h1\n}\n", leanexport.Options{Theorems: true})
	if !strings.Contains(r.Source, "(h1 : Int) (h1_range : -2 ^ 63 ≤ h1 ∧ h1 < 2 ^ 63) (h1_ : h1 > 0) : f h1 == h1") {
		t.Errorf("the hypothesis needs its own name:\n%s", r.Source)
	}
}

func TestALetTakesTheCheckersType(t *testing.T) {
	r := export(t, "fn f(x Int) Bool {\n  y := 1 - 2\n  y == 0\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "let y : Int := (1 : Int) - 2") {
		t.Errorf("a let without a type is a Nat in Lean:\n%s", r.Source)
	}
}

func TestANestedMatchIsParenthesised(t *testing.T) {
	r := export(t, "fn f(a Int, b Int) Int {\n  match a {\n    0 => match b {\n      0 => 1,\n      _ => 2\n    },\n    _ => 3\n  }\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "| 0 => (match b with") {
		t.Errorf("the inner match must be parenthesised:\n%s", r.Source)
	}
}

func TestTheMatchBinderDoesNotHideAFunction(t *testing.T) {
	r := export(t, "fn __s(x Int) Int { x }\nfn f(n Int) Int {\n  match n {\n    1..9 => __s(n),\n    _ => 0\n  }\n}\n", leanexport.Options{})
	if strings.Contains(r.Source, "let __s :=") {
		t.Errorf("the binder hides the function __s:\n%s", r.Source)
	}
}

func TestMutualRecursionGetsTheTerminationNote(t *testing.T) {
	r := export(t, "fn even(n Int) Bool {\n  if n == 0 { true } else { odd(n - 1) }\n}\nfn odd(n Int) Bool {\n  if n == 0 { false } else { even(n - 1) }\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "termination proof") {
		t.Errorf("no termination note:\n%s", r.Source)
	}
}

func TestADivisionOnlyInATheoremDeclaresTheDefects(t *testing.T) {
	r := export(t, "fn id(n Int) Int\n  ensures result / n >= 0\n{\n  n\n}\n", leanexport.Options{Theorems: true})
	head, _, _ := strings.Cut(r.Source, "namespace")
	if !strings.Contains(head, "Except") || !strings.Contains(r.Source, "inductive Defect where") {
		t.Errorf("the clause stops with a defect, which the file declares:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "def id (n : Int) : Int := n\n") {
		t.Errorf("id itself cannot stop:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

func TestNestedNegationIsNotAComment(t *testing.T) {
	r := export(t, "fn f(x Int) Int { -(-x) }\n", leanexport.Options{})
	if strings.Contains(r.Source, "--") && !strings.Contains(r.Source, "-(-x)") {
		t.Errorf("two minus signs in a row are a comment to Lean:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "pure (-(-x))") {
		t.Errorf("got:\n%s", r.Source)
	}
}

func TestStringsUseLeansEscapes(t *testing.T) {
	r := export(t, "fn f(x Int) String { \"a\\tb\\\"c\\\\\" }\n", leanexport.Options{})
	if !strings.Contains(r.Source, `"a\tb\"c\\"`) {
		t.Errorf("got:\n%s", r.Source)
	}
}

func TestSorryIsQuoted(t *testing.T) {
	r := export(t, "fn sorry(x Int) Int { x }\n", leanexport.Options{})
	if !strings.Contains(r.Source, "def «sorry» ") {
		t.Errorf("got:\n%s", r.Source)
	}
}

package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

var withTheorems = leanexport.Options{Theorems: true}

func TestContractBecomesATheorem(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(x Int) Int
  requires x > 0
  ensures result >= x
{
  x + 1
}
`, withTheorems)
	want := "theorem f_ensures_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (h1 : x > 0) : match f x with | .ok result => (result >= x) | .error _ => False := by sorry\n"
	if !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
	golden(t, "theorem", r.Source)
}

func TestOneTheoremPerEnsuresAndOneHypothesisPerRequires(t *testing.T) {
	t.Parallel()
	r := export(t, `fn g(a Int, b Int) Int
  requires a > 0
  requires b > 0
  ensures result > a
  ensures result > b
{
  a + b
}
`, withTheorems)
	for _, want := range []string{
		"theorem g_ensures_1 (a : Int) (b : Int) (a_range : -2 ^ 63 ≤ a ∧ a < 2 ^ 63) (b_range : -2 ^ 63 ≤ b ∧ b < 2 ^ 63) (h1 : a > 0) (h2 : b > 0) : match g a b with | .ok result => (result > a) | .error _ => False := by sorry",
		"theorem g_ensures_2 (a : Int) (b : Int) (a_range : -2 ^ 63 ≤ a ∧ a < 2 ^ 63) (b_range : -2 ^ 63 ≤ b ∧ b < 2 ^ 63) (h1 : a > 0) (h2 : b > 0) : match g a b with | .ok result => (result > b) | .error _ => False := by sorry",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("missing %q in:\n%s", want, r.Source)
		}
	}
}

func TestACalleeOfAContractIsDefinedBeforeTheTheorem(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(x Int) Int
  ensures positive(result)
{
  x
}
fn positive(n Int) Bool { n > 0 }
`, withTheorems)
	def, thm := strings.Index(r.Source, "def positive"), strings.Index(r.Source, "theorem f_ensures_1")
	if def < 0 || thm < 0 || def > thm {
		t.Errorf("positive must be defined before the theorem that uses it:\n%s", r.Source)
	}
}

func TestNoEnsuresNoTheorem(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  requires x > 0\n{\n  x\n}\n", withTheorems)
	if strings.Contains(r.Source, "theorem") {
		t.Errorf("only requires, so no theorem:\n%s", r.Source)
	}
}

func TestAFunctionThatWasSkippedHasNoTheorem(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(n Int) Int
  ensures result >= 0
{
  t := toString(n)
  n
}
`, withTheorems)
	if strings.Contains(r.Source, "theorem") || len(r.Exported) != 0 {
		t.Errorf("a builtin call cannot be exported, so neither can its contract:\n%s", r.Source)
	}
}

func TestTheoremsAreOffUnlessAsked(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures result >= x\n{\n  x\n}\n", leanexport.Options{})
	if strings.Contains(r.Source, "theorem") {
		t.Errorf("no theorems without the option:\n%s", r.Source)
	}
}

package leanexport_test

import (
	"strings"
	"testing"
)

// A UInt is a Nat, not Lean's UInt64, which wraps around: Whisker's does not, an
// overflow is a defect. What a theorem is about is the inputs below 2^64, so
// each UInt parameter comes with that as a hypothesis.
func TestAUIntIsANatWithABound(t *testing.T) {
	t.Parallel()
	r := export(t, `fn bucket(h UInt, n UInt) UInt
  requires n > 0u
  ensures result < n
{
  h % n
}
`, withTheorems)
	for _, want := range []string{
		"def bucket (h : Nat) (n : Nat) : Except Whisker.Defect Nat := do\n  if n == 0 then .error .divByZero\n  pure (h % n)\n",
		"theorem bucket_ensures_1 (h : Nat) (n : Nat) (h_lt : h < 2 ^ 64) (n_lt : n < 2 ^ 64) (h1 : n > 0) : match bucket h n with | .ok result => (result < n) | .error _ => False := by sorry\n",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("want %q in:\n%s", want, r.Source)
		}
	}
	if strings.Contains(r.Source, "UInt64") {
		t.Errorf("Lean's UInt64 wraps around, so it must not be used:\n%s", r.Source)
	}
	golden(t, "uint", r.Source)
}

func TestAUIntAndItsLiterals(t *testing.T) {
	t.Parallel()
	r := export(t, "fn big(x UInt) UInt {\n  x + 18446744073709551615u\n}\n", withTheorems)
	if !strings.Contains(r.Source, "def big (x : Nat) : Except Whisker.Defect Nat := do\n  if x + 18446744073709551615 >= 2 ^ 64 then .error .overflow\n  pure (x + 18446744073709551615)\n") {
		t.Errorf("got:\n%s", r.Source)
	}
}

// A theorem about an Int function has no 2^64 bound: an Int's is the 64-bit
// range of a signed integer.
func TestAnIntParameterHasNoUIntBound(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures result >= x\n{\n  x\n}\n", withTheorems)
	if strings.Contains(r.Source, "2 ^ 64") || !strings.Contains(r.Source, "(x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63)") {
		t.Errorf("an Int is bounded by 2^63 on each side:\n%s", r.Source)
	}
}

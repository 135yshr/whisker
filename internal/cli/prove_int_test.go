package cli

import (
	"context"
	"strings"
	"testing"
)

// countdownProof proves countdown with omega: its termination on n.toNat, a
// lemma by induction that it gives .ok 0 on every n below 2^63, where omega
// rules out the overflow of n - 1 and shows that the inner call keeps the
// requires, and the theorem from the lemma.
const countdownProof = `### termination countdown
termination_by n.toNat
decreasing_by omega

### lemmas
theorem countdown_ok (k : Nat) : ∀ n : Int, n.toNat = k → n < 2 ^ 63 → countdown n = .ok 0 := by
  induction k with
  | zero =>
    intro n hk _
    rw [countdown]
    have h : n ≤ 0 := by omega
    simp [h, pure, Except.pure]
  | succ k ih =>
    intro n hk hlt
    rw [countdown]
    have h : ¬ (n ≤ 0) := by omega
    have r : countdown.requires (n - 1) = true := by
      simp [countdown.requires]
      omega
    simp [h, r]
    split
    · exfalso
      omega
    · exact ih (n - 1) (by omega) (by omega)

### proof countdown_ensures_1
rw [countdown_ok n.toNat n rfl (by omega)]
rfl
`

// [AC7] An Int is Lean's Int, so omega reasons about countdown directly: its
// parameter is an Int in the 64-bit range, n - 1 overflows only below it, and
// Lean takes a proof that uses omega for both.
func TestProveTakesAProofOfCountdownWithOmega(t *testing.T) {
	t.Parallel()
	withAI(t, func(context.Context, string) (string, error) { return countdownProof, nil })
	src := "fn countdown(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  if n <= 0 { 0 } else { countdown(n - 1) }\n}\n"
	out, errOut, code := proveFile(t, src, "-tries=1")
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	for _, want := range []string{
		"def countdown (n : Int) : Except Whisker.Defect Int := do\n",
		"if n - 1 < -2 ^ 63 || n - 1 >= 2 ^ 63 then .error .overflow\n",
		"theorem countdown_ensures_1 (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) (h1 : n >= 0) : match countdown n with | .ok result => (result == 0) | .error _ => False := by\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "by sorry") {
		t.Errorf("a sorry is left:\n%s", out)
	}
}

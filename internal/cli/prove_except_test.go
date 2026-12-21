package cli

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// halfProof proves the theorem of half by cases on y == 0: where it is false
// half gives .ok (x / y) and the clause holds of it, and where it is true the
// requires y != 0 has to rule the case out, as half gives .error there.
const halfProof = "### proof half_ensures_1\ncases h : (y == 0) <;> simp_all [half, pure, Except.pure]\n"

// withAI puts ai in place of the real AI for one test, and leaves Lean as it
// is: the one on the PATH.
func withAI(t *testing.T, ai leanprove.AI) {
	t.Helper()
	if _, err := exec.LookPath("lean"); err != nil {
		t.Skip("lean is not installed")
	}
	saved := proveAI
	t.Cleanup(func() { proveAI = saved })
	proveAI = func(string, string) (leanprove.AI, error) { return ai, nil }
}

// [AC] A division by y under `requires y != 0` cannot stop, and Lean takes a
// proof that it does not.
func TestProveTakesADivisionUnderARequires(t *testing.T) {
	withAI(t, func(context.Context, string) (string, error) { return halfProof, nil })
	out, errOut, code := proveFile(t, "fn half(x Int, y Int) Int\n  requires y != 0\n  ensures result == x / y\n{\n  x / y\n}\n", "-tries=1")
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	if !strings.Contains(out, "match half x y with | .ok result =>") || strings.Contains(out, "by sorry") {
		t.Errorf("stdout:\n%s", out)
	}
}

// [AC] With no requires on y, half stops where y is 0, so the theorem that it
// gives .ok cannot be proved: the same proof that is taken under the requires
// is not, and what Lean cannot close is the case y == 0, where half gives
// .error.
func TestProveTakesNoProofOfADivisionThatCanStop(t *testing.T) {
	withAI(t, func(context.Context, string) (string, error) { return halfProof, nil })
	out, errOut, code := proveFile(t, "fn half(x Int, y Int) Int\n  ensures result == x / y\n{\n  x / y\n}\n", "-tries=1")
	if code != 1 || out != "" {
		t.Fatalf("code %d, stdout %q:\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "Lean did not take the proofs") {
		t.Errorf("stderr:\n%s", errOut)
	}
	// The proof itself is sound (the test above has it taken): Lean leaves a
	// goal it cannot close, and refuses nothing else in it. That this goal
	// is false, half 1 0 giving .error, pkg/leanprove/except_test.go has
	// Lean prove.
	if !strings.Contains(errOut, "unsolved goals") {
		t.Errorf("Lean should leave a goal it cannot close:\n%s", errOut)
	}
}

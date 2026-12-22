package leanprove

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/whisker"
)

// exportWhisker exports a program with its theorems, as prove does, and reads
// the file.
func exportWhisker(t *testing.T, src string) *File {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	r := leanexport.Export(prog, info, leanexport.Options{Theorems: true})
	f, err := Read(r.Source)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// realLean answers the Lean on the PATH, or skips the test.
func realLean(t *testing.T) Lean {
	t.Helper()
	bin, err := exec.LookPath("lean")
	if err != nil {
		t.Skip("lean is not installed")
	}
	return RunLean(ResolveLean(context.Background(), bin), t.TempDir(), "")
}

// A function that divides by y with no requires on it stops where y is 0, so
// no proof of its theorem can be taken: Lean proves the theorem false. The
// statement is the one the export wrote, which states that half gives .ok.
func TestATheoremOfAFunctionThatCanStopIsFalseWhereItStops(t *testing.T) {
	f := exportWhisker(t, "fn half(x Int, y Int) Int\n  ensures result == x / y\n{\n  x / y\n}\n")
	statement := "match half x y with | .ok result => (((if y == 0 then .error .divByZero else if x == -2 ^ 63 && y == -1 then .error .overflow else pure (result == Int.tdiv x y)) : Except Whisker.Defect Bool) = .ok true) | .error _ => False"
	ranges := "(x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (y_range : -2 ^ 63 ≤ y ∧ y < 2 ^ 63)"
	if !strings.Contains(f.Source, "theorem half_ensures_1 (x : Int) (y : Int) "+ranges+" : "+statement+" := by sorry") {
		t.Fatalf("the statement is not the one expected:\n%s", f.Source)
	}
	lemma := "theorem half_stops : ¬ ∀ (x : Int) (y : Int), (-2 ^ 63 ≤ x ∧ x < 2 ^ 63) → (-2 ^ 63 ≤ y ∧ y < 2 ^ 63) → " + statement + " := fun h => h 1 0 (by omega) (by omega)\n"
	src := f.Assemble(Proofs{Lemmas: lemma})
	v, err := f.Check(context.Background(), src, realLean(t))
	if err != nil {
		t.Fatal(err)
	}
	// What is left is the sorry of the theorem, and nothing else: Lean ended
	// with 0, refused nothing, and said what every declaration rests on. The
	// warning at the sorry is a problem only to a Lean that quotes sorry as
	// Check looks for it; the axiom it rests on is one to every Lean.
	line := 1 + slices.IndexFunc(strings.Split(src, "\n"), func(l string) bool {
		return strings.HasPrefix(l, "theorem half_ensures_1 ")
	})
	sorryAt := regexp.MustCompile(fmt.Sprintf(":%d:\\d+: warning: declaration uses ['`]sorry['`]$", line))
	var sorries, axioms int
	for _, p := range v.Problems {
		switch {
		case sorryAt.MatchString(p):
			sorries++
		case p == "Whisker.half_ensures_1 rests on the axiom sorryAx":
			axioms++
		default:
			t.Errorf("Lean did not take the proof that the theorem is false: %s\n%s", p, v.Output)
		}
	}
	if sorries > 1 || axioms != 1 {
		t.Errorf("the sorry of the theorem is not what is left: %q\n%s", v.Problems, v.Output)
	}
}

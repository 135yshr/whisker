package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
)

// allUsableProof proves, with Lean's core alone, that allUsable of the
// password example holds exactly of the strings whose every byte is printable
// ASCII other than the space: its filter of toBytes is a List.filter over a
// List.map.
const allUsableProof = `
theorem allUsable_iff (s : Whisker.Bytes) : allUsable s = true ↔ ∀ b ∈ s, 0x21 ≤ b ∧ b ≤ 0x7e := by
  simp only [allUsable, beq_iff_eq, List.filter_eq_nil_iff, List.mem_map, forall_exists_index, and_imp,
    forall_apply_eq_imp_iff₂, Bool.or_eq_true, decide_eq_true_eq, not_or, Int.not_lt]
  refine forall₂_congr fun b _ => ?_
  simp only [UInt8.le_iff_toNat_le]
  constructor <;> intro h <;> simp_all <;> omega

#print axioms allUsable_iff
`

// [AC7] allUsable of the password example, a filter of toBytes, is written,
// and Lean takes a proof that it holds exactly where every byte is from 0x21
// to 0x7e, resting on Lean's own axioms only (#198).
func TestExportLeanWritesAllUsableOfThePasswordExample(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	path := passwordApp(t, func(s string) string { return s })
	out, errs, code := exportPath(t, path)
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	if strings.Contains(errs, "skipped: allUsable ") {
		t.Fatalf("allUsable is skipped:\n%s", errs)
	}
	const def = "def allUsable (s : Whisker.Bytes) : Bool := List.filter (fun (b : Int) => b < 33 || b > 126) (List.map (fun (b : UInt8) => (b.toNat : Int)) s) == []\n"
	if !strings.Contains(out, def) {
		t.Fatalf("no %q in:\n%s", def, out)
	}

	// The export is checked above; the proof needs Lean, and without it the
	// test is skipped rather than passed.
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	src := strings.Replace(out, "\nend Whisker\n", "\n"+allUsableProof+"\nend Whisker\n", 1)
	file := filepath.Join(t.TempDir(), "Password.lean")
	if err = os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := exec.Command(lean, file).CombinedOutput()
	if err != nil || strings.Contains(string(res), "error") {
		t.Fatalf("lean does not take the proof: %v\n%s\n%s", err, res, src)
	}
	m := regexp.MustCompile(`'Whisker\.allUsable_iff' depends on axioms: \[([^\]]*)\]`).FindStringSubmatch(string(res))
	if m == nil {
		t.Fatalf("lean does not name the axioms of the proof:\n%s", res)
	}
	for _, ax := range strings.Split(m[1], ",") {
		if ax = strings.TrimSpace(ax); !slices.Contains([]string{"propext", "Classical.choice", "Quot.sound"}, ax) {
			t.Errorf("the proof rests on %s, which is not one of Lean's own axioms:\n%s", ax, res)
		}
	}
}

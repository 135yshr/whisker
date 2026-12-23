package leanexport_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// whileLib holds Go loops with only a condition and without one, in the
// three forms a loop gives: what it carries, what it returns, and both.
const whileLib = "func Halve(n int) int {\n\tc := 0\n\tfor n > 0 {\n\t\tn /= 2\n\t\tc++\n\t}\n\treturn c\n}\n\n" +
	"func Index(xs []int, v int) int {\n\ti := 0\n\tfor {\n\t\tif i >= len(xs) {\n\t\t\treturn -1\n\t\t}\n\t\tif xs[i] == v {\n\t\t\treturn i\n\t\t}\n\t\ti++\n\t}\n}\n\n" +
	"func Find(xs []int, v int) int {\n\ti := 0\n\tfor i < len(xs) {\n\t\tif xs[i] == v {\n\t\t\treturn i\n\t\t}\n\t\ti++\n\t}\n\treturn -i\n}\n\n" +
	"func First(n int) int {\n\tfor n > 100 {\n\t\treturn n\n\t}\n\treturn 0\n}\n\n" +
	"func Skip(xs []int) int {\n\ts, i := 0, 0\n\tfor i < len(xs) {\n\t\ti++\n\t\tif xs[i-1] < 0 {\n\t\t\tcontinue\n\t\t}\n\t\tif xs[i-1] == 0 {\n\t\t\tbreak\n\t\t}\n\t\ts += xs[i-1]\n\t}\n\treturn s\n}\n"

const whileMain = "fn halve(n Int) Int { lib.halve(n) }\n\nfn index(xs List[Int], v Int) Int { lib.index(xs, v) }\n\nfn find(xs List[Int], v Int) Int { lib.find(xs, v) }\n\nfn first(n Int) Int { lib.first(n) }\n\nfn skip(xs List[Int]) Int { lib.skip(xs) }\n"

// The termination proofs the AI would be asked for, which the tests supply.
var whileTerminations = map[string]string{
	"lib.Halve.loop1": "termination_by n.toInt.toNat\ndecreasing_by all_goals whisker [Int64.toInt_div]",
	"lib.Index.loop1": "termination_by (Int64.ofNat xs.length).toInt - i.toInt |>.toNat\ndecreasing_by all_goals whisker",
	"lib.Find.loop1":  "termination_by (Int64.ofNat xs.length).toInt - i.toInt |>.toNat\ndecreasing_by all_goals whisker",
	"lib.Skip.loop1":  "termination_by (Int64.ofNat xs.length).toInt - i.toInt |>.toNat\ndecreasing_by all_goals whisker",
}

// A loop with only a condition, or without one, is a definition of its own
// that takes what the function binds and its body reads, then what it carries,
// and calls itself with what an iteration leaves in them. It gives what it
// carries, some of what it returns or none, or a Sum of both, which the
// function goes on from. It has no termination proof under it: the file says
// so, prove asks for one, and the comparison with Go is told to evaluate it
// without one.
func TestAGoLoopWithOnlyAConditionIsARecursiveDefinition(t *testing.T) {
	t.Parallel()
	r := exportGo(t, whileLib, whileMain)
	if len(r.Skipped) > 0 {
		t.Errorf("skipped: %v", r.Skipped)
	}
	wants(t, r,
		"def lib.Halve.loop1 (n : Int64) (c : Int64) : Int64 × Int64 :=\n"+
			"  if n > 0 then\n"+
			"    let n : Int64 := n / 2\n"+
			"    let c : Int64 := c + 1\n"+
			"    lib.Halve.loop1 n c\n"+
			"  else\n"+
			"    (n, c)\n\n",
		"def lib.Halve (n : Int64) : Int64 :=\n"+
			"  let c : Int64 := 0\n"+
			"  let (n, c) := lib.Halve.loop1 n c\n"+
			"  c\n",
		"def lib.Index.loop1 (xs : List Int64) (v : Int64) (i : Int64) : Except Whisker.Defect Int64 := do\n",
		"      pure i\n",
		"    lib.Index.loop1 xs v i\n\n",
		"def lib.Index (xs : List Int64) (v : Int64) : Except Whisker.Defect Int64 := do\n  let i : Int64 := 0\n  lib.Index.loop1 xs v i\n",
		"def lib.Find.loop1 (xs : List Int64) (v : Int64) (i : Int64) : Except Whisker.Defect (Sum Int64 Int64) := do\n",
		"      pure (Sum.inl i)\n",
		"    pure (Sum.inr i)\n",
		"  let __v1 : Sum Int64 Int64 ← lib.Find.loop1 xs v i\n  match __v1 with\n  | Sum.inl r => pure r\n  | Sum.inr i =>\n    pure (-i)\n",
		"def lib.First.loop1 (n : Int64) : Option Int64 :=\n  if n > 100 then\n    some n\n  else\n    none\n",
		"def lib.Skip.loop1 (xs : List Int64) (i : Int64) (s : Int64) : Except Whisker.Defect (Int64 × Int64) := do\n",
		"  let (i, s) ← lib.Skip.loop1 xs i s\n",
		noteRecursion,
	)
	if strings.Contains(r.Source, "decreasing_by") || strings.Contains(r.Source, "termination_by") {
		t.Errorf("a termination proof is written:\n%s", r.Source)
	}
	for _, d := range r.Defs {
		switch d.Name {
		case "lib.Halve", "lib.Index", "lib.Find", "lib.Skip":
			if len(d.OpenLoops) != 1 || d.OpenLoops[0] != d.Name+".loop1" {
				t.Errorf("%s: open loops %v", d.Name, d.OpenLoops)
			}
		case "lib.First":
			// Its loop returns at the first iteration, and does not call
			// itself.
			if len(d.OpenLoops) != 0 {
				t.Errorf("%s: open loops %v", d.Name, d.OpenLoops)
			}
		}
	}
	f, err := leanprove.Read(r.Source)
	if err != nil {
		t.Fatal(err)
	}
	for n := range whileTerminations {
		if !slices.Contains(f.Defs, n) || slices.Contains(f.Measured, n) {
			t.Errorf("%s is not a definition prove asks a termination proof of: defs %v, measured %v", n, f.Defs, f.Measured)
		}
	}
	leanAccepts(t, r.Source)
	src := f.Assemble(leanprove.Proofs{Termination: whileTerminations})
	leanTakesWhole(t, src)
	leanEvals(t, src,
		[2]string{"lib.Halve 8", "4"},
		[2]string{"lib.Halve 0", "0"},
		[2]string{"lib.Index [5, 7, 9] 7", "Except.ok 1"},
		[2]string{"lib.Index [5, 7, 9] 4", "Except.ok (-1)"},
		[2]string{"lib.Find [5, 7, 9] 9", "Except.ok 2"},
		[2]string{"lib.Find [5, 7, 9] 4", "Except.ok (-3)"},
		[2]string{"lib.First 101", "101"},
		[2]string{"lib.First 5", "0"},
		[2]string{"lib.Skip [1, -2, 3, 0, 5]", "Except.ok 4"},
	)
}

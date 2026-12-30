package leanexport_test

import (
	"strings"
	"testing"
)

const terminationLib = `import "unicode/utf8"

func Runes(s string) int {
	n := 0
	for len(s) > 0 {
		_, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		n++
	}
	return n
}

func Escapes(s string, escaped bool) int {
	i, l := 0, len(s)
	for i < l {
		if escaped && s[i] == '\\' {
			i++
		}
		i++
	}
	return i
}

func step(s string) int {
	if len(s) == 0 {
		return 0
	}
	return int(s[0]) + 1
}

func Jumps(s string) int {
	n := 0
	for len(s) > 0 {
		k := step(s)
		s = s[k:]
		n++
	}
	return n
}

func Swaps(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func Drops(s string) int {
	n := 0
	for len(s) > 0 {
		s = s[1:]
		n++
	}
	return n
}

func Counts(s string, escaped bool) int {
	i := 0
	for i < len(s) {
		if escaped && s[i] == '\\' {
			n := i
			_ = n
		}
		i++
	}
	return i
}

func Twos(s string) int {
	i := 0
	for i < 100 {
		i += 2
	}
	return i
}

func Checked(s string) int {
	n := 0
	for len(s) > 0 {
		_, size := utf8.DecodeRuneInString(s)
		if size <= 0 {
			break
		}
		s = s[size:]
		n++
	}
	return n
}

func half(n int) int { return n / 2 }

func Halves(n int) int {
	for n > 0 {
		n = half(n)
	}
	return n
}
`

// A loop with only a condition is written into Run where no proof that its
// definition ends could exist: its end rests on what a name taken apart or
// bound by ← holds, or on a check, which Lean's goal at the loop's call of
// itself has not. Every other loop is a definition as before, whose
// termination is left to the proof.
func TestALoopWhoseEndLeanCannotBeShownIsARun(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	runs := map[string]bool{
		"Runes": true, "Escapes": true, "Jumps": true, "Swaps": true,
		"Drops": false, "Counts": false, "Twos": false, "Checked": false, "Halves": false,
	}
	args := map[string][2]string{
		"Escapes": {"s String, b Bool", "s, b"}, "Counts": {"s String, b Bool", "s, b"},
		"Swaps": {"a Int, b Int", "a, b"}, "Halves": {"n Int", "n"},
	}
	for n := range runs {
		a, ok := args[n]
		if !ok {
			a = [2]string{"s String", "s"}
		}
		low := strings.ToLower(n)
		src.WriteString("fn " + low + "(" + a[0] + ") Int\n  ensures true\n{ lib." + low + "(" + a[1] + ") }\n\n")
	}
	r := exportGo(t, terminationLib, src.String())
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	for n, run := range runs {
		_, after, ok := strings.Cut(r.Source, "\ndef lib."+n+".loop1 ")
		if !ok {
			t.Errorf("%s: no loop in:\n%s", n, r.Source)
			continue
		}
		head, _, _ := strings.Cut(after, "\n")
		if got := strings.Contains(head, "Whisker.Run "); got != run {
			t.Errorf("%s: a Run: %t, want %t: %s", n, got, run, head)
		}
		low := strings.ToLower(n)
		if got := strings.Contains(theoremOf(t, r.Source, low+"_ensures_1"), "Run.Ends ("); got != run {
			t.Errorf("%s: the theorem states Run.Ends: %t, want %t", n, got, run)
		}
	}
	leanTakesWhole(t, withTermination(t, r.Source))
}

// withTermination is src with a termination proof under each loop that is written as a
// definition, which shows that each of them can be proved to end.
func withTermination(t *testing.T, src string) string {
	t.Helper()
	step := func(measure, bound string) string {
		return "termination_by " + measure + "\ndecreasing_by\n  all_goals\n" +
			"    have := Int64.toInt_lt " + bound + "\n" +
			"    simp (config := { zetaDelta := true }) only [Int64.lt_iff_toInt_lt, Int64.toInt_add, Int64.reduceToInt, Int.bmod_def] at *\n" +
			"    omega\n"
	}
	// A string that a cond says is not empty.
	const nonEmpty = "    have full : ∀ x : Whisker.Bytes, Int64.ofNat x.length > 0 → x.length ≠ 0 := by\n" +
		"      intro x hx e\n      rw [e] at hx\n      contradiction\n    have := full _ (by assumption)\n"
	for n, proof := range map[string]string{
		"Halves": "termination_by n.toInt.toNat\ndecreasing_by\n  all_goals\n" +
			"    simp (config := { zetaDelta := true }) only [gt_iff_lt, Int64.lt_iff_toInt_lt, lib.half, Int64.reduceToInt] at *\n" +
			"    rw [Int64.toInt_div_of_ne_right _ _ (by decide)]\n" +
			"    simp only [Int64.reduceToInt]\n    rw [Int.tdiv_eq_ediv_of_nonneg (by omega)]\n    omega\n",
		"Drops": "termination_by s.length\ndecreasing_by\n  all_goals\n" + nonEmpty +
			"    simp (config := { zetaDelta := true }) only [List.length_drop]\n    omega\n",
		"Checked": "termination_by s.length\ndecreasing_by\n  all_goals\n" + nonEmpty +
			"    have h : ¬ size.toInt ≤ (0 : Int64).toInt := fun c => (by assumption : ¬ size ≤ 0) (Int64.le_iff_toInt_le.mpr c)\n" +
			"    simp only [Int64.reduceToInt] at h\n" +
			"    simp (config := { zetaDelta := true }) only [List.length_drop]\n    omega\n",
		"Counts": step("((Int64.ofNat s.length).toInt - i.toInt).toNat", "(Int64.ofNat s.length)"),
		"Twos":   step("(100 - i.toInt).toNat", "(100 : Int64)"),
	} {
		start := strings.Index(src, "\ndef lib."+n+".loop1 ")
		end := strings.Index(src[start+1:], "\n\n")
		if start < 0 || end < 0 {
			t.Fatalf("no loop of %s", n)
		}
		at := start + 1 + end + 1
		src = src[:at] + proof + src[at:]
	}
	return src
}

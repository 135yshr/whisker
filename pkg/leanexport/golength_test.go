package leanexport_test

import (
	"os"
	"strings"
	"testing"
)

// theoremOf is the statement of the theorem named n in src.
func theoremOf(t *testing.T, src, n string) string {
	t.Helper()
	_, after, ok := strings.Cut(src, "\ntheorem "+n+" ")
	if !ok {
		t.Fatalf("no theorem %s in:\n%s", n, src)
	}
	line, _, _ := strings.Cut(after, "\n")
	return line
}

const lengthLib = `func Count(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n++
	}
	return n
}

func Room(s string) int { return len(make([]bool, 2*len(s)+2)) }

func First(s string) int { return len(s) }

type Mark struct{ None [0]int }

type Held struct {
	Name  string
	Marks []Mark
	Ints  []int
}

func Walk(h Held) int {
	n := 0
	for i := 0; i < len(h.Name); i++ {
		n++
	}
	return n
}
`

// A theorem that reaches Go code with a loop or a make, through its function,
// its requires or the clause it states, assumes lengths below 2^47, so that an
// index stepped by two and a make of twice a length are as Go runs them. Every
// other theorem keeps 2^63, and so do lengths of elements of no size.
func TestTheLengthsATheoremAssumes(t *testing.T) {
	t.Parallel()
	r := exportGo(t, lengthLib,
		"fn count(s String, xs List[Int]) Int\n  ensures true\n{ lib.count(s) }\n\n"+
			"fn room(s String) Int\n  ensures true\n{ lib.room(s) }\n\n"+
			"fn first(s String) Int\n  ensures true\n{ lib.first(s) }\n\n"+
			"fn pure(s String) Int\n  ensures true\n{ len(s) }\n\n"+
			"fn asked(s String) Int\n  requires lib.count(s) > 0\n  ensures true\n{ len(s) }\n\n"+
			"fn stated(s String) Int\n  ensures result >= 0\n  ensures lib.count(s) >= 0\n{ len(s) }\n\n"+
			"fn walk(h lib.Held) Int\n  ensures true\n{ lib.walk(h) }\n")
	for n, want := range map[string]string{
		"count_ensures_1":  "(s_lt : s.length < 2 ^ 47) (xs_range : xs.length < 2 ^ 47 ∧ ",
		"room_ensures_1":   "(s_lt : s.length < 2 ^ 47)",
		"first_ensures_1":  "(s_lt : s.length < 2 ^ 63)",
		"pure_ensures_1":   "(s_lt : s.length < 2 ^ 63)",
		"asked_ensures_1":  "(s_lt : s.length < 2 ^ 47)",
		"stated_ensures_1": "(s_lt : s.length < 2 ^ 63)",
		"stated_ensures_2": "(s_lt : s.length < 2 ^ 47)",
		"walk_ensures_1":   "h.Name.length < 2 ^ 47 ∧ (h.Marks.length < 2 ^ 63 ∧ ∀ e ∈ h.Marks, e.None.length = 0) ∧ h.Ints.length < 2 ^ 47",
	} {
		if got := theoremOf(t, r.Source, n); !strings.Contains(got, want) {
			t.Errorf("%s: no %q in %s", n, want, got)
		}
	}
	leanTakesWhole(t, r.Source)
}

// Where an int is 32 bits, the lengths are below 2^31 as before.
func TestTheLengthsATheoremAssumesOn386(t *testing.T) {
	t.Parallel()
	r := exportGoIn(t, append(os.Environ(), "GOOS=linux", "GOARCH=386"), lengthLib, "fn count(s String) Int\n  ensures true\n{ lib.count(s) }\n")
	if got := theoremOf(t, r.Source, "count_ensures_1"); !strings.Contains(got, "s.length < 2 ^ 31)") {
		t.Errorf("%s", got)
	}
}

// A make of twice a length and a little more stops for no string of the
// theorem: the theorem that says so has a proof.
func TestAMakeOfTwiceALengthDoesNotStop(t *testing.T) {
	t.Parallel()
	r := exportGo(t, lengthLib, "fn room(s String) Int\n  ensures true\n{ lib.room(s) }\n")
	proved := strings.Replace(r.Source, ":= by sorry", `:= by
  have len : (Int64.ofNat s.length).toInt = s.length := Whisker.i64_len s (by omega)
  have two : (2 * Int64.ofNat s.length + 2).toInt = 2 * s.length + 2 := by
    rw [Int64.toInt_add, Int64.toInt_mul, len]
    simp [Int.bmod_def]
    omega
  unfold room lib.Room
  simp only [two]
  rw [if_neg]
  · simp [bind, Except.bind, pure, Except.pure]
  · simp
    omega`, 1)
	leanTakesWhole(t, proved)
}

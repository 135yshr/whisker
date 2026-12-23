package leanprove

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// statementOf is the statement of the header below.
const splitStatement = `theorem f_ensures_1
    (x : Int := 0) -- a default, and a := in a comment: := by sorry
    (xs : List Int)
    /- and in a block comment := by sorry -/
    (h : x > 0) :
    let y := x
    have z : Nat := 0
    y > (match xs with | [] => 0 | _ => 0)`

const splitSource = `namespace Whisker

def f (x : Int) : Int := x

-- Each theorem states a contract: the requires clauses are its hypotheses and the
protected ` + splitStatement + ` := by sorry

theorem g
    (x : Int) : x = x :=
  by
  sorry

theorem h : True := by sorry

end Whisker
`

func TestReadTakesAHeaderOverSeveralLines(t *testing.T) {
	t.Parallel()
	f, err := Read(splitSource)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(f.Theorems, " "), "f_ensures_1 g h"; got != want {
		t.Fatalf("theorems: %q, want %q", got, want)
	}
	if got := f.Statements["f_ensures_1"]; got != splitStatement {
		t.Errorf("statement:\n%s\nwant:\n%s", got, splitStatement)
	}
	if got, want := f.Statements["g"], "theorem g\n    (x : Int) : x = x"; got != want {
		t.Errorf("statement of g: %q, want %q", got, want)
	}
}

// The hash of a statement on one line is what it was, so that proof files
// committed before stay good.
// What a comment of a header holds is no theorem and ends no header, and a
// comment mark in a line comment opens and closes nothing.
func TestACommentInAHeaderHoldsNoTheorem(t *testing.T) {
	t.Parallel()
	const source = `namespace Whisker

theorem f_ensures_1
    -- not the end of a comment: -/
    /- a comment
theorem ghost : False := by sorry
-/
    (x : Int) : x = x := by sorry

theorem g : True := by sorry

end Whisker
`
	f, err := Read(source)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(f.Theorems, " "), "f_ensures_1 g"; got != want {
		t.Fatalf("theorems: %q, want %q", got, want)
	}
	if got := f.Assemble(Proofs{Theorems: map[string]string{"ghost": "trivial"}}); got != source {
		t.Errorf("assembled with no proof of its theorems:\n%s", got)
	}
	if got := f.Assemble(Proofs{Theorems: map[string]string{"g": "trivial"}}); !strings.Contains(got, "theorem ghost : False := by sorry\n-/\n    (x : Int) : x = x := by sorry\n") {
		t.Errorf("assembled:\n%s", got)
	}
}

func TestTheStatementOfAOneLineHeaderKeepsItsHash(t *testing.T) {
	t.Parallel()
	f, err := Read("namespace Whisker\nprotected theorem A (x : Int) : x = x := by sorry\nend Whisker\n")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.Statements["A"], "theorem A (x : Int) : x = x"; got != want {
		t.Errorf("statement: %q, want %q", got, want)
	}
}

func TestAHeaderThatNeverEndsIsAnError(t *testing.T) {
	t.Parallel()
	_, err := Read("namespace Whisker\ntheorem lost (x : Int) :\n    x = x\n\ntheorem next : True := by sorry\nend Whisker\n")
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("err = %v, want one that names line 2", err)
	}
}

func TestAProofFileKeepsAHeaderOverSeveralLines(t *testing.T) {
	t.Parallel()
	f, err := Read(splitSource)
	if err != nil {
		t.Fatal(err)
	}
	proofs := Proofs{Theorems: map[string]string{"f_ensures_1": "omega", "g": "rfl"}}
	src := f.Assemble(proofs)
	for _, want := range []string{
		"protected " + splitStatement + " := by\n  -- whisker: proof f_ensures_1 " + StatementHash(splitStatement) + "\n  omega\n  -- whisker: end\n",
		"theorem g\n    (x : Int) : x = x :=\n  by\n  -- whisker: proof g ",
		"theorem h : True := by sorry\n",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("no %q in:\n%s", want, src)
		}
	}
	m, err := ReadMarked(src)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed, missing, gone := f.Reuse(m)
	if len(changed)+len(gone) != 0 || strings.Join(missing, " ") != "h" {
		t.Errorf("changed %v, missing %v, gone %v", changed, missing, gone)
	}
	if again := f.Assemble(kept); again != src {
		t.Errorf("assembled again:\n%s\nwant:\n%s", again, src)
	}

	// Lean's errors in any line of a header, or in its proof, are the
	// theorem's.
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		var want string
		switch {
		case strings.Contains(l, "(h : x > 0)"), strings.TrimSpace(l) == "omega":
			want = "f_ensures_1"
		case strings.TrimSpace(l) == "(x : Int) : x = x :=", strings.TrimSpace(l) == "rfl":
			want = "g"
		default:
			continue
		}
		b := f.Blame(src, []string{"Compare.lean:" + strconv.Itoa(i+1) + ":2: error: no"})
		if b[0].Theorem != want {
			t.Errorf("line %d %q: blamed on %q, want %q", i+1, l, b[0].Theorem, want)
		}
	}
}

func TestLeanTakesAProofUnderAHeaderOverSeveralLines(t *testing.T) {
	t.Parallel()
	lean := realLean(t)
	f, err := Read("namespace Whisker\n\ntheorem t\n    (x : Int := 0)\n    -- := by sorry\n    (h : x > 0) :\n    let y := x\n    y > 0 := by sorry\n\nend Whisker\n")
	if err != nil {
		t.Fatal(err)
	}
	src := f.Assemble(Proofs{Theorems: map[string]string{"t": "exact h"}})
	v, err := f.Check(context.Background(), src, lean)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Fatalf("not proved: %v\n%s\n%s", v.Problems, v.Output, src)
	}
}

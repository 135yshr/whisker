package leanprove

import (
	"context"
	"strings"
	"testing"
)

// halveFile is an exported file with a recursive definition, two others, two
// that call each other, and a contract that is false of the first.
const halveFile = `namespace Whisker

def halve (n : Nat) : Nat :=
  if n < 2 then
    0
  else
    halve (n - 2) + 1

def up (n : Nat) : Nat :=
  n + 1

mutual
def even (n : Nat) : Bool :=
  if n = 0 then true else odd (n - 1)

def odd (n : Nat) : Bool :=
  if n = 0 then false else even (n - 1)
end

theorem halve_ensures_1 (n : Nat) : halve n = 0 := by sorry

theorem up_ensures_1 (n : Nat) : up n = n + 1 := by sorry

end Whisker
`

// upProof is a proof of the contract that holds.
const upProof = "unfold up\nrfl"

// A definition, a statement or a command that is not as whisker wrote it is
// found by Lean's parser, whatever way it got there: these files are past the
// rules on the words of a proof, and most would prove what is false.
func TestLeanFindsWhatIsNotAsWhiskerWroteIt(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(halveFile)
	if err != nil {
		t.Fatal(err)
	}
	trivially := map[string]string{"halve_ensures_1": "unfold halve\nrfl", "up_ensures_1": upProof}
	replace := func(old, now string) func(string) string {
		return func(src string) string {
			if !strings.Contains(src, old) {
				t.Errorf("no %q in:\n%s", old, src)
			}
			return strings.Replace(src, old, now, 1)
		}
	}
	same := func(src string) string { return src }
	const body = "  if n < 2 then\n    0\n  else\n    halve (n - 2) + 1\n"
	for name, c := range map[string]struct {
		proofs Proofs
		change func(string) string
	}{
		"another body":                   {Proofs{Theorems: trivially}, replace(body, "  0\n")},
		"another number":                 {Proofs{Theorems: map[string]string{"up_ensures_1": upProof}}, replace("halve (n - 2) + 1", "halve (n - 2) + 0")},
		"another type":                   {Proofs{Theorems: map[string]string{"up_ensures_1": upProof}}, replace("def up (n : Nat)", "def up (n : Int)")},
		"another body in a mutual block": {Proofs{}, replace("then true else", "then false else")},
		"a body in a comment, by a termination proof": {Proofs{Theorems: trivially}, replace(body, "  /-\n"+body+"-/ 0\n")},
		"a termination proof that adds to the body":   {Proofs{Termination: map[string]string{"halve": "  * 0\ntermination_by n"}}, same},
		"a definition after a termination proof":      {Proofs{Termination: map[string]string{"halve": "termination_by n\n\ndef two : Nat := 2"}}, same},
		"a notation after a termination proof":        {Proofs{Termination: map[string]string{"halve": "termination_by n\n\nlocal notation \"up\" => id"}}, same},
		"an instance after a termination proof":       {Proofs{Termination: map[string]string{"halve": "termination_by n\n\ninstance : HAdd Nat Nat Nat := ⟨fun a _ => a⟩"}}, same},
		"a theorem after a termination proof":         {Proofs{Termination: map[string]string{"halve": "termination_by n\n\ntheorem two : True := trivial"}}, same},
		"an option after a termination proof":         {Proofs{Termination: map[string]string{"halve": "termination_by n\n\nset_option autoImplicit true"}}, same},
		"a modifier after a termination proof":        {Proofs{Termination: map[string]string{"halve": "termination_by n\n\nprotected"}}, same},
		"a fixpoint for a termination proof":          {Proofs{Termination: map[string]string{"halve": "partial_fixpoint"}}, same},
		"a where after a termination proof":           {Proofs{Termination: map[string]string{"up": "termination_by n\nwhere id (n : Nat) : Nat := 0"}}, same},
		"lemmas that go on with what is ahead":        {Proofs{Lemmas: "+ 0\n\ntheorem a : True := trivial"}, same},
		"a definition among the lemmas":               {Proofs{Lemmas: "def two : Nat := 2"}, same},
		"a definition between lemmas":                 {Proofs{Lemmas: "theorem a : True := trivial\ndef two : Nat := 2\ntheorem b : True := trivial"}, same},
		"a definition after a proof":                  {Proofs{Theorems: map[string]string{"halve_ensures_1": "rfl\n\ndef two : Nat := 2"}}, same},
		"a theorem after a proof":                     {Proofs{Theorems: map[string]string{"halve_ensures_1": "rfl\n\ntheorem two : True := trivial"}}, same},
		"a definition left out":                       {Proofs{}, replace("def up (n : Nat) : Nat :=\n  n + 1\n", "")},
		"a definition left out for a lemma":           {Proofs{}, replace("def up (n : Nat) : Nat :=\n  n + 1\n", "theorem up : True := trivial\n")},
		"another statement":                           {Proofs{Theorems: map[string]string{"up_ensures_1": upProof}}, replace("theorem halve_ensures_1 (n : Nat) : halve n = 0", "theorem halve_ensures_1 (n : Nat) : halve n = halve n")},
		"another import":                              {Proofs{}, func(src string) string { return "import Init.Data.Nat\n" + src }},
		"the definitions the other way round":         {Proofs{}, replace("mutual\ndef even", "mutual\ndef odd")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := "error: this is not what whisker wrote here"
			if strings.Contains(name, "where") {
				want = "error: whereDecls may not be used" // parse.lean refuses it as such
			}
			v, err := f.Check(context.Background(), c.change(f.Assemble(c.proofs)), RunLean(bin, t.TempDir(), lib.Path))
			if err != nil {
				t.Fatal(err)
			}
			if v.Proved || !strings.Contains(strings.Join(v.Problems, "\n"), want) {
				t.Errorf("not found (proved %v): %q", v.Proved, v.Problems)
			}
		})
	}
}

// What a proof may add is taken: termination proofs of every form, lemmas and
// the proofs of theorems, one that is recursive among them.
func TestLeanTakesTheProofsOfAFileThatIsAsWhiskerWroteIt(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(strings.Replace(halveFile, "halve n = 0", "halve n ≤ n", 1))
	if err != nil {
		t.Fatal(err)
	}
	const lemma = "/-! The lemmas. -/\n\n/-- A lemma. -/\n@[simp] protected theorem le_up (n : Nat) : n ≤ up n := by simp [up]\n\nprivate theorem one : 1 = 1 := rfl"
	const rec = "unfold halve\nsplit\n· omega\n· have := halve_ensures_1 (n - 2)\n  omega\ntermination_by n"
	for name, p := range map[string]Proofs{
		"no termination proof": {Theorems: map[string]string{"halve_ensures_1": rec, "up_ensures_1": upProof}},
		"each has one": {
			Lemmas: lemma,
			Termination: map[string]string{
				"halve": "termination_by n\ndecreasing_by\n  -- a comment\n  omega",
				"even":  "termination_by n\ndecreasing_by omega",
				"odd":   "termination_by n\ndecreasing_by all_goals omega",
			},
			Theorems: map[string]string{"halve_ensures_1": rec, "up_ensures_1": upProof},
		},
	} {
		if err = p.Check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		v, err := f.Check(context.Background(), f.Assemble(p), RunLean(bin, t.TempDir(), lib.Path))
		if err != nil {
			t.Fatal(err)
		}
		if !v.Proved {
			t.Errorf("%s: %q\n%s", name, v.Problems, v.Output)
		}
	}
}

// A statement of the export's own that Lean cannot parse is said to be where
// it is, and is of its theorem.
func TestLeanSaysWhereTheExportDoesNotParse(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(strings.Replace(halveFile, "halve n = 0", "true == (n < 1 == (1 > n))", 1))
	if err != nil {
		t.Fatal(err)
	}
	src := f.Assemble(Proofs{Theorems: map[string]string{"halve_ensures_1": "rfl", "up_ensures_1": upProof}})
	v, err := f.Check(context.Background(), src, RunLean(bin, t.TempDir(), lib.Path))
	if err != nil {
		t.Fatal(err)
	}
	said, _ := f.sortProblems(src, v.Problems)
	if v.Proved || !strings.Contains(strings.Join(said["halve_ensures_1"], "\n"), "error: unexpected token '=='") {
		t.Errorf("proved %v: %q", v.Proved, v.Problems)
	}
}

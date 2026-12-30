package leanprove

import (
	"context"
	"strings"
	"testing"
)

// guideFile is an exported file with the definitions of the guide's example
// and the theorem its answer proves.
const guideFile = "import Whisker\nimport Whisker.Std\nimport Whisker.Run\n\nnamespace Whisker\n\n" + guideDefinitions + `
-- Each theorem states a contract: the requires clauses are its hypotheses and the
-- ensures clause its conclusion. Replace each ` + "`sorry`" + ` with a proof.

theorem walk_ensures_1 (s : Bytes) (s_lt : s.length < 2 ^ 63) : Run.Ends (walk s) (fun result => result = (s.length : Int)) := by sorry

end Whisker
`

// The guide is in the prompt of a file with a loop or a Run, and of no other.
func TestThePromptGuidesALoopOnlyWhereThereIsOne(t *testing.T) {
	t.Parallel()
	const head = "How to prove a loop."
	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"a Run": {guideFile, true},
		"a loop that ends": {"import Whisker\n\nnamespace Whisker\n\ndef lib.F.loop1 (n : Nat) : Nat :=\n  n\n\n" +
			"theorem f_ensures_1 : lib.F.loop1 0 = 0 := by sorry\n\nend Whisker\n", true},
		"no loop": {"import Whisker\n\nnamespace Whisker\n\ndef f (n : Nat) : Nat :=\n  n\n\n" +
			"theorem f_ensures_1 : f 0 = 0 := by sorry\n\nend Whisker\n", false},
	} {
		f, err := Read(c.src)
		if err != nil {
			t.Fatal(err)
		}
		prompt := f.prompt(c.src, f.Theorems, nil, nil, false, "", nil)
		if got := strings.Contains(prompt, head); got != c.want {
			t.Errorf("%s: the guide is in the prompt: %t\n%s", name, got, prompt)
		}
		if name == "a loop that ends" && strings.Contains(prompt, "utf8.Trimmed") {
			t.Errorf("%s: it names lemmas of a module the file does not import", name)
		}
	}
}

// What the guide recommends is taken by the rules on an answer, and a mutual
// block, which it says is refused, is.
func TestTheGuidesAnswerIsTaken(t *testing.T) {
	t.Parallel()
	f, err := Read(guideFile)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.ParseReply(guideAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Check(); err != nil {
		t.Fatal(err)
	}
	if err = (Proofs{Lemmas: "private theorem t : True := by\n  trivial\ntheorem u (n : Nat) : True := by\n  induction n using Nat.strongRecOn\n  trivial"}).Check(); err != nil {
		t.Errorf("a helper the guide allows: %v", err)
	}
	if err = (Proofs{Lemmas: "mutual\ntheorem t : True := by trivial\nend"}).Check(); err == nil {
		t.Error("a mutual block is taken")
	}

	bin, err := lookLean()
	if err != nil {
		t.Skip(err)
	}
	bin = ResolveLean(context.Background(), bin)
	lib, err := BuildLibrary(context.Background(), LibraryOptions{
		Lean: bin, LeanVersion: LeanVersion(context.Background(), bin), Version: "test", Cache: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.Check(context.Background(), f.Assemble(p), RunLean(bin, t.TempDir(), lib.Path))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Errorf("Lean did not take the guide's example: %v\n%s", v.Problems, v.Output)
	}
}

package leanprove

import (
	"context"
	"slices"
	"testing"

	leanlib "github.com/135yshr/whisker/lean"
)

// [#240] A file an older whisker exported writes the models it calls between
// ModelsBegin and ModelsEnd: what is between them is still the export's, and
// not among the definitions and theorems a proof is asked for.
func TestTheModelsOfAnOlderExportAreNotAskedFor(t *testing.T) {
	t.Parallel()
	f, err := Read("namespace Whisker\n\n" + ModelsBegin + "\n\ndef utf8.chunks : Nat := 0\n\ntheorem strings.Join_nil : True := by sorry\n\n" +
		ModelsEnd + "\n\ndef roundTrip : Nat := 0\n\nend Whisker\n")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Defs, []string{"roundTrip"}) || len(f.Theorems) != 0 {
		t.Errorf("defs %v, theorems %v", f.Defs, f.Theorems)
	}
}

// [#202 AC4] The models a file calls are not among the definitions the AI is
// asked a termination section for, nor is one taken for them; and a proof
// that join puts back together what split takes apart, with the lemma of the
// library's models, is taken: Lean accepts the whole file, and every
// declaration in it rests on Lean's own axioms.
func TestAProofWithTheModelsLemmasIsTaken(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn roundTrip(s String, sep String) String\n  ensures result == s\n{\n  join(split(s, sep), sep)\n}\n")
	if !slices.Contains(f.Imports, leanlib.StdModule) {
		t.Fatalf("the models are not imported:\n%s", f.Source)
	}
	if !slices.Equal(f.Defs, []string{"roundTrip"}) || len(f.Measured) != 0 {
		t.Errorf("defs %v, measured %v", f.Defs, f.Measured)
	}
	if _, perr := f.ParseReply("### termination strings.Split\ndecreasing_by omega\n"); perr == nil {
		t.Error("a termination section for a model is taken")
	}
	if got := f.Assemble(Proofs{Termination: map[string]string{"utf8.chunks": "decreasing_by omega"}}); got != f.Source {
		t.Errorf("the file changed:\n%s", got)
	}
	p, err := f.ParseReply("### proof roundTrip_ensures_1\nsimp [roundTrip, strings.Join_Split]\n")
	if err != nil {
		t.Fatal(err)
	}
	bin, lib := libraryLean(t)
	v, err := f.Check(context.Background(), f.Assemble(p), RunLean(bin, t.TempDir(), lib.Path))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Errorf("Lean did not take it: %v\n%s", v.Problems, v.Output)
	}
}

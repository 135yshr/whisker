package leanprove

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// The lines the models are written between are the export's.
func TestTheModelsAreMarkedAsTheExportMarksThem(t *testing.T) {
	t.Parallel()
	if ModelsBegin != leanexport.ModelsBegin || ModelsEnd != leanexport.ModelsEnd {
		t.Errorf("leanprove reads the models between %q and %q, leanexport writes them between %q and %q",
			ModelsBegin, ModelsEnd, leanexport.ModelsBegin, leanexport.ModelsEnd)
	}
}

// [#202 AC4] The models a file calls are not among the definitions the AI is
// asked a termination section for, nor is one taken for them; and a proof
// that join puts back together what split takes apart, with the lemma of the
// models the file writes, is taken: Lean accepts the whole file, and every
// declaration in it rests on Lean's own axioms.
func TestAProofWithTheModelsLemmasIsTaken(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn roundTrip(s String, sep String) String\n  ensures result == s\n{\n  join(split(s, sep), sep)\n}\n")
	if !strings.Contains(f.Source, "\ntheorem strings.Join_Split ") {
		t.Fatalf("the lemma is not written:\n%s", f.Source)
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
	bin, err := lookLean()
	if err != nil {
		return
	}
	bin = ResolveLean(context.Background(), bin)
	v, err := f.Check(context.Background(), f.Assemble(p), RunLean(bin, t.TempDir(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Errorf("Lean did not take it: %v\n%s", v.Problems, v.Output)
	}
}

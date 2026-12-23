package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/verify"
)

const callsReqSrc = "fn inReq(n Int) Int\n  requires n == 0\n{\n  n\n}\n\n" +
	"fn callsReq(n Int) Int\n  ensures result == n\n{\n  inReq(n)\n}\n\n" +
	"fn guarded(n Int) Int\n  ensures result == 0\n{\n  if n == 0 { inReq(n) } else { 0 }\n}\n"

// With Lean itself: a run that stops on the requires of a function called is
// compared with the model, which stops there too. The theorem of a function
// that breaks it is refused, on the counterexample or, with no z3, by Lean, and
// that of one that guards the call is proved.
func TestProveComparesACallThatBreaksARequires(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withAI(t, func(context.Context, string) (string, error) {
		return "### proof callsReq_ensures_1\nwhisker [callsReq, inReq, inReq.requires]\n\n" +
			"### proof guarded_ensures_1\nwhisker [guarded, inReq, inReq.requires]\n", nil
	})
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	_, errOut, code := proveFile(t, callsReqSrc, "-o", dest, "-tries=1", "-seed=1")
	for _, want := range []string{"callsReq on 20 inputs", "guarded on 20 inputs", "callsReq_ensures_1", "proved: guarded_ensures_1\n"} {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("code %d, no %q in:\n%s", code, want, errOut)
		}
	}
	if strings.Contains(errOut, "proved: callsReq_ensures_1") {
		t.Errorf("proved:\n%s", errOut)
	}
	if _, err := verify.FindSolver(); err == nil && !strings.Contains(errOut, "refused: callsReq_ensures_1 (counterexample)\n") {
		t.Errorf("not refused:\n%s", errOut)
	}
	if written, err := os.ReadFile(dest); err != nil || !sorryOf(string(written), "callsReq_ensures_1") {
		t.Errorf("the file: %v\n%s", err, written)
	}
}

// A theorem that rests on one with no proof is not said to be proved, though
// Lean took its own.
func TestProveDoesNotReportATheoremThatRestsOnAnUnprovedOne(t *testing.T) {
	t.Parallel()
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof post_ensures_1\nbad_tactic\n\n### proof top_ensures_1\nrfl\n", nil
	}, leanRefusingBad)
	_, errOut, code := proveFile(t, "fn post(n Int) Int\n  ensures result > 0\n{\n  n\n}\n\nfn top(n Int) Int\n  ensures result == n\n{\n  post(n)\n}\n", "-tries=1", "-seed=1")
	want := "failed: top_ensures_1 (it rests on post_ensures_1, which is not proved)\n  Lean took its proof, which is kept\n"
	if code != 1 || !strings.Contains(errOut, want) || strings.Contains(errOut, "proved: top_ensures_1") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

// The contracts of the file a test file tests are proved with that file, so a
// theorem of the test file that rests on one says so, in prove and in
// prove -check.
func TestProveSaysWhatATestFileRestsOn(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"f.wsk": "fn post(n Int) Int\n  ensures result > 0\n{\n  n\n}\n\nfn plain(n Int) Int {\n  n\n}\n",
		"f_test.wsk": "fn mid(n Int) Int {\n  post(n)\n}\n\nfn top(n Int) Int\n  ensures result == n\n{\n  mid(n)\n}\n\n" +
			"fn apart(n Int) Int\n  ensures result == n\n{\n  plain(n)\n}\n\nfn propPlain(n Int) {\n  assert(plain(n) == n)\n}\n",
	})
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof top_ensures_1\nrfl\n\n### proof apart_ensures_1\nrfl\n\n### proof propPlain_holds\nrfl\n", nil
	}, leanTaking)
	file, proofs := filepath.Join(dir, "f_test.wsk"), filepath.Join(dir, "f_test.lean")
	want := "note: top_ensures_1 rests on the ensures of post, which this does not prove: whisker prove " + filepath.Join(dir, "f.wsk") + " does\n"
	for _, args := range [][]string{{file, "-o", proofs, "-tries=1"}, {"-check", proofs, file}} {
		var out, errOut strings.Builder
		if code := runProve(envOf(t), args, &out, &errOut); code != 0 {
			t.Fatalf("%v: code %d:\n%s", args, code, errOut.String())
		}
		if !strings.Contains(errOut.String(), want) || strings.Count(errOut.String(), "rests on") != 1 {
			t.Errorf("%v:\n%s", args, errOut.String())
		}
	}
}

// A run that stops while it works out the requires of the function itself is
// on an input its theorems say nothing of: it refuses none of them. One that
// stops in the body does, though the requires could have stopped.
func TestProveRefusesNothingOnAStopInTheFunctionsOwnRequires(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof f_ensures_1\nrfl\n\n### proof d_ensures_1\nrfl\n", nil
	}, leanTaking)
	withSearch(t)
	_, errOut, _ := proveFile(t, "fn g(n Int) Int\n  requires n == 0\n{\n  n\n}\n\n"+
		"fn f(n Int) Int\n  requires g(n) == 0\n  ensures result == n\n{\n  n + 0\n}\n\n"+
		"fn d(n Int) Int\n  requires 10 / n > 0\n  ensures result == n\n{\n  n + 0\n}\n\n"+
		"fn h(n Int) Int\n  requires n / 2 == 0\n  ensures result == n\n{\n  g(n)\n}\n", "-tries=1", "-seed=1")
	for _, not := range []string{"refused: f_ensures_1", "refused: d_ensures_1"} {
		if strings.Contains(errOut, not) {
			t.Errorf("%q in:\n%s", not, errOut)
		}
	}
	if !strings.Contains(errOut, "refused: h_ensures_1 (counterexample)\n") {
		t.Errorf("h is not refused:\n%s", errOut)
	}
}

// check names a theorem whose definition reads requires that changed.
func TestDefChangedSeesTheRequires(t *testing.T) {
	t.Parallel()
	d := leanexport.Def{Name: "inReq", Requires: "inReq.requires"}
	was := map[string]string{"inReq": "a", "inReq.requires": "b"}
	if defChanged(d, was, map[string]string{"inReq": "a", "inReq.requires": "b"}) {
		t.Error("nothing changed")
	}
	if !defChanged(d, was, map[string]string{"inReq": "a", "inReq.requires": "c"}) {
		t.Error("the requires changed")
	}
}

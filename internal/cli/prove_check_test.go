package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// sumToProof is an answer that the Lean of withProvers takes for sumTo.
const sumToProof = "### termination sumTo\ndecreasing_by omega\n### proof sumTo_ensures_1\nsimp\n"

// noAI is an AI that fails the test when it is asked.
func noAI(t *testing.T) leanprove.AI {
	return func(context.Context, string) (string, error) {
		t.Error("the AI was asked")
		return "", nil
	}
}

// writeProofs has prove write the proofs of src to a file, and answers its
// path.
func writeProofs(t *testing.T, src, reply string) string {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	t.Run("prove -o", func(t *testing.T) {
		withProvers(t, func(context.Context, string) (string, error) { return reply, nil }, leanTaking)
		if _, errOut, code := proveFile(t, src, "-o", dest); code != 0 {
			t.Fatalf("code %d:\n%s", code, errOut)
		}
	})
	return dest
}

// editProofs changes the proof file at path, once, and fails the test when
// it has no old.
func editProofs(t *testing.T, path, old, with string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatalf("no %q in:\n%s", old, data)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), old, with, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// statedLines are the statements that Lean is given a second time, ahead of the
// proofs, for it to check the theorems against.
var statedLines = regexp.MustCompile(`(?m)(?:^axiom _whisker_stated_.*\n)+\n`)

// asWritten is what Lean is given without them: the proof file.
func asWritten(given string) string { return statedLines.ReplaceAllString(given, "") }

// [AC1, AC10] With the source as it was, -check takes the proofs of the file
// with no AI: the model is compared with Go first, then Lean checks the file.
func TestProveCheckTakesTheProofsOfAnUnchangedSource(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	var order []string
	var checked string
	withProvers(t, noAI(t), func(ctx context.Context, src, _ string) (leanprove.Run, error) {
		order = append(order, "lean")
		checked = src
		return leanTaking(ctx, src, src)
	})
	setEnv(t).compare = func(model, io.Writer) bool {
		order = append(order, "compare")
		return true
	}
	out, errOut, code := proveFile(t, sumToWhisker, "-check", dest)
	if code != 0 || out != "" {
		t.Fatalf("code %d, stdout %q:\n%s", code, out, errOut)
	}
	if !slices.Equal(order, []string{"compare", "lean"}) {
		t.Errorf("order %v", order)
	}
	written, _ := os.ReadFile(dest)
	if !strings.HasPrefix(asWritten(checked), string(written)) {
		t.Errorf("Lean checked:\n%s\nnot the file:\n%s", checked, written)
	}
	if !strings.Contains(errOut, "proved by "+dest+": sumTo_ensures_1\n") || strings.Contains(errOut, "note:") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// [AC2] A theorem whose statement changed since the file was written has no
// proof in it: -check names it and exits 1, before Lean is run.
func TestProveCheckNamesATheoremWhoseStatementChanged(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	withProvers(t, noAI(t), func(context.Context, string, string) (leanprove.Run, error) {
		t.Error("Lean was run")
		return leanprove.Run{}, nil
	})
	for name, changed := range map[string]string{
		"a clause": strings.Replace(sumToWhisker, "result * 2u == n * (n + 1u)", "result * 2u == n * n + n", 1),
		"a type":   "fn sumTo(n Int) Int\n  requires n >= 0 && n <= 1000000\n  ensures result * 2 == n * (n + 1)\n{\n  if n == 0 { 0 } else { n + sumTo(n - 1) }\n}\n",
	} {
		_, errOut, code := proveFile(t, changed, "-check", dest)
		if code != 1 || !strings.Contains(errOut, "error: "+dest+" has no proof of the current statement of sumTo_ensures_1: the statement changed since the file was written\n") ||
			!strings.Contains(errOut, "whisker prove -o "+dest+" asks the AI for those") {
			t.Errorf("%s: code %d:\n%s", name, code, errOut)
		}
	}
}

// [AC3] A definition that changed is the source's when Lean checks the
// proofs, and a proof Lean refuses then is named with what Lean said.
func TestProveCheckNamesAProofLeanRefusesAfterADefinitionChanged(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	changed := strings.Replace(sumToWhisker, "n + sumTo(n - 1u)", "n + sumTo(n - 1u) + 0u", 1)
	var checked string
	withProvers(t, noAI(t), func(_ context.Context, src, _ string) (leanprove.Run, error) {
		checked = src
		at := slices.Index(strings.Split(src, "\n"), "  simp") + 1
		return leanprove.Run{Output: fmt.Sprintf("Proof1.lean:%d:2: error: simp made no progress\n", at), Axioms: "'Whisker.sumTo' does not depend on any axioms\n", Status: 1}, nil
	})
	_, errOut, code := proveFile(t, changed, "-check", dest)
	if code != 1 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	if !strings.Contains(checked, " + 0") {
		t.Errorf("Lean did not check the definition of the source:\n%s", checked)
	}
	if !strings.Contains(errOut, "error: Lean did not take the proofs of "+dest+":\n") ||
		!strings.Contains(errOut, "  the proof of sumTo_ensures_1: Proof1.lean:") ||
		!strings.Contains(errOut, ":2: error: simp made no progress\n") ||
		!strings.Contains(errOut, "Lean said, of the lines of "+dest+" as prove -o would write it now:\n  Proof1.lean:") ||
		strings.Contains(errOut, "does not depend on any axioms") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// [AC4] Statements and definitions edited in the file, and a command written
// outside its markers, are not what Lean checks: the source's are.
func TestProveCheckIgnoresWhatWasEditedOutsideTheMarkers(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	written, _ := os.ReadFile(dest)
	editProofs(t, dest, "(h1 : n <= 1000000) : ", "(h1 : n <= 1000000) : True ∨ ")
	editProofs(t, dest, "pure (n + __v1)", "pure 0")
	editProofs(t, dest, "namespace Whisker\n", "namespace Whisker\n\naxiom cheat : False\n")
	var checked string
	withProvers(t, noAI(t), func(ctx context.Context, src, _ string) (leanprove.Run, error) {
		checked = src
		return leanTaking(ctx, src, src)
	})
	_, errOut, code := proveFile(t, sumToWhisker, "-check", dest)
	if code != 0 || !strings.HasPrefix(asWritten(checked), string(written)) {
		t.Fatalf("code %d, Lean checked:\n%s\nstderr:\n%s", code, checked, errOut)
	}
	if !strings.Contains(errOut, "note: "+dest+" is not as prove -o would write it now") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// [AC5] A proof the answer rules turn away is turned away by -check as by
// prove, before Lean is run.
func TestProveCheckTurnsAwayWhatTheAnswerRulesTurnAway(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ old, with, want string }{
		{"  simp\n", "  native_decide\n", `the proof of sumTo_ensures_1 uses "native_decide"`},
		{"  simp\n", "  set_option maxRecDepth 100 in simp\n", `the proof of sumTo_ensures_1 uses "set_option"`},
		{"decreasing_by omega\n", "decreasing_by omega\naxiom cheat : False\n", `the termination proof of sumTo uses "axiom"`},
	} {
		dest := writeProofs(t, sumToWhisker, sumToProof)
		editProofs(t, dest, c.old, c.with)
		withProvers(t, noAI(t), func(context.Context, string, string) (leanprove.Run, error) {
			t.Error("Lean was run")
			return leanprove.Run{}, nil
		})
		_, errOut, code := proveFile(t, sumToWhisker, "-check", dest)
		if code != 1 || !strings.Contains(errOut, "error: "+dest+": "+c.want) {
			t.Errorf("%q: code %d:\n%s", c.with, code, errOut)
		}
	}
}

// [AC9] A marker missing, there twice or out of order is named by its line,
// and nothing is run.
func TestProveCheckNamesAMarkerOutOfPlace(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	editProofs(t, dest, "  simp\n  -- whisker: end\n", "  simp\n")
	withProvers(t, noAI(t), func(context.Context, string, string) (leanprove.Run, error) {
		t.Error("Lean was run")
		return leanprove.Run{}, nil
	})
	_, errOut, code := proveFile(t, sumToWhisker, "-check", dest)
	if code != 1 || !strings.Contains(errOut, "error: "+dest+": line ") ||
		!strings.Contains(errOut, ": the proof of sumTo_ensures_1 has no -- whisker: end after it\n") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
	if err := os.WriteFile(dest, []byte("theorem x : True := trivial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = proveFile(t, sumToWhisker, "-check", dest)
	if code != 1 || !strings.Contains(errOut, "has no -- whisker: markers") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

// [AC7] With no Lean, -check says how to install it, as prove does.
func TestProveCheckSaysWhenLeanIsMissing(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	_, errOut, code := proveFile(t, sumToWhisker, "-check", dest, "-lean", filepath.Join(t.TempDir(), "no-lean-here"))
	if code != 1 || !strings.Contains(errOut, "lean is not installed") || !strings.Contains(errOut, "install Lean 4") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

func TestProveCheckTakesNoAIAndWritesNothing(t *testing.T) {
	t.Parallel()
	withProvers(t, nil, nil)
	for _, args := range [][]string{{"-o", "x.lean"}, {"-ai", "llm"}, {"-tries=2"}} {
		_, errOut, code := proveFile(t, sumToWhisker, append([]string{"-check", "p.lean"}, args...)...)
		if code != 1 || !strings.Contains(errOut, "error: -check takes no "+args[0][:strings.IndexAny(args[0]+"=", "=")]) {
			t.Errorf("%v: code %d:\n%s", args, code, errOut)
		}
	}
	if _, errOut, code := proveFile(t, sumToWhisker, "-check", filepath.Join(t.TempDir(), "none.lean")); code != 1 || !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("a file that is not there: code %d:\n%s", code, errOut)
	}
}

// twoWhisker has two functions, each with a theorem.
const twoWhisker = sumToWhisker + `
fn twice(n Int) Int
  requires n >= 0 && n <= 1000
  ensures result == n + n
{
  n * 2
}
`

// [AC6] prove -o on a file where one statement changed asks the AI only for
// that theorem, and keeps the other proofs as they were; with none changed,
// the AI is not asked.
func TestProveKeepsTheProofsOfTheFileOfMinusO(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, twoWhisker, sumToProof+"### proof twice_ensures_1\nomega\n")
	before, _ := os.ReadFile(dest)

	withProvers(t, noAI(t), leanTaking)
	_, errOut, code := proveFile(t, twoWhisker, "-o", dest)
	if code != 0 || !strings.Contains(errOut, "proved: sumTo_ensures_1 (kept from "+dest+")\nproved: twice_ensures_1 (kept from "+dest+")\nnote: every proof was kept from "+dest+"; the AI was not asked\n") {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	if after, _ := os.ReadFile(dest); !bytes.Equal(after, before) {
		t.Errorf("the file changed:\n%s", after)
	}

	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof twice_ensures_1\nsimp [twice]\nomega\n", nil
	}, leanTaking)
	changed := strings.Replace(twoWhisker, "ensures result == n + n", "ensures result == 2 * n", 1)
	_, errOut, code = proveFile(t, changed, "-o", dest)
	if code != 0 || len(prompts) != 1 {
		t.Fatalf("code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
	if !strings.Contains(prompts[0], "- twice_ensures_1\n") || strings.Contains(prompts[0], "- sumTo_ensures_1\n") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if !strings.Contains(errOut, "not kept: the statement of twice_ensures_1 changed since "+dest+" was written\n") ||
		!strings.Contains(errOut, "proved: sumTo_ensures_1 (kept from "+dest+")\nproved: twice_ensures_1\n") {
		t.Errorf("stderr:\n%s", errOut)
	}
	after, _ := os.ReadFile(dest)
	keptPart := func(src string) string {
		start := strings.Index(src, "def sumTo")
		end := strings.Index(src, "def twice")
		proof := strings.Index(src, "theorem sumTo_ensures_1")
		return src[start:end] + src[proof:proof+strings.Index(src[proof:], "-- whisker: end")]
	}
	if keptPart(string(after)) != keptPart(string(before)) || !strings.Contains(string(after), "  simp [twice]\n  omega\n") {
		t.Errorf("the file:\n%s", after)
	}
}

// -check with no file is turned away as the flags are read: it never becomes
// a run that asks the AI.
func TestProveCheckNeedsAFile(t *testing.T) {
	t.Parallel()
	withProvers(t, noAI(t), func(context.Context, string, string) (leanprove.Run, error) {
		t.Error("Lean was run")
		return leanprove.Run{}, nil
	})
	setEnv(t).lean = func(string, string, io.Writer) (leanSetup, error) {
		t.Error("Lean was set up")
		return leanSetup{}, fmt.Errorf("no")
	}
	for _, args := range [][]string{{"-check="}, {"-check", ""}, {"-check=", "-o", "x.lean"}} {
		stdout, errOut, code := proveFile(t, sumToWhisker, args...)
		if code != 1 || stdout != "" || !strings.HasPrefix(errOut, "error: -check needs the proof file to check\n") {
			t.Errorf("%q: code %d:\n%s", args, code, errOut)
		}
	}
}

// The AI command is looked for only when the AI is asked: with every proof
// of the file of -o kept, prove passes with no AI there, and when the AI is
// asked, the error is the one the command gives.
func TestProveLooksForTheAIOnlyWhenItIsAsked(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	withProvers(t, nil, leanTaking)
	missing := fmt.Errorf("the AI command nope was not found: install it, or name another with -ai")
	setEnv(t).ai = func(string, string) (leanprove.AI, error) { return nil, missing }
	_, errOut, code := proveFile(t, sumToWhisker, "-o", dest, "-ai", "nope")
	if code != 0 || !strings.Contains(errOut, "the AI was not asked") {
		t.Errorf("every proof kept: code %d:\n%s", code, errOut)
	}
	changed := strings.Replace(sumToWhisker, "ensures result * 2u == n * (n + 1u)", "ensures result * 2u >= n * (n + 1u)", 1)
	_, errOut, code = proveFile(t, changed, "-o", dest, "-ai", "nope")
	if code != 1 || !strings.Contains(errOut, "\nerror: "+missing.Error()+"\n") {
		t.Errorf("a proof to ask for: code %d:\n%s", code, errOut)
	}
}

// prove -o does not replace a file whose markers are out of place: its
// proofs, which may be someone's work, would be lost.
func TestProveDoesNotReplaceAFileWhoseMarkersAreOutOfPlace(t *testing.T) {
	t.Parallel()
	dest := writeProofs(t, sumToWhisker, sumToProof)
	editProofs(t, dest, "  -- whisker: proof sumTo_ensures_1 ", "  -- whisker: proof sumTo_ensures_1 sha256:0 ")
	broken, _ := os.ReadFile(dest)
	withProvers(t, noAI(t), leanTaking)
	_, errOut, code := proveFile(t, sumToWhisker, "-o", dest)
	if code != 1 || !strings.Contains(errOut, "error: Cannot keep the proofs of "+dest+": line ") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
	if after, _ := os.ReadFile(dest); !bytes.Equal(after, broken) {
		t.Errorf("the file was replaced:\n%s", after)
	}
}

// halfCountdown has a theorem with a termination proof and lemmas, and one
// that divides.
const halfCountdown = "fn countdown(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  if n <= 0 { 0 } else { countdown(n - 1) }\n}\n\n" +
	"fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n"

// [E2E, AC1, AC3, AC6] With Lean itself: the file prove -o writes is checked
// again by -check with no AI; a definition changed so that a proof no longer
// holds is named with what Lean said; and with one statement changed, prove
// -o asks the AI for that theorem alone.
func TestProveCheckWithLean(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withAI(t, func(context.Context, string) (string, error) { return countdownProof + "\n" + halfProof, nil })
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	if _, errOut, code := proveFile(t, halfCountdown, "-o", dest, "-tries=1", "-seed=1"); code != 0 {
		t.Fatalf("prove -o: code %d:\n%s", code, errOut)
	}
	written, _ := os.ReadFile(dest)
	for _, want := range []string{"-- whisker: termination countdown\n", "-- whisker: lemmas\n", "  -- whisker: proof half_ensures_1 sha256:", "  -- whisker: end\n"} {
		if !strings.Contains(string(written), want) {
			t.Errorf("no %q in:\n%s", want, written)
		}
	}

	withAI(t, noAI(t))
	_, errOut, code := proveFile(t, halfCountdown, "-check", dest, "-seed=1")
	if code != 0 || !strings.Contains(errOut, "compared with Go: ") || !strings.Contains(errOut, "proved by "+dest+": countdown_ensures_1, half_ensures_1\n") {
		t.Fatalf("-check: code %d:\n%s", code, errOut)
	}

	// x + 0 can overflow, as far as the model says: the simp of the proof
	// no longer closes the goal.
	changedDef := strings.Replace(halfCountdown, "  x / y\n", "  (x + 0) / y\n", 1)
	_, errOut, code = proveFile(t, changedDef, "-check", dest, "-seed=1")
	if code != 1 || !strings.Contains(errOut, "  the proof of half_ensures_1: ") || !strings.Contains(errOut, ": error: ") {
		t.Errorf("-check after a definition changed: code %d:\n%s", code, errOut)
	}

	var prompts []string
	withAI(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof half_ensures_1\nhave h0 : y ≠ 0 := by omega\nhave h2 : y ≠ -1 := by omega\nsimp [half, h0, h2, pure, Except.pure]\n", nil
	})
	changedStatement := strings.Replace(halfCountdown, "requires y > 0\n", "requires y > 1\n", 1)
	_, errOut, code = proveFile(t, changedStatement, "-o", dest, "-tries=1", "-seed=1")
	if code != 0 || len(prompts) != 1 || !strings.Contains(prompts[0], "- half_ensures_1\n") || strings.Contains(prompts[0], "- countdown_ensures_1\n") {
		t.Fatalf("prove -o after a statement changed: code %d, %d prompts:\n%s", code, len(prompts), errOut)
	}
	withAI(t, noAI(t))
	if _, errOut, code = proveFile(t, changedStatement, "-check", dest, "-seed=1"); code != 0 {
		t.Errorf("-check of the file written again: code %d:\n%s", code, errOut)
	}
}

// The proof file docs/proving-loops.md shows to be written by hand, only the
// marked lines and no hash, is taken by -check.
func TestProveCheckTakesTheHandWrittenFileOfTheDocument(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "proving-loops.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(strings.ReplaceAll(string(doc), "\r\n", "\n"), "\n## A proof file written by hand\n")
	block := func(lang string) string {
		_, rest, found := strings.Cut(section, "\n```"+lang+"\n")
		body, _, closed := strings.Cut(rest, "\n```\n")
		if !found || !closed {
			t.Fatalf("no %s block in the section on a proof file written by hand", lang)
		}
		return body + "\n"
	}
	dest := filepath.Join(t.TempDir(), "double.lean")
	if err := os.WriteFile(dest, []byte(block("lean")), 0o644); err != nil {
		t.Fatal(err)
	}
	withAI(t, noAI(t))
	_, errOut, code := proveFile(t, block("whisker"), "-check", dest, "-seed=1")
	if code != 0 || !strings.Contains(errOut, "proved by "+dest+": double_ensures_1\n") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// leanRefusingBad answers as Lean does when it refuses each line with
// bad_tactic in it, says sorry of each theorem whose proof is sorry, and takes
// the rest.
func leanRefusingBad(ctx context.Context, src string) (leanprove.Run, error) {
	run, err := leanTaking(ctx, src)
	var b strings.Builder
	for i, line := range strings.Split(src, "\n") {
		switch {
		case strings.Contains(line, "bad_tactic"):
			fmt.Fprintf(&b, "P.lean:%d:2: error: unknown identifier 'bad_tactic'\n", i+1)
			run.Status = 1
		case strings.HasPrefix(line, "theorem ") && strings.HasSuffix(line, ":= by sorry"):
			fmt.Fprintf(&b, "P.lean:%d:8: warning: declaration uses 'sorry'\n", i+1)
		}
	}
	run.Output = b.String() + run.Output
	return run, err
}

// sorryOf says whether the proof of theorem in src is sorry.
func sorryOf(src, theorem string) bool {
	for line := range strings.SplitSeq(src, "\n") {
		if strings.HasPrefix(line, "theorem "+theorem+" ") {
			return strings.HasSuffix(line, ":= by sorry")
		}
	}
	return false
}

// twiceRefused proves sumTo_ensures_1 of twoWhisker, and has a proof of
// twice_ensures_1 that Lean refuses.
const twiceRefused = sumToProof + "### proof twice_ensures_1\nexact bad_tactic\n"

// [AC1, AC2, AC3, AC4] With one theorem proved and the other not when the
// tries run out, each is reported on a line of its own, the exit status is 1,
// and the file of -o has the proof Lean took, a sorry for the other, and a
// line at its top that says it is incomplete. -check then exits 1, and prove
// -o asks the AI for the theorem left alone.
func TestProveReportsEachTheoremAndKeepsTheProofsLeanTook(t *testing.T) {
	t.Parallel()
	tries := 0
	withProvers(t, func(context.Context, string) (string, error) {
		tries++
		return twiceRefused, nil
	}, leanRefusingBad)
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	out, errOut, code := proveFile(t, twoWhisker, "-o", dest, "-tries", "2")
	if code != 1 || out != "" || tries != 2 {
		t.Fatalf("code %d after %d tries, stdout %q:\n%s", code, tries, out, errOut)
	}
	want := "proved: sumTo_ensures_1\n" +
		"failed: twice_ensures_1 (after 2 tries)\n" +
		"  P.lean:"
	if !strings.Contains(errOut, want) || !strings.Contains(errOut, ": error: unknown identifier 'bad_tactic'\n") ||
		!strings.Contains(errOut, "error: Lean did not take a proof of twice_ensures_1 after 2 tries; "+dest+" is written with the proofs Lean took and a sorry for each other\n  whisker prove -o "+dest+" asks the AI for those alone\n") ||
		strings.Contains(errOut, "in the last try:") {
		t.Errorf("stderr:\n%s", errOut)
	}
	written, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(written), leanprove.Incomplete([]string{"twice_ensures_1"})+"\n") ||
		!strings.Contains(string(written), "  -- whisker: proof sumTo_ensures_1 sha256:") ||
		!sorryOf(string(written), "twice_ensures_1") {
		t.Errorf("the file:\n%s", written)
	}

	withProvers(t, noAI(t), leanRefusingBad)
	_, errOut, code = proveFile(t, twoWhisker, "-check", dest)
	if code != 1 || !strings.Contains(errOut, "error: "+dest+" has no proof of twice_ensures_1\n") {
		t.Errorf("-check: code %d:\n%s", code, errOut)
	}

	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof twice_ensures_1\nomega\n", nil
	}, leanRefusingBad)
	out, errOut, code = proveFile(t, twoWhisker, "-o", dest)
	if code != 0 || out != "" || len(prompts) != 1 {
		t.Fatalf("prove -o again: code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
	if !strings.Contains(prompts[0], "- twice_ensures_1\n") || strings.Contains(prompts[0], "- sumTo_ensures_1\n") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if !strings.Contains(errOut, "proved: sumTo_ensures_1 (kept from "+dest+")\nproved: twice_ensures_1\n") || strings.Contains(errOut, "error:") {
		t.Errorf("stderr:\n%s", errOut)
	}
	written, _ = os.ReadFile(dest)
	if strings.HasPrefix(string(written), "-- Incomplete") || strings.Contains(string(written), ":= by sorry") {
		t.Errorf("the file:\n%s", written)
	}
}

// [E2E, AC2, AC3, AC4] With Lean itself: the proof of half_ensures_1 is
// refused, so the file of -o has the proof of countdown_ensures_1 and a sorry;
// -check refuses it, and prove -o asks for half_ensures_1 alone, and finishes
// it.
func TestProveKeepsTheProofsLeanTookWithLean(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withAI(t, func(context.Context, string) (string, error) {
		return countdownProof + "\n### proof half_ensures_1\nexact bad_tactic\n", nil
	})
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	_, errOut, code := proveFile(t, halfCountdown, "-o", dest, "-tries=1", "-seed=1")
	if code != 1 || !strings.Contains(errOut, "proved: countdown_ensures_1\nfailed: half_ensures_1 (after 1 try)\n  ") ||
		!strings.Contains(errOut, ": error") || !strings.Contains(errOut, "bad_tactic") {
		t.Fatalf("prove -o: code %d:\n%s", code, errOut)
	}
	written, _ := os.ReadFile(dest)
	if !strings.HasPrefix(string(written), "-- Incomplete: ") || !sorryOf(string(written), "half_ensures_1") ||
		!strings.Contains(string(written), "  -- whisker: proof countdown_ensures_1 sha256:") {
		t.Fatalf("the file:\n%s", written)
	}

	withAI(t, noAI(t))
	if _, errOut, code = proveFile(t, halfCountdown, "-check", dest, "-seed=1"); code != 1 || !strings.Contains(errOut, "has no proof of half_ensures_1\n") {
		t.Errorf("-check: code %d:\n%s", code, errOut)
	}

	var prompts []string
	withAI(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return halfProof, nil
	})
	_, errOut, code = proveFile(t, halfCountdown, "-o", dest, "-tries=1", "-seed=1")
	if code != 0 || len(prompts) != 1 || !strings.Contains(prompts[0], "- half_ensures_1\n") || strings.Contains(prompts[0], "- countdown_ensures_1\n") ||
		!strings.Contains(errOut, "proved: countdown_ensures_1 (kept from "+dest+")\nproved: half_ensures_1\n") {
		t.Fatalf("prove -o again: code %d, %d prompts:\n%s", code, len(prompts), errOut)
	}
	withAI(t, noAI(t))
	if _, errOut, code = proveFile(t, halfCountdown, "-check", dest, "-seed=1"); code != 0 {
		t.Errorf("-check of the file finished: code %d:\n%s", code, errOut)
	}
}

// With no -o, the file with the proofs Lean took goes to standard output, as
// a proved one does.
func TestProveWritesTheIncompleteFileToStandardOutput(t *testing.T) {
	t.Parallel()
	withProvers(t, func(context.Context, string) (string, error) { return twiceRefused, nil }, leanRefusingBad)
	out, errOut, code := proveFile(t, twoWhisker, "-tries", "1")
	if code != 1 || !strings.HasPrefix(out, leanprove.Incomplete([]string{"twice_ensures_1"})+"\n") {
		t.Fatalf("code %d, stdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "error: Lean did not take a proof of twice_ensures_1 after 1 try; the file is written with the proofs Lean took and a sorry for each other\n") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// When Lean takes no proof, each theorem is reported failed, what is wrong
// in no theorem's proof follows, and nothing is written.
func TestProveReportsEachTheoremFailedAndWritesNothing(t *testing.T) {
	t.Parallel()
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof sumTo_ensures_1\nsorry\n", nil
	}, leanRefusingBad)
	dest := filepath.Join(t.TempDir(), "Proofs.lean")
	out, errOut, code := proveFile(t, twoWhisker, "-o", dest, "-tries", "1")
	if code != 1 || out != "" {
		t.Fatalf("code %d, stdout %q:\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "failed: sumTo_ensures_1 (after 1 try)\nfailed: twice_ensures_1 (after 1 try)\nin the last try:\n  ") ||
		!strings.Contains(errOut, `"sorry"`) || !strings.Contains(errOut, "error: Lean did not take the proofs after 1 try; nothing is written\n") ||
		strings.Contains(errOut, "proved:") {
		t.Errorf("stderr:\n%s", errOut)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("a file was written")
	}
}

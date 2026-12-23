package cli

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A Go loop with only a condition is written with no termination proof: the
// comparison with Go evaluates it without one, and the AI is asked for one,
// which Lean then takes as it takes any other.
func TestProveAsksForTheTerminationOfALoopWithOnlyACondition(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn halve(n Int) Int\n  ensures result == result\n{\n  lib.halve(n)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Halve(n int) int {\n\tc := 0\n\tfor n > 0 {\n\t\tn /= 2\n\t\tc++\n\t}\n\treturn c\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "30")
	var prompts []string
	withAI(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### termination lib.Halve.loop1\ntermination_by n.toInt.toNat\ndecreasing_by all_goals whisker [Int64.toInt_div]\n### proof halve_ensures_1\nsimp\n", nil
	})
	var errOut bytes.Buffer
	code := runProve(envOf(t), []string{path, "-seed", "4", "-tries", "1"}, io.Discard, &errOut)
	if !strings.Contains(errOut.String(), "compared with Go: lib.Halve on 30 inputs, halve on 30 inputs (seed 4)\n") || strings.Contains(errOut.String(), "not compared") {
		t.Errorf("not compared:\n%s", errOut.String())
	}
	if len(prompts) != 1 || !strings.Contains(prompts[0], "which may need a termination section: lib.Halve.loop1") {
		t.Fatalf("%d prompts:\n%s", len(prompts), strings.Join(prompts, "\n----\n"))
	}
	if code != 0 {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}

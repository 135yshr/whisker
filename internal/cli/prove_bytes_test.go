package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
)

// taggedProof proves the theorem of tagged over every s : Whisker.Bytes: the
// length of a list with a byte added is one more.
const taggedProof = `### proof tagged_ensures_1
simp only [tagged, List.length_append, List.length_singleton]
omega
`

// [AC6] A string is its bytes, so a theorem proved of every string holds of
// one that is not valid UTF-8, [0xff], which Lean's String could not hold:
// Lean takes the theorem applied to it.
func TestProveTakesATheoremThatHoldsOfBytesThatAreNotUTF8(t *testing.T) {
	t.Parallel()
	withAI(t, func(context.Context, string) (string, error) { return taggedProof, nil })
	src := "fn tagged(s String) String\n  ensures len(result) > len(s)\n{\n  s + \"!\"\n}\n"
	out, errOut, code := proveFile(t, src, "-tries=1")
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	for _, want := range []string{
		"\nimport Whisker\n",
		"def tagged (s : Whisker.Bytes) : Whisker.Bytes := s ++ ([33] : Whisker.Bytes)\n",
		"theorem tagged_ensures_1 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) : ((tagged s).length : Int) > (s.length : Int) := by\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "by sorry") {
		t.Fatalf("a sorry is left:\n%s", out)
	}

	// The proved theorem, applied to [0xff], whose length is below 2^63.
	lean, err := leantest.LookLean()
	if err != nil {
		t.Fatal(err)
	}
	withFF := strings.Replace(out, "\nend Whisker\n",
		"\nexample : ((tagged [0xff]).length : Int) > (([0xff] : Whisker.Bytes).length : Int) := tagged_ensures_1 [0xff] (by decide)\n\nend Whisker\n", 1)
	path := filepath.Join(t.TempDir(), "Tagged.lean")
	if err := os.WriteFile(path, []byte(withFF), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := exec.Command(lean, path).CombinedOutput(); err != nil || strings.Contains(string(res), "error") {
		t.Errorf("lean does not take the theorem of [0xff]: %v\n%s\n%s", err, res, withFF)
	}
}

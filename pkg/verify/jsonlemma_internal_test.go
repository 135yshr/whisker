package verify

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A lemma whose proof fails is left out of the obligations, and so is one
// whose proof rests on it.
func TestAJSONLemmaNotProvedIsLeftOut(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	held, notHeld := "(assert false)\n(check-sat)\n", "(check-sat)\n"
	v := &Verification{jsonSide: []jsonSideProof{
		{key: "a.head", script: held},
		{key: "a.read", script: notHeld},
		{key: "b.head", deps: []string{"a.head"}, script: held},
		{key: "b.read", deps: []string{"a.head", "a.read"}, script: held},
	}}
	failed, err := v.jsonFailed(context.Background(), z3, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 2 || !failed["a.read"] || !failed["b.read"] {
		t.Fatalf("failed %v, want a.read and b.read", failed)
	}
	line := func(key string) string {
		return jsonLine(jsonLemmaParts{"(x Int)", "(= x x)", "x"}, key)
	}
	script := strings.Join([]string{"(declare-const y Int)", line("a.head"), line("a.read"), line("b.head"), line("b.read"), "(check-sat)", ""}, "\n")
	got := dropJSONLemmas(script, failed)
	for _, k := range []string{"a.head", "b.head"} {
		if !strings.Contains(got, line(k)+"\n") {
			t.Errorf("%s left out:\n%s", k, got)
		}
	}
	for _, k := range []string{"a.read", "b.read"} {
		if strings.Contains(got, jsonKeyMark+k+" ;") {
			t.Errorf("%s kept:\n%s", k, got)
		}
	}
	if !strings.HasSuffix(line("a.head"), lemmaMark) {
		t.Errorf("a lemma's line does not end with the mark of a lemma: %s", line("a.head"))
	}
}

// An entry of a library that holds more than one command is not split, so a
// side script keeps it whole and every function it defines.
func TestAnEntryOfSeveralCommandsIsKeptWhole(t *testing.T) {
	t.Parallel()
	two := "(define-fun-rec s_a ((x Int)) Int (s_a x))\n(define-fun s_b ((x Int)) Int (s_a x))"
	if got := splitDefs(two); got != nil {
		t.Errorf("split into %v", got)
	}
	group := "(define-funs-rec ((f ((x Int)) Int) (g ((x Int)) Int)) ((g x) (f x)))"
	if got := splitDefs(group); len(got) != 2 {
		t.Errorf("a define-funs-rec split into %v", got)
	}
}

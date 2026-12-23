package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/codegen"
)

// trialSource has a function whose contract can be tried, one that cannot
// (one of its parameters is a function), one with no ensures, and a function named as a
// test, which a trial does not run.
const trialSource = `type Point struct {
  x Int
  y Int
}

fn next(x Int) Int
  ensures result > x
{
  x + 1
}

fn norm(p Point, scale fn(Int) Int) Int
  ensures result >= 0
{
  p.x * p.x
}

fn half(x Int) Int
  requires x >= 0
{
  x / 2
}

fn testNext() {
  assert(next(1) == 2)
}
`

func generateTrial(t *testing.T, src string, targets ...string) (code string, notTried map[string]string) {
	t.Helper()
	prog, ti := check(t, src, "f.wsk")
	g := codegen.New()
	g.SetTypeInfo(ti)
	code, notTried, err := g.GenerateTrial(prog, targets)
	if err != nil {
		t.Fatal(err)
	}
	return code, notTried
}

// The program a trial builds tries each target that can be tried, and does
// nothing else: no test is run and no report is printed.
func TestGenerateTrialTriesOnlyItsTargets(t *testing.T) {
	t.Parallel()
	code, _ := generateTrial(t, trialSource, "next", "norm", "half")
	if !strings.Contains(code, `rt_testing.TryContract("next", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {`) {
		t.Errorf("next is not tried:\n%s", code)
	}
	for _, not := range []string{`TryContract("norm"`, `TryContract("half"`, `"testNext"`, "rt_testing.Report()", "rt_testing.Run("} {
		if strings.Contains(code, not) {
			t.Errorf("has %s:\n%s", not, code)
		}
	}
}

// A target that cannot be tried is answered with why, in words verify shows.
func TestGenerateTrialSaysWhyATargetIsNotTried(t *testing.T) {
	t.Parallel()
	_, notTried := generateTrial(t, trialSource+"\nfn seven() Int\n  ensures result == 7\n{\n  7\n}\n", "next", "norm", "half", "seven")
	if _, ok := notTried["next"]; ok || len(notTried) != 3 {
		t.Fatalf("not tried: %v", notTried)
	}
	for name, want := range map[string]string{
		"norm":  "parameter scale has a type (fn(Int) Int) that cannot be generated",
		"half":  "it has no ensures",
		"seven": "it takes no parameters",
	} {
		if !strings.Contains(notTried[name], want) {
			t.Errorf("%s: %q, want %q in it", name, notTried[name], want)
		}
	}
}

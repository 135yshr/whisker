package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A branch whose value is not needed is still read: a division in it can
// stop the function, and a builtin call in it is refused.
func TestABranchWithoutAReturnIsStillRead(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(b Bool, d Int) Int {\n  if b {\n    y := 1 / d\n  }\n  1\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "if d == 0 then .error .divByZero") {
		t.Errorf("the division in the branch can stop the function:\n%s", r.Source)
	}
	r = export(t, "fn g(b Bool, n Int) Int {\n  if b {\n    t := toString(n)\n  }\n  1\n}\n", leanexport.Options{})
	if !strings.Contains(skipped(r)["g"], "builtin") {
		t.Errorf("the builtin call in the branch should be refused: %v\n%s", r.Skipped, r.Source)
	}
}

// A subject built from literals alone carries its type, or Lean reads it as a Nat.
func TestALiteralSubjectCarriesItsType(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Bool {\n  match 1 - 2 {\n    0 => true,\n    _ => false\n  }\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "match (1 : Int) - 2 with") {
		t.Errorf("got:\n%s", r.Source)
	}
}

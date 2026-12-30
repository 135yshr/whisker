package leanexport_test

import (
	"strings"
	"testing"
)

// true and false inside a pattern are the Bool, as in a run. The rest of a list
// is a name even when it is called true, and Lean must not read it as the Bool.
func TestABoolInsideAPatternIsTheValue(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(b Bool) Int {\n  match Some(b) {\n    Some(false) => 1\n    _ => 2\n  }\n}\n"+
		"fn g(xs List[Bool]) Int {\n  match xs {\n    [_, ..true] => len(true)\n    _ => 0\n  }\n}\n", withTheorems)
	if !strings.Contains(r.Source, "| Option.some false => 1") {
		t.Errorf("Some(false) is not the Bool:\n%s\nskipped %v", r.Source, r.Skipped)
	}
	if !strings.Contains(r.Source, "| _ :: true' => (true'.length") {
		t.Errorf("the rest called true is not a variable:\n%s\nskipped %v", r.Source, r.Skipped)
	}
}

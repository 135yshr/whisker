package leanexport_test

import (
	"strings"
	"testing"
)

// A literal or a range pattern of the other kind of integer matches nothing in a
// run, where Lean would read the number in the type of what is matched and
// match it, so the function is not written.
func TestAPatternOfTheOtherKindOfIntegerIsNotWritten(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"Int on a UInt":      "fn f(n UInt) Int {\n  match n {\n    1 => 1,\n    _ => 0\n  }\n}\n",
		"negative on a UInt": "fn f(n UInt) Int {\n  match n {\n    -1 => 1,\n    _ => 0\n  }\n}\n",
		"a range on a UInt":  "fn f(n UInt) Int {\n  match n {\n    1..3 => 1,\n    _ => 0\n  }\n}\n",
		"UInt on an Int":     "fn f(n Int) Int {\n  match n {\n    1u => 1,\n    _ => 0\n  }\n}\n",
		"a UInt range":       "fn f(n Int) Int {\n  match n {\n    1u..3u => 1,\n    _ => 0\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := export(t, src, withTheorems)
			why := skippedFor(r, "f")
			if len(r.Exported) != 0 || !strings.Contains(why, "never matches") {
				t.Errorf("exported %v, skipped %v\n%s", r.Exported, why, r.Source)
			}
		})
	}
}

package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/whisker"
)

// An assertion counts wherever the property reaches it, and all of what it says
// is compared, however long.
func TestGuardReadsAnAssertionInAnyPlace(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ old, from, to string }{
		"the subject of a match": {"fn propOne(x Int) {\n  match assert(x > 0) {\n    _ => ()\n  }\n}\n", "assert(x > 0)", "()"},
		"the guard of an arm":    {"fn propOne(x Int) {\n  match x {\n    n if assert(n > 0) == () => ()\n    _ => ()\n  }\n}\n", "assert(n > 0)", "()"},
		"a condition":            {"fn propOne(x Int) {\n  if assert(x > 0) == () {\n    x\n  }\n}\n", "assert(x > 0)", "()"},
		"a tuple taken apart":    {"fn propOne(x Int) {\n  (a, b) := (assert(x > 0), x)\n}\n", "assert(x > 0)", "()"},
		"a long argument":        {"fn propOne(x Int) {\n  assert(x > 0" + strings.Repeat(" && true", 300) + ")\n}\n", "x > 0", "x >= 0"},
	} {
		oldProg, errs := whisker.Parse(tc.old, "f.wsk")
		newProg, more := whisker.Parse(strings.Replace(tc.old, tc.from, tc.to, 1), "f.wsk")
		if len(errs)+len(more) > 0 {
			t.Error(name, errs, more)
			continue
		}
		lines, _ := guardCompareWith("f.wsk", oldProg, newProg, nil)
		if !strings.Contains(strings.Join(lines, "\n"), "assertion removed or changed: ") {
			t.Errorf("%s: %q", name, lines)
		}
	}
}

// A property removed, or an assertion of one removed or changed, is a
// loosening, as for a function with a contract.
func TestGuardReportsALoosenedProperty(t *testing.T) {
	t.Parallel()
	const old = `fn propOne(x Int) {
  y := x
  if x > 0 {
    assert(y > 0, "positive")
  }
  match x {
    0 => assertEq(y, 0)
    _ => assert(y != 0)
  }
}
`
	for name, tc := range map[string]struct {
		now  string
		want []string
		note string
	}{
		"moved, with another message": {now: "\n\n" + strings.Replace(old, `"positive"`, `"still"`, 1)},
		"removed":                     {now: "", want: []string{"propOne: removed, it was a property"}},
		"renamed": {now: strings.Replace(old, "propOne", "propTwo", 1),
			note: "propOne: renamed to propTwo"},
		"an assertion changed": {now: strings.Replace(old, "assert(y > 0,", "assert(y >= 0,", 1),
			want: []string{`assertion removed or changed: assert(y > 0, "positive")`}},
		"a narrower condition": {now: strings.Replace(old, "if x > 0 {", "if x > 10 {", 1),
			want: []string{"assertion removed or changed: assert(y > 0"}},
		"another binding": {now: strings.Replace(old, "y := x", "y := 1", 1),
			want: []string{"assert(y > 0", "assertEq(y, 0)", "assert(y != 0)"}},
		"an arm before": {now: strings.Replace(old, "    0 => assertEq(y, 0)\n", "    1 => ()\n    0 => assertEq(y, 0)\n", 1),
			want: []string{"assertEq(y, 0)", "assert(y != 0)"}},
		"other parameters": {now: strings.Replace(old, "x Int", "x UInt", 1),
			want: []string{"parameters of the property changed"}},
		"an assertion more": {now: strings.Replace(old, "  y := x\n", "  y := x\n  assert(x == y)\n", 1)},
	} {
		oldProg, errs := whisker.Parse(old, "f.wsk")
		newProg, more := whisker.Parse(tc.now, "f.wsk")
		if len(errs)+len(more) > 0 {
			t.Fatal(name, errs, more)
		}
		lines, notes := guardCompareWith("f.wsk", oldProg, newProg, nil)
		all := strings.Join(lines, "\n")
		if len(tc.want) == 0 && len(lines) > 0 {
			t.Errorf("%s: %s", name, all)
		}
		for _, want := range tc.want {
			if !strings.Contains(all, want) {
				t.Errorf("%s: missing %q in %q", name, want, all)
			}
		}
		if tc.note != "" && !strings.Contains(strings.Join(notes, "\n"), tc.note) {
			t.Errorf("%s: notes %q", name, notes)
		}
	}
}

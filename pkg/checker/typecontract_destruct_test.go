package checker_test

import (
	"strings"
	"testing"
)

// Each name of a destructured binding is followed into its own component: a
// clause that reads a number bound beside a function does not reach the
// function.
func TestADestructuredNumberReachesNoFunction(t *testing.T) {
	for name, src := range map[string]string{
		"beside a lambda": `(limit, mk) := (10, fn(x Int) { R(x) })
type R struct { x Int }
  requires x < limit
`,
		"nested": `((limit, mk), flag) := ((10, fn(x Int) { R(x) }), true)
type R struct { x Int }
  requires x < limit
  requires flag
`,
		"from a function": `fn both() (Int, fn(Int) Int) { (10, fn(x Int) { R(x).x }) }
(limit, mk) := both()
type R struct { x Int }
  requires x < limit
`,
	} {
		t.Run(name, func(t *testing.T) {
			if errs := typeClauseErrors(t, src); len(errs) > 0 {
				t.Errorf("errors = %q, want none", errs)
			}
		})
	}
}

// What a clause does call is still followed.
func TestADestructuredFunctionThatAClauseCallsIsACycle(t *testing.T) {
	for name, src := range map[string]string{
		"beside a number": `(limit, mk) := (10, fn(x Int) { R(x) })
type R struct { x Int }
  requires mk(x).x < limit
`,
		"nested": `((limit, mk), flag) := ((10, fn(x Int) { R(x) }), true)
type R struct { x Int }
  requires mk(x).x > 0
`,
	} {
		t.Run(name, func(t *testing.T) {
			errs := typeClauseErrors(t, src)
			if !strings.Contains(strings.Join(errs, "\n"), "a requires clause of R makes a value of R through mk:") {
				t.Errorf("errors = %q", errs)
			}
		})
	}
}

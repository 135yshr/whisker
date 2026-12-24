package verify_test

import "testing"

// nilLoopInputGo holds Go loops whose slice is made in the function that
// loops, called on an input the solver does not know.
const nilLoopInputGo = `import "encoding/json"

func text(xs []int) string {
	b, _ := json.Marshal(xs)
	return string(b)
}

func Emptied(xs []int) string {
	ys := []int{1}
	for len(ys) > 0 {
		ys = ys[1:]
	}
	return text(ys)
}

func None(xs []int) string {
	ys := []int{}
	for _, x := range xs {
		if x != x {
			ys = append(ys, x)
		}
	}
	return text(ys)
}
`

// A slice that starts not nil is known not to be nil after the loop, whatever
// the input is, with no invariant written.
func TestASliceMadeBesideItsLoopIsNotNilOnAnyInput(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ fn, ensures string }{
		{"emptied", `result != "null"`},
		{"none", `result != "null"`},
	} {
		t.Run(c.fn, func(t *testing.T) {
			t.Parallel()
			wantProved(t, goRun(t, nilLoopInputGo, "fn f(xs List[Int]) String\n  ensures "+c.ensures+"\n{\n  lib."+c.fn+"(xs)\n}\n", "f"))
		})
	}
}

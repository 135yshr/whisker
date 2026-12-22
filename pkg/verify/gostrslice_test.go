package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// strSliceGo holds Go functions that loop over a slice of strings, or of
// structs that hold one, and read the strings.
const strSliceGo = `type Tag struct {
	Name string
	N    int
}

func Empty(xs []string) bool {
	for _, s := range xs {
		if len(s) == 0 {
			return true
		}
	}
	return false
}

func Has(xs []string, want string) bool {
	for i := 0; i < len(xs); i++ {
		if xs[i] == want {
			return true
		}
	}
	return false
}

func FirstNonEmpty(xs []string) string {
	for _, s := range xs {
		if s != "" {
			return s
		}
	}
	return ""
}

func TotalLen(xs []string) int {
	n := 0
	for _, s := range xs {
		n += len(s)
	}
	return n
}

// At reads the first three, whatever the length: past the end it panics.
func At(xs []string, want int) int {
	for i := 0; i < 3; i++ {
		if len(xs[i]) == want {
			return i
		}
	}
	return -1
}

// Guarded loops only when n is small: with a large n the loop is not reached,
// and its bound is not one the input's slice holds.
func Guarded(xs []string, n int) int {
	if n < 10 {
		for i := 0; i < n; i++ {
			if len(xs[i]) == 0 {
				return i
			}
		}
	}
	return -1
}

func Named(ts []Tag, name string) int {
	for _, t := range ts {
		if t.Name == name {
			return t.N
		}
	}
	return -1
}
`

// The model of a loop over a slice of strings agrees with Go on generated
// inputs, which the solver once left unknown (the model of it could not be
// evaluated).
func TestTheModelOfALoopOverStringsAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Empty", "lib.Has", "lib.Named", "lib.FirstNonEmpty", "lib.TotalLen", "lib.At", "lib.Guarded"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + strSliceGo}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// A proof that goes through a loop over a slice of strings is made. A wrong one
// is not proved: the solver cannot build the counterexample, with the loop said
// by quantifiers over strings, so it is unknown, which is the safe direction.
func TestAProofThroughALoopOverStringsIsDecided(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, strSliceGo, "fn f(xs List[String]) Bool\n  requires len(xs) == 0\n  ensures result == false\n{\n  lib.empty(xs)\n}\n", "f"))
	wantProved(t, goRun(t, strSliceGo, "fn f(xs List[String]) Bool\n  requires len(xs) == 1\n  ensures result == (len(xs[0]) == 0)\n{\n  lib.empty(xs)\n}\n", "f"))
	wantNotProved(t, goRun(t, strSliceGo, "fn f(xs List[String]) Bool\n  requires len(xs) == 1\n  ensures result == false\n{\n  lib.empty(xs)\n}\n", "f"), "ensures result == false")
	wantProved(t, goRun(t, strSliceGo, "fn f(xs List[String]) Bool\n  requires len(xs) == 1\n  ensures result == (xs[0] == \"a\")\n{\n  lib.has(xs, \"a\")\n}\n", "f"))
	wantNotProved(t, goRun(t, strSliceGo, "fn f(xs List[String]) Bool\n  requires len(xs) == 1\n  ensures result == (xs[0] != \"a\")\n{\n  lib.has(xs, \"a\")\n}\n", "f"), "ensures result == (xs[0] != \"a\")")
}

// wantNotProved wants a report that is not Proved, for the contract violates:
// unknown, or a counterexample.
func wantNotProved(t *testing.T, rep verify.Report, violates string) {
	t.Helper()
	if rep.Status == verify.Proved || rep.Violates != violates {
		t.Fatalf("got %s (%s), breaks %q, want %q not proved", rep.Status, rep.Detail, rep.Violates, violates)
	}
}

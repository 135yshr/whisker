package verify_test

import (
	"fmt"
	gotypes "go/types"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
)

// LoopScope is what the compiler's Go packages answer of a loop, for the
// types the tests use.
func (g readGo) LoopScope(path, name, at string) (map[string]types.Type, error) {
	f, rej := g.r.Read(path, name)
	if rej != nil {
		return nil, rej
	}
	w := f.WhileAt(at)
	if w == nil {
		return nil, fmt.Errorf("no loop with only a condition or none (for cond { ... } or for { ... }) of %s starts at %s", f.Qualified, at)
	}
	scope := map[string]types.Type{}
	for _, v := range w.Visible {
		scope[v.Go] = whiskerOfGo(v.Var.Type())
	}
	return scope, nil
}

func whiskerOfGo(t gotypes.Type) types.Type {
	switch t := t.Underlying().(type) {
	case *gotypes.Basic:
		switch {
		case t.Info()&gotypes.IsBoolean != 0:
			return types.BoolType{}
		case t.Info()&gotypes.IsString != 0:
			return types.StringType{}
		case t.Info()&gotypes.IsUnsigned != 0:
			return types.UIntType{}
		}
	case *gotypes.Slice:
		return types.ListType{Elem: whiskerOfGo(t.Elem())}
	}
	return types.IntType{}
}

// invariantGo holds Go loops with only a condition that an invariant is
// written of: the loops are at lib/lib.go:5, 15 and 23.
const invariantGo = `func CountPos(xs []int) int {
	c, i := 0, 0
	for i < len(xs) {
		if xs[i] > 0 {
			c++
		}
		i++
	}
	return c
}

func Down(n int) int {
	for n > 10 {
		n -= 3
	}
	return n
}

func Walk(xs []int) int {
	i := 0
	for i != len(xs) {
		i++
	}
	return xs[i-1]
}
`

const countPosInv = "invariant lib.countPos at \"lib/lib.go:5\"\n  c >= 0 && c <= i && i >= 0 && i <= len(xs)\n\n"

// With an invariant, what holds after a loop over an input the solver does not
// know is proved from the invariant and the loop's exit, which it cannot
// prove by running the loop through; so is what the body asks.
func TestAnInvariantProvesWhatHoldsAfterTheLoop(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, invariantGo, countPosInv+"fn f(xs List[Int]) Int\n  ensures result >= 0 && result <= len(xs)\n{\n  lib.countPos(xs)\n}\n", "f"))
	wantProved(t, goRun(t, invariantGo, "invariant lib.down at \"lib/lib.go:15\"\n  n > 7\n\nfn f(n Int) Int\n  requires n > 7\n  ensures result > 7 && result <= 10\n{\n  lib.down(n)\n}\n", "f"))
}

// An invariant that does not hold before the loop is broken, with a
// counterexample; one that an iteration does not keep leaves the proof
// unknown, naming it.
func TestAnInvariantThatDoesNotHoldIsNotTrusted(t *testing.T) {
	t.Parallel()
	r := goRun(t, invariantGo, "invariant lib.countPos at \"lib/lib.go:5\"\n  c > 0 && i >= 0 && i <= len(xs)\n\nfn f(xs List[Int]) Int\n  ensures true\n{\n  lib.countPos(xs)\n}\n", "f")
	if r.Status != verify.Counterexample || !strings.Contains(r.Violates, "the invariant of the loop of lib.CountPos at lib/lib.go:5 (c > 0 && i >= 0 && i <= len(xs)) holds before it") {
		t.Errorf("got %+v", r)
	}
	r = goRun(t, invariantGo, "invariant lib.countPos at \"lib/lib.go:5\"\n  c == 0 && i >= 0\n\nfn f(xs List[Int]) Int\n  ensures result == 0\n{\n  lib.countPos(xs)\n}\n", "f")
	if r.Status != verify.Unknown || !strings.Contains(r.Violates, "(c == 0 && i >= 0) is kept by an iteration") || !strings.Contains(r.Detail, "it is not kept") {
		t.Errorf("got %+v", r)
	}
}

// The invariant is what the loop is asked to end under, and what holds after
// it with its exit: Walk ends, as i <= len(xs) holds, and leaves i == len(xs),
// so its index is in range where xs is not empty; where it is, the
// counterexample is a run.
func TestAnInvariantSettlesWhatTheBodyAsks(t *testing.T) {
	t.Parallel()
	wantCounterexample(t, goRun(t, invariantGo, "invariant lib.walk at \"lib/lib.go:23\"\n  i >= 0 && i <= len(xs)\n\nfn f(xs List[Int]) Int\n  ensures true\n{\n  lib.walk(xs)\n}\n", "f"), "", "the index at lib/lib.go:26 is in range (in lib.Walk)")
	wantProved(t, goRun(t, invariantGo, "invariant lib.walk at \"lib/lib.go:23\"\n  i >= 0 && i <= len(xs)\n\nfn f(xs List[Int]) Int\n  requires len(xs) > 0\n  ensures true\n{\n  lib.walk(xs)\n}\n", "f"))
}

// What the invariant does not settle after the loop is asked of the run as it
// is: the counterexample is an input the loop runs on.
func TestACounterexampleAfterALoopWithAnInvariantIsARun(t *testing.T) {
	t.Parallel()
	r := goRun(t, invariantGo, countPosInv+"fn f(xs List[Int]) Int\n  requires len(xs) < 3\n  ensures result == 0\n{\n  lib.countPos(xs)\n}\n", "f")
	wantCounterexample(t, r, "", "ensures result == 0")
	if len(r.Args) != 1 || !strings.HasPrefix(r.Args[0], "[") || r.Args[0] == "[]" {
		t.Errorf("xs = %q, not a list with a positive element", r.Args)
	}
}

// A variable whose address a pointer that is written through was given holds
// what is written, so that is what an invariant reads under its name, and not
// what it held when the address was taken.
func TestAnInvariantReadsWhatAPointerWrote(t *testing.T) {
	t.Parallel()
	const goSrc = `func Inv(n int) int {
	v := n
	p := &v
	i := 0
	for *p > 0 {
		*p = *p / 2
		i = 5
	}
	return i
}
`
	const src = "invariant lib.inv at \"lib/lib.go:7\"\n  %s\n\nfn f(n Int) Int\n  requires n >= 0\n  ensures result == 0 || result == 5\n{\n  lib.inv(n)\n}\n"
	r := goRun(t, goSrc, fmt.Sprintf(src, "v == n && (i == 0 || i == 5)"), "f")
	if r.Status != verify.Unknown || !strings.Contains(r.Violates, "is kept by an iteration") {
		t.Errorf("v == n, which is false after an iteration: got %+v", r)
	}
	wantProved(t, goRun(t, goSrc, fmt.Sprintf(src, "v >= 0 && v <= n && (i == 0 || i == 5)"), "f"))
}

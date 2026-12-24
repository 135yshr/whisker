package checker_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

// loopGo is fakeGo that knows, as well, what is in scope at one loop of
// lib.Sum: the one at lib/lib.go:5.
type loopGo struct{ fakeGo }

func (g loopGo) LoopScope(path, name, at string) (map[string]types.Type, error) {
	if path != "example.com/m/lib" || name != "Sum" || at != "lib/lib.go:5" {
		return nil, fmt.Errorf("no loop with only a condition or none (for cond { ... } or for { ... }) of lib.Sum starts at %s", at)
	}
	return map[string]types.Type{"xs": types.ListType{Elem: types.IntType{}}, "s": types.IntType{}, "i": types.IntType{}}, nil
}

var sumGo = loopGo{fakeGo{
	"example.com/m/lib.sum": goFn("example.com/m/lib", "Sum", types.GoFunc{Params: []types.GoParam{{Type: types.ListType{Elem: types.IntType{}}, Go: "[]int"}}, Results: []types.Type{types.IntType{}}}),
}}

const libImport = "import go \"example.com/m/lib\"\n\n"

func TestAnInvariantIsCheckedAgainstTheVariablesInScopeAtTheLoop(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, libImport+"invariant lib.sum at \"lib/lib.go:5\"\n  s >= 0 && i <= len(xs)\n", sumGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
	if len(info.GoInvariants) != 1 {
		t.Fatalf("invariants %v", info.GoInvariants)
	}
	for _, gi := range info.GoInvariants {
		if gi.Member.Name != "Sum" || gi.Scope["s"] == nil {
			t.Errorf("got %+v", gi)
		}
	}
}

func TestAnInvariantThatIsWrongIsAnError(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, want string }{
		{"invariant lib.sum at \"lib/lib.go:6\"\n  s >= 0\n", `invariant lib.sum at "lib/lib.go:6": no loop with only a condition or none (for cond { ... } or for { ... }) of lib.Sum starts at lib/lib.go:6`},
		{"invariant lib.sum at \"lib/lib.go:5\"\n  s + i\n", `an invariant must be a bool, got Int in invariant lib.sum at "lib/lib.go:5"`},
		{"invariant lib.sum at \"lib/lib.go:5\"\n  n >= 0\n", "n"},
		{"invariant lib.max at \"lib/lib.go:5\"\n  s >= 0\n", "max"},
		{"invariant fmt.sum at \"lib/lib.go:5\"\n  s >= 0\n", `invariant fmt.sum at "lib/lib.go:5": fmt is not a Go package imported with import go`},
		{"invariant lib.sum at \"lib/lib.go:5\"\n  s >= 0\n\ninvariant lib.sum at \"lib/lib.go:5\"\n  i >= 0\n", `invariant lib.sum at "lib/lib.go:5": the loop already has an invariant, at t.wsk:3:1; write both in one, joined with &&`},
	} {
		_, errs := goCheck(t, libImport+c.src, sumGo)
		if got := messages(errs); !strings.Contains(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.src, got, c.want)
		}
	}
}

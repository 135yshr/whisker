package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// ptrGo holds Go functions over pointers that may be nil: made with &T{...}
// and new(T), compared with nil, and read through, with and without a check.
const ptrGo = `type Item struct {
	N    int
	Name string
}

type Box struct {
	I     *Item
	Count *int
	On    *bool
}

func Get(p *Item) int {
	if p == nil {
		return -1
	}
	return p.N
}

func Must(p *Item) int {
	return p.N
}

func Make(n int) *Item {
	if n < 0 {
		return nil
	}
	return &Item{N: n, Name: "item"}
}

func New() *Item {
	return new(Item)
}

func Bad(n int) int {
	var p *Item
	if n > 5 {
		p = &Item{N: n}
	}
	return p.N
}

func Count(b Box) int {
	if b.Count == nil {
		return 0
	}
	return *b.Count
}

func Both(b Box) bool {
	return b.On != nil && *b.On && b.I != nil
}

func Zero() Box {
	var b Box
	return b
}

func Fill(n int) Box {
	return Box{I: &Item{N: n}, On: new(bool)}
}

func (p *Item) Twice() int {
	return p.N * 2
}

func (i Item) Plus(n int) int {
	return i.N + n
}

func UseMethods(i Item) int {
	return i.Twice() + i.Plus(1)
}

func Through(p *Item) int {
	if p == nil {
		return 0
	}
	return p.Twice() + p.Plus(1)
}

func IntP(p *int) int {
	if p == nil {
		return 0
	}
	return *p + 1
}

func GetMade(n int) int {
	return Get(Make(n))
}

func MustMade(n int) int {
	return Must(Make(n))
}

func ThroughMade(n int) int {
	return Through(Make(n))
}

func CountZero() int {
	return Count(Zero())
}

func BothFilled(n int) bool {
	return Both(Fill(n))
}

func NewN() int {
	return Get(New())
}

func FilledN(n int) int {
	return Fill(n).I.N
}

func Firsts(ps []*Item) int {
	n := 0
	for _, p := range ps {
		if p != nil {
			n += p.N
		}
	}
	return n
}

func Holes(n int) int {
	ps := make([]*Item, 3)
	ps[1] = &Item{N: n}
	a := [2]*Item{nil, ps[1]}
	return Get(ps[0]) + Get(a[1])
}

func StrP(p *string) string {
	if nil == p {
		return "none"
	}
	return *p + "!"
}
`

// A pointer a Go function makes, or nil, is read as Go reads it.
func TestPointersMayBeNil(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.getMade(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n < 0 && n > -1000\n  ensures result == -1\n{\n  lib.getMade(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == 3 * n + 1\n{\n  lib.throughMade(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n > 5 && n < 1000\n  ensures result == n\n{\n  lib.bad(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f() Int\n  ensures result == 0\n{\n  lib.newN()\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f() Int\n  ensures result == 0\n{\n  lib.countZero()\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Bool\n  ensures result == false\n{\n  lib.bothFilled(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  ensures result == n\n{\n  lib.filledN(n)\n}\n", "f"))
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n > -1000 && n < 1000\n  ensures result == n - 1\n{\n  lib.holes(n)\n}\n", "f"))
}

// Go panics on a nil pointer it reads through: that it is not nil is an
// obligation.
func TestANilPointerIsAnObligation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ call, in string }{{"lib.bad(n)", "lib.Bad"}, {"lib.mustMade(n)", "lib.Must"}} {
		rep := goRun(t, ptrGo, "fn f(n Int) Int\n  ensures true\n{\n  "+c.call+"\n}\n", "f")
		if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the pointer at lib/lib.go:") || !strings.HasSuffix(rep.Violates, "is not nil (in "+c.in+")") {
			t.Fatalf("%s: got %s (%s), breaks %q", c.call, rep.Status, rep.Detail, rep.Violates)
		}
	}
	wantProved(t, goRun(t, ptrGo, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.mustMade(n)\n}\n", "f"))
}

// The model of each function over pointers agrees with Go, nil pointers
// included.
func TestTheModelOfPointersAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Get", "lib.Must", "lib.Make", "lib.New", "lib.Bad", "lib.Count", "lib.Both", "lib.Zero", "lib.Fill", "lib.UseMethods", "lib.Through", "lib.IntP", "lib.StrP", "lib.FilledN", "lib.Firsts", "lib.Holes"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + ptrGo}, names...)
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

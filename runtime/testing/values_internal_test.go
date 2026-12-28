package rttesting

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// Not parallel, and the ones that set named put it back: it is the whole
// process's.
func withNamed(t *testing.T, text string) {
	t.Helper()
	had := named
	named = readNamed(text)
	t.Cleanup(func() { named = had })
}

// The values of a run are among what is generated, in a range too, and without
// them the generators draw what they always did.
func TestValuesOfTheRunAreGenerated(t *testing.T) {
	sc := intScale
	ranged, ok := sc.narrowGen(IntGen(), span{0, 1 << 40})
	if !ok {
		t.Fatal("no generator")
	}
	draw := func(g Gen, has func(rt.Value) bool) bool {
		r := rand.New(rand.NewPCG(1, 2))
		for range 5000 {
			if has(g.Generate(r, edgeSkip)) {
				return true
			}
		}
		return false
	}
	isInt := func(v rt.Value) bool { return v.(*rt.Int).Val == 987654321 }
	isText := func(v rt.Value) bool { return strings.Contains(v.(*rt.String).Val, "rc-legacy") }
	if draw(ranged, isInt) || draw(IntGen(), isInt) || draw(StringGen(), isText) {
		t.Error("drawn without the values")
	}
	withNamed(t, `{"strings":["rc-legacy"],"ints":[987654321]}`)
	if !draw(ranged, isInt) || !draw(IntGen(), isInt) || !draw(StringGen(), isText) {
		t.Error("not drawn with the values")
	}
	if readNamed("") != nil || readNamed("{") != nil {
		t.Error("no values, or a text that is none, are values")
	}
}

type goPoint struct {
	X, Y  int8
	Name  string
	Tags  []string
	Inner struct{ On bool }
}

// A struct of a Go package is generated as a program reads it, holds the Go
// struct, and shrinks to values of the same type.
func TestGoStructGen(t *testing.T) {
	g := Gen{}
	if !goRecord(&g, reflect.TypeFor[goPoint]()) {
		t.Fatal("no generator")
	}
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		v := g.Generate(r, i)
		if _, ok := v.(*rt.Map).Origin().(goPoint); !ok {
			t.Fatalf("not from a goPoint: %v", v)
		}
		for _, c := range g.Shrink(v) {
			if _, ok := c.(*rt.Map).Origin().(goPoint); !ok {
				t.Fatalf("shrunk to something else: %v", c)
			}
		}
	}
	// Shrinking ends, and keeps what the failure needs.
	v := rt.FromGo(goPoint{X: 9, Y: 7, Name: "abc", Tags: []string{"q", "w"}})
	for next := true; next; {
		next = false
		for _, c := range g.Shrink(v) {
			if c.(*rt.Map).Origin().(goPoint).Y > 3 {
				v, next = c, true
				break
			}
		}
	}
	if got := v.(*rt.Map).Origin().(goPoint); !reflect.DeepEqual(got, goPoint{Y: 4}) {
		t.Errorf("shrunk to %+v", got)
	}
	if goRecord(&Gen{}, reflect.TypeFor[struct{ x int }]()) || goRecord(&Gen{}, reflect.TypeFor[struct{ P *int }]()) || goRecord(&Gen{}, reflect.TypeFor[int]()) {
		t.Error("a type that cannot be made has a generator")
	}
}

// Two values of one type are often the same where it matters: like keeps the
// type and takes from the other.
func TestLike(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	a, b := rt.FromGo(goPoint{X: 1, Y: 1, Name: "a"}), rt.FromGo(goPoint{X: 2, Y: 2, Name: "b"})
	part := false
	for range 50 {
		got := like(r, a, b).(*rt.Map).Origin().(goPoint)
		part = part || got.X == 1 && got.Y == 1 && got.Name == "b"
	}
	if !part {
		t.Error("never the same in part")
	}
	if one := rt.NewInt(1); like(r, one, rt.NewInt(2)) != rt.Value(one) {
		t.Error("a number is like another when it is it")
	}
}

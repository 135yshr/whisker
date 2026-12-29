package leanexport_test

import (
	"testing"
)

// phasedGo holds Go functions that call methods of types that are no structs,
// and convert what writes through a pointer gives.
const phasedGo = `import "strings"

type Tag string

func (t Tag) Parts() []string { return strings.Split(string(t), ".") }

func (t Tag) Twice() Tag { return t + t }

func (t Tag) String() string { return string(t) }

type Count int

func (c Count) Next() Count { return c + 1 }

type Pair [2]int

func (p Pair) Clear() int {
	p[0] = 0
	return p[0] + p[1]
}

func Twiced(s string) string { return Tag(s).Twice().String() }

func Counted(a int) int {
	c := Count(a)
	n := c.Next()
	return int(c)*10 + int(n)
}

func Cleared(a int) int {
	p := Pair{a, 2}
	n := p.Clear()
	return p[0]*100 + n
}

func next(n *int) int {
	*n += 100
	return *n * 3
}

func Narrow(a int) int {
	x := int8(next(&a))
	return int(x)*1000 + a
}
`

func TestMethodsOfGoTypesThatAreNoStructsEvaluateAsInGo(t *testing.T) {
	t.Parallel()
	r := exportGo(t, phasedGo,
		"fn twiced(s String) String { lib.twiced(s) }\n\nfn counted(a Int) Int { lib.counted(a) }\n\n"+
			"fn cleared(a Int) Int { lib.cleared(a) }\n\nfn narrow(a Int) Int { lib.narrow(a) }\n")
	wants(t, r, "def lib.Twiced ", "def lib.Counted ", "def lib.Cleared ", "def lib.Narrow ")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Twiced [97]", "[97, 97]"},
		[2]string{"lib.Counted 4", "45"},
		[2]string{"lib.Cleared 5", "502"},
		[2]string{"lib.Narrow 0", "44100"},
	)
}

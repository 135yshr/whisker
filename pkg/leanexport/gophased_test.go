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

// pointedGo holds functions with a local pointer to one of their variables.
const pointedGo = `
func Later(a, b int) int {
	x, y := a, b
	p := &x
	if a > b {
		p = &y
	}
	x += 10
	y += 20
	return *p*100 + x
}

func Maybe(a int) int {
	var p *int
	x := a
	if a > 0 {
		p = &x
	}
	x++
	return *p
}

func Looped(s string) int {
	x, y := 0, 0
	p := &x
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == 'y' {
			p = &y
		}
		x++
		y += 2
		n += *p
	}
	return n
}
`

func TestALocalGoPointerEvaluatesAsInGo(t *testing.T) {
	t.Parallel()
	r := exportGo(t, pointedGo,
		"fn later(a Int, b Int) Int { lib.later(a, b) }\n\nfn maybe(a Int) Int { lib.maybe(a) }\n\n"+
			"fn looped(s String) Int { lib.looped(s) }\n")
	wants(t, r, "def lib.Later ", "def lib.Maybe ", "def lib.Looped ")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Later 3 0", "Except.ok 2013"},
		[2]string{"lib.Later 1 5", "Except.ok 1111"},
		[2]string{"lib.Maybe 3", "Except.ok 4"},
		[2]string{"lib.Maybe 0", "Except.error (Whisker.Defect.nil)"},
		[2]string{"lib.Looped [97, 121, 97]", "Except.ok 11"},
	)
}

// chosenGo holds functions that call a function held by a variable.
const chosenGo = `
func twice(n int) int { return n * 2 }

func next(n int) int { return n + 1 }

func quo(n int) int { return 60 / n }

func Chosen(a, b int) int {
	f := twice
	if a > 1 {
		f = next
	}
	n := f(b)
	return n*10 + a
}

func Zero(a, b int) int {
	f := next
	if a > 0 {
		f = quo
	}
	return f(b)
}

func Changing(a int) int {
	a %= 20
	f := twice
	s := 1
	for i := range a {
		s = f(s)
		if i%2 == 1 {
			f = next
		}
	}
	return s
}
`

func TestAGoVariableThatHoldsAFunctionEvaluatesAsInGo(t *testing.T) {
	t.Parallel()
	r := exportGo(t, chosenGo,
		"fn chosen(a Int, b Int) Int { lib.chosen(a, b) }\n\nfn zero(a Int, b Int) Int { lib.zero(a, b) }\n\n"+
			"fn changing(a Int) Int { lib.changing(a) }\n")
	wants(t, r, "def lib.Chosen ", "def lib.Zero ", "def lib.Changing ")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Chosen 0 4", "80"},
		[2]string{"lib.Chosen 2 4", "52"},
		[2]string{"lib.Zero 1 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"lib.Changing 3", "5"},
	)
}

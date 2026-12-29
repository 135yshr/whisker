package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// convertedGo hands what it holds to what writes through it, and converts
// what that gives.
const convertedGo = `import "strings"

type Tag string

func cut(s *string, sep string) (after string) {
	parts := strings.SplitN(*s, sep, 2)
	if len(parts) == 2 {
		*s = parts[0]
		after = parts[1]
	}
	return after
}

func Parts(s string) string {
	meta := cut(&s, "+")
	pre := Tag(cut(&s, "-"))
	return s + "|" + string(pre) + "|" + meta
}

func next(n *int) int {
	*n += 100
	return *n * 3
}

func Narrow(a int) int {
	x := int8(next(&a))
	var y = uint8((next(&a)))
	return int(x)*1000000 + int(y)*1000 + a
}

func Returned(a int) (int8, bool) {
	return int8(next(&a)), true
}
`

// theModelAgreesWithGo compares each of the functions names of src, and of
// those they call, with its model on generated inputs.
func theModelAgreesWithGo(t *testing.T, src string, names ...string) {
	t.Helper()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + src}, names...)
	seen := map[string]bool{}
	for _, f := range funcs {
		if seen[f.Qualified] {
			continue
		}
		seen[f.Qualified] = true
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// provedAndNot is a contract of call that holds, and one that does not.
type provedAndNot struct{ params, call, typ, requires, holds, broken string }

// isProvedAndNot checks of each of cases that the contract of what calls src
// that holds is proved, and that the other one has a counterexample.
func isProvedAndNot(t *testing.T, src string, cases map[string]provedAndNot) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			wantProved(t, goRun(t, src, strings.Replace(s, "%", c.holds, 1), "f"))
			if r := goRun(t, src, strings.Replace(s, "%", c.broken, 1), "f"); r.Status != verify.Counterexample {
				t.Errorf("%s: %s (%s)", c.broken, r.Status, r.Detail)
			}
		})
	}
}

func TestAConvertedCallThatWritesThroughAPointer(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, convertedGo, "lib.Parts", "lib.Narrow", "lib.Returned")
	isProvedAndNot(t, convertedGo, map[string]provedAndNot{
		"named":  {"", `lib.parts("1.2.3-rc+b")`, "String", "true", `result == "1.2.3|rc|b"`, `result == "1.2.3|b|rc"`},
		"narrow": {"", `lib.narrow(0)`, "Int", "true", "result == 44088200", "result == 300600200"},
	})
}

// offsetsGo ranges over strings naming the byte offset of each rune.
const offsetsGo = `func Offsets(s string) int {
	h := 0
	for i, r := range s {
		h = (h*31 + i*7 + int(r)) % 100003
	}
	return h
}

func Fixed() int { return Offsets("a\xffé\uFFFD\xef\xbf\U0001F600\xed\xa0\x80z") }

func Around(s string) int { return Offsets("\xef" + s + "\uFFFD" + s + "\x80") }

func Last(s string) (int, int) {
	last, n := -1, 0
	for i := range s {
		if i > 6 {
			break
		}
		if i%2 == 1 {
			continue
		}
		i += 100
		last = i
		n++
	}
	return last, n
}

func Marks(s string) string {
	out := ""
	for i, r := range s {
		if r == 0xFFFD {
			out += "?"
			continue
		}
		out += s[i : i+1]
	}
	return out
}

func First(s string) int {
	for i, r := range s {
		if r == 'x' {
			return i
		}
	}
	return -1
}
`

func TestARangeOverAStringThatNamesTheOffset(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, offsetsGo, "lib.Offsets", "lib.Fixed", "lib.Around", "lib.Last", "lib.Marks")
	isProvedAndNot(t, offsetsGo, map[string]provedAndNot{
		"ascii":   {"", `lib.offsets("ab")`, "Int", "true", "result == 3112", "result == 3111"},
		"invalid": {"", `lib.marks("a�b")`, "String", "true", `result == "a?b"`, `result == "a??b"`},
		"empty":   {"s String", "lib.offsets(s)", "Int", `s == ""`, "result == 0", "result == 1"},
	})
}

// A loop that carries the offset and returns is not proved: the contract is
// left to be tried.
func TestAReturnInARangeThatNamesTheOffsetIsNotProved(t *testing.T) {
	t.Parallel()
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + offsetsGo}, "amd64", "fn f() Int\n  ensures result == 1\n{\n  lib.first(\"ax\")\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "also returns or panics, which is not supported yet") {
		t.Errorf("got %v", err)
	}
}

// methodsGo has methods, with value receivers, of types that are no structs.
const methodsGo = `import "strings"

type Tag string

func (t Tag) Parts() []string { return strings.Split(string(t), ".") }

func (t Tag) Twice() Tag { return t + t }

type Count int

func (c Count) Next() Count { return c + 1 }

type Pair [2]int

func (p Pair) Clear() int {
	p[0] = 0
	return p[0] + p[1]
}

func Parts(s string) int {
	t := Tag(s)
	return len(t.Twice().Parts())*100 + len(t)
}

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
`

func TestAMethodOfATypeThatIsNoStruct(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, methodsGo, "lib.Parts", "lib.Counted", "lib.Cleared")
	isProvedAndNot(t, methodsGo, map[string]provedAndNot{
		"a string": {"", `lib.parts("a.b")`, "Int", "true", "result == 303", "result == 203"},
		"a number": {"a Int", "lib.counted(a)", "Int", "a >= 0 && a < 100", "result == a * 11 + 1", "result == a * 11"},
		"an array": {"", `lib.cleared(5)`, "Int", "true", "result == 502", "result == 2"},
	})
}

// localPtrGo holds functions with a local pointer to one of their variables.
const localPtrGo = `import "strconv"

type T struct {
	N int
	S string
}

func (t *T) add() { t.N++ }

func Limits(a, b string) (int64, bool) {
	var (
		soft int64
		hard = &soft
		temp int64
		err  error
	)
	switch {
	case b != "":
		temp, err = strconv.ParseInt(b, 10, 64)
		if err != nil {
			return 0, false
		}
		hard = &temp
		fallthrough
	default:
		soft, err = strconv.ParseInt(a, 10, 64)
		if err != nil {
			return 0, false
		}
	}
	if *hard != -1 && soft > *hard {
		return 0, false
	}
	return soft*1000 + *hard, true
}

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

func Guarded(a int) bool {
	var p *int
	x := a
	if a > 3 {
		p = &x
	}
	return p != nil && *p > 5
}

func Field(a int) int {
	v := T{N: a}
	p := &v
	before := *p
	v.add()
	return p.N*100 + before.N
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

func Bound(a int) int {
	n := a
	p := &n
	s := 0
	for i := 0; i < *p && i < 100; i++ {
		s += i + 1
		n--
	}
	return s*100 + *p
}

func Counted() int {
	n := 6
	p := &n
	s := 0
	for i := 0; i < *p; i++ {
		s += i + 1
		n--
	}
	return s*100 + *p
}
`

func TestALocalPointerToAVariable(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, localPtrGo, "lib.Limits", "lib.Later", "lib.Maybe", "lib.Guarded", "lib.Field", "lib.Looped", "lib.Counted")
	isProvedAndNot(t, localPtrGo, map[string]provedAndNot{
		"a number":  {"a Int", "lib.later(a, 0)", "Int", "a > 0 && a < 9", "result == 2000 + a + 10", "result == a * 100 + a + 10"},
		"not nil":   {"a Int", "lib.maybe(a)", "Int", "a > 0 && a < 9", "result == a + 1", "result == a"},
		"guarded":   {"a Int", "lib.guarded(a)", "Bool", "a >= 0 && a < 4", "result == false", "result == true"},
		"a field":   {"a Int", "lib.field(a)", "Int", "a >= 0 && a < 9", "result == (a + 1) * 100 + a", "result == a * 101"},
		"a default": {"", `lib.limits("5", "")`, "(Int, Bool)", "true", "result == (5005, true)", "result == (5000, true)"},
	})
}

// A nil pointer read is a panic, which nothing is proved past.
func TestANilLocalPointerReadIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, localPtrGo, "fn f(a Int) Int\n  requires a > -5 && a < 5\n  ensures result > 0\n{\n  lib.maybe(a)\n}\n", "f")
	if r.Status != verify.Counterexample {
		t.Errorf("%s (%s)", r.Status, r.Detail)
	}
}

// funcVarGo holds functions that call a function held by a variable.
const funcVarGo = `import "unicode"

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

func Cased(s string, up bool) string {
	adjust := unicode.ToLower
	if up {
		adjust = unicode.ToUpper
	}
	out := []rune{}
	for _, c := range s {
		out = append(out, adjust(c))
	}
	return string(out)
}

func Changing(a int) int {
	a %= 20
	f := twice
	s := 1
	for i := 0; i < a; i++ {
		s = f(s)
		if i%2 == 1 {
			f = next
		}
	}
	return s
}
`

func TestAGoVariableThatHoldsAFunctionIsModeledAsGoRunsIt(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, funcVarGo, "lib.Chosen", "lib.Zero", "lib.Cased", "lib.Changing")
	isProvedAndNot(t, funcVarGo, map[string]provedAndNot{
		"the first":  {"b Int", "lib.chosen(0, b)", "Int", "b > 0 && b < 9", "result == b * 20", "result == b * 10 + 10"},
		"the second": {"b Int", "lib.chosen(2, b)", "Int", "b > 0 && b < 9", "result == b * 10 + 12", "result == b * 20 + 2"},
		"changing":   {"", "lib.changing(3)", "Int", "true", "result == 5", "result == 8"},
		"runes":      {"", `lib.cased("a", true)`, "String", "true", `result == "A"`, `result == "a"`},
	})
}

// What the chosen function panics on is not proved past.
func TestAPanicOfAChosenGoFunctionIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, funcVarGo, "fn f(b Int) Int\n  requires b > -5 && b < 5\n  ensures result > -100\n{\n  lib.zero(1, b)\n}\n", "f")
	if r.Status != verify.Counterexample {
		t.Errorf("%s (%s)", r.Status, r.Detail)
	}
}

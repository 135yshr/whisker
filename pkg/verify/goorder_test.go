package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// Go calls the functions of an expression before it evaluates the other
// operands (see goorder.go), so a panic in a call is raised before one in an
// operand to its left. Each function here has two ways to panic, one in a
// call written last and one in an operand written first, and DiffGo runs the
// real Go and the model on inputs that reach both. Cut, Or, Short, Map, Mixed,
// Key and Entry agree on the order before goorder.go too: they guard what did
// not change (a || reached after its left, the entries of a map one at a time,
// a call among calls).
const orderGo = `type pair struct{ a, b int }

type named struct{ name string }

func B(n int) int { return 1 << (n - 1) }

func add(a, b int) int { return a + b }

func Sum(n int) int { return 1/n + B(n) }

func Diff(n int) int { return 1/n - B(n) }

func Unary(n int) int { return -(1 / n) + B(n) }

func Slice(n int) int {
	xs := []int{1 / n, B(n)}
	return xs[0]
}

func Array(n int) int {
	a := [2]int{1 / n, B(n)}
	return a[0]
}

func Struct(n int) int {
	p := pair{a: 1 / n, b: B(n)}
	return p.a
}

func Written(n int) int {
	xs := []int{1}
	p := pair{b: 1 / n, a: xs[5]}
	return p.a
}

func Args(n int) int { return add(1/n, B(n)) }

func Nested(n int) int {
	xs := []int{1}
	return add(xs[5], B(1/n))
}

func Return(n int) (int, int) { return 1 / n, B(n) }

func Assign(n int) int {
	a, b := 1/n, B(n)
	return a + b
}

func Len(n int) int {
	xs := []int{1}
	return 1/n + len(xs[2:])
}

func Cut(n int) int {
	xs := []int{1}
	return xs[n] + len(xs[2:])
}

func Make(n, k int) int { return 1/n + len(make([]int, k)) }

func Index(n int) int {
	xs := []int{1}
	return xs[n+5] + B(n)
}

func Left(n int) bool {
	xs := []int{1}
	return (1/n > 0) == (n == 0 && xs[5] > 0)
}

func Right(n int) bool {
	xs := []int{1}
	return (xs[5] > 0) == (B(n) > 0 || n == 0)
}

func Or(n int) bool { return 1/n > 0 || B(n) > 0 }

func Short(n int) bool { return n > 0 && B(n) > 0 }

func Map(n int) int {
	m := map[string]int{"a": 1 / n, "b": B(n)}
	return m["a"]
}

func Write(n int) int {
	xs := make([]int, 2)
	xs[1/n] = B(n)
	return xs[0]
}

func Append(n int) int {
	xs := make([]int, 0)
	xs = append(xs, 1/n, B(n))
	return len(xs)
}

func Operand(n int) int {
	xs := []int{1}
	return 1/n + map[string]int{"a": xs[5]}["a"]
}

func Mixed(n int) int { return add(1/n, 2) + B(n) }

func Cond(n int) int {
	if 1/n+B(n) > 0 {
		return 1
	}
	return 0
}

func Key(p *named, n int) int {
	m := map[string]int{}
	m[p.name] = 1 / n
	return len(m)
}

func KeyFirst(n int, p *named) int {
	m := map[string]int{}
	m[p.name] = 1 / n
	return len(m)
}

func Entry(p *named, n int) int {
	m := map[string]int{p.name: 1 / n}
	return len(m)
}

func EntryFirst(n int, p *named) int {
	m := map[string]int{p.name: 1 / n}
	return len(m)
}
`

var orderFuncs = []string{
	"Sum", "Diff", "Unary", "Slice", "Array", "Struct", "Written", "Args", "Nested", "Return", "Assign",
	"Len", "Cut", "Make", "Index", "Left", "Right", "Or", "Short", "Map", "Write", "Append", "Operand", "Mixed", "Cond", "Key", "KeyFirst", "Entry", "EntryFirst",
}

func TestTheModelEvaluatesCallsBeforeTheOtherOperandsAsGoDoes(t *testing.T) {
	t.Parallel()
	names := make([]string, len(orderFuncs))
	for i, n := range orderFuncs {
		names[i] = "lib." + n
	}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + orderGo}, names...)
	for _, f := range funcs {
		if !strings.HasPrefix(f.Name, strings.ToUpper(f.Name[:1])) || f.Name == "B" {
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatal(err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// The panic a proof names is the one Go raises first: the call written last,
// not the division written first.
func TestTheCounterexampleNamesThePanicGoRaisesFirst(t *testing.T) {
	t.Parallel()
	lib := "func B(n int) int { return 1 << (n - 1) }\n\nfunc Sum(n int) int { return 1/n + B(n) }\n\nfunc Lit(n int) int {\n\txs := []int{1 / n, B(n)}\n\treturn xs[0]\n}\n"
	for _, name := range []string{"sum", "lit"} {
		rep := goRun(t, lib, "fn f(n Int) Int\n  ensures true\n{\n  lib."+name+"(n)\n}\n", "f")
		wantCounterexample(t, rep, "", "the shift count at lib/lib.go:3 is not negative (in lib.B)")
	}
}

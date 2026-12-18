package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// Go calls the functions of an expression, an assignment or a return first,
// in order, and evaluates its other operands after them; the model does the
// same, so where an operand and a call to its right both panic, the model
// names the panic Go raises.
func TestCallsAreEvaluatedBeforeTheOtherOperandsAsInGo(t *testing.T) {
	lib := `package lib

func B(n int) int { return 1 << (n - 1) }

func Sum(n int) int { return 1/n + B(n) }

func List(n int) []int { return []int{1 / n, B(n)} }

func Pair(n int) (int, int) { return 1 / n, B(n) }

func Assign(n int) int {
	a, b := 1/n, B(n)
	return a + b
}

func Cond(n int) bool {
	if 1/n > B(n) {
		return true
	}
	return false
}

func Inside(n int) int { return 1/n + B(B(n)-n) }

// The right side of && runs only where the left side lets it: its call
// is not made before the left side's division.
func Short(n int) bool { return 1/n > 0 && B(n) > 0 }

// gc evaluates && and || where they are, among the calls: the whole of the
// left side, and the right side where it runs, before any call after them.
func AndLeft(xs []int, i int, c bool) bool { return (xs[i] > 0 && c) == (B(i) > 0) }

func AndRight(xs []int, i int, c bool) bool { return (xs[i] > 0) == (c && B(i) > 0) }

// The right side, where it runs, is ordered as any expression is.
func AndInside(n int) bool { return n < 5 && (1/n+B(n) > 0) }

func OrInside(n int) bool { return n > 5 || (1/n+B(n) > 0) }

// make is ordered with the calls, before an operand that is not one.
func MakeFirst(n int) []int { return []int{len(make([]int, n)), B(n)} }

func MakeBefore(n int) []int { return []int{1 / (n + 1), len(make([]int, n))} }

// An && whose only call is a make is ordered with the calls too, and still
// only runs its right side where the left side lets it.
func MakeInAnd(n int) (int, bool) { return 1 / (n + 1), n < 0 && len(make([]int, n)) > 0 }

// A map literal is evaluated key, value, key, value.
func MapLit(xs []string, n int) int {
	m := map[string]int{xs[n]: B(n)}
	return len(m)
}

func MapPairs(n int) int {
	m := map[string]int{"x": n, K(n): B(n)}
	return len(m) + 1/n
}

func K(n int) string { return "ab"[:n+3] }

// A struct literal is evaluated in the order it is written, not in the
// order of the fields.
type P struct{ A, B int }

func Q(n int) int { return 10 / n }

func Struct(n int) int {
	p := P{B: B(n), A: Q(n)}
	return p.A + p.B
}

// The start of a loop is evaluated before its bound.
func Loop(n int) int {
	s := 0
	for i := 1 / n; i < B(n)&7; i++ {
		s += i
	}
	return s
}
`
	names := []string{"lib.Sum", "lib.List", "lib.Pair", "lib.Assign", "lib.Cond", "lib.Inside", "lib.Short", "lib.Loop", "lib.AndLeft", "lib.AndRight", "lib.MapLit", "lib.MapPairs", "lib.Struct", "lib.AndInside", "lib.OrInside", "lib.MakeFirst", "lib.MakeBefore", "lib.MakeInAnd"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": lib}, names...)
	for _, f := range funcs {
		if f.Qualified == "lib.B" || f.Qualified == "lib.K" || f.Qualified == "lib.Q" {
			continue
		}
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
			if err != nil {
				t.Fatal(err)
			}
			if m != nil {
				t.Error(m)
			}
		})
	}
}

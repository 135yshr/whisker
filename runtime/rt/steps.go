package rt

import (
	"sync/atomic"

	"github.com/135yshr/whisker/runtime/steps"
)

// Step counts a step of a program verify or prove built (see package steps):
// its generated code calls it as each function starts, and on each turn of a
// loop.
func Step() { steps.Step() }

// ExitAfterSteps ends the program once it has made n steps from here on.
func ExitAfterSteps(n int64) { steps.ExitAfter(n) }

// Sized is v, once the steps of reading or copying it are counted: a builtin
// or an operator that is given a large value, or answers one, takes as long as
// the value is large, and is one step of the program's own else. Generated code
// that counts steps calls it on both. The shares are what a step's time does.
func Sized(v Value) Value {
	switch v := v.(type) {
	case *String:
		SizedText(v.Val)
	case *List:
		steps.Take(int64(len(v.Items) / 32))
	case *Map:
		steps.Take(int64(len(v.Items) / 8))
	}
	return v
}

// SizedText is Sized of a string held as Go's.
func SizedText(s string) string {
	steps.Take(int64(len(s) / 256))
	return s
}

// parts is how many eighths of a step walked has yet to count.
var parts atomic.Int64

// walked counts an eighth of a step, and more for a long string, for v, a value
// that == came to inside another: how many there are the length of the outermost
// does not say.
func walked(v Value) {
	if !steps.Counting() {
		return
	}
	n := int64(1)
	if s, ok := v.(*String); ok {
		n += int64(len(s.Val) / 32)
	}
	if all := parts.Add(n); all >= 8 {
		parts.Store(all % 8)
		steps.Take(all / 8)
	}
}

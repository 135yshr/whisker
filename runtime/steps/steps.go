// Package steps counts what a program that verify or prove builds does, so
// that a run which does not end is stopped at the same point on every machine,
// however fast it is and whatever else it runs. A clock would stop it earlier
// on a busy one, and the answer would change with it.
//
// A step is a call of a function of the program, or a turn of a loop, in the
// program and in the Go of its module. Only the programs verify and prove
// build count them.
package steps

import (
	"fmt"
	"math"
	"os"
	"sync/atomic"
)

// SpentMark is what a program given its steps by ExitAfter writes to standard
// error when it has made them.
const SpentMark = "whisker-steps-spent"

// SpentStatus is the status it ends with.
const SpentStatus = 4

// Out is what Step panics with once the steps are made. A program may recover
// it, so whether they were is asked with Spent.
type Out struct{}

func (Out) Error() string { return "the run made all of its steps" }

const (
	off = iota
	panics
	exits
)

var (
	mode atomic.Int32
	left atomic.Int64
)

// Give allows n steps from here on. The one after them panics with Out, and so
// does each after that.
func Give(n int64) {
	left.Store(n)
	mode.Store(panics)
}

// ExitAfter is Give for a program that has one run to make: the step after
// them writes SpentMark and ends the program, which nothing recovers.
func ExitAfter(n int64) {
	left.Store(n)
	mode.Store(exits)
}

// Counting says that steps are counted. What a program does on several
// goroutines at once is done in order then, so that it makes the same steps
// each time.
func Counting() bool { return mode.Load() != off }

// Spent says that more steps were asked for than were given.
func Spent() bool { return Counting() && left.Load() < 0 }

// Left is how many of the steps given are left.
func Left() int64 { return max(left.Load(), 0) }

// Step counts one step.
func Step() { Take(1) }

// Take counts n steps, of work that is done in one go.
func Take(n int64) {
	m := mode.Load()
	if m == off || left.Add(-min(n, math.MaxInt32)) >= 0 {
		return
	}
	if m == exits {
		fmt.Fprintln(os.Stderr, SpentMark)
		os.Exit(SpentStatus)
	}
	panic(Out{})
}

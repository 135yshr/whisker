package rttesting

import (
	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
)

// What a run that verify or prove makes of a program may do, in steps (see
// package steps): a run past it is one that is not waited for. They are far more
// than a function takes on an input worth trying, and take a few seconds at most.
const (
	// RunSteps is for the run of one call, on the input a proof failed on.
	RunSteps = 100_000_000
	// TrialSteps is for the trial of one function, on all its inputs, and
	// TrialInputSteps for one of them.
	TrialSteps      = 100_000_000
	TrialInputSteps = 1_000_000
	// CallSteps is for a call on one input that prove holds the Lean model
	// to. Lean evaluates the same input more slowly.
	CallSteps = 1_000_000
)

// budget is the steps a trial has left, nil for one that counts none.
type budget struct{ left int64 }

// spent says that none are left.
func (b *budget) spent() bool { return b != nil && b.left <= 0 }

// call is callProp within the steps of one input. slow says that it made them
// all: whatever it came to, a failure it recovered from included, is not told.
func (b *budget) call(fn func(args ...rt.Value) rt.Value, args []rt.Value) (f *Failure, slow bool) {
	if b == nil {
		return callProp(fn, args), false
	}
	given := min(b.left, TrialInputSteps)
	steps.Give(given)
	f = callProp(fn, args)
	slow = steps.Spent()
	b.left -= given - steps.Left()
	if slow {
		return nil, true
	}
	return f, false
}

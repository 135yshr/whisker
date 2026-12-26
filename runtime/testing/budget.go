package rttesting

import (
	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
)

// What a run that verify or prove makes of a program may do, in steps (see
// package steps): a run past it is one that is not waited for. They are far more
// than a function takes on an input worth trying. A step of a checked function
// takes up to half a microsecond, most where it calls itself a million deep, and
// work that grows with a value counts by its size (see rt.Sized), so
// a run takes some 20 seconds at most: a machine many times slower, or busier, is
// still far from verify.RunTime, which would change the answer.
const (
	// RunSteps is for the run of one call, on the input a proof failed on. One
	// that calls itself for ever is to run out of stack first, which confirms
	// it: Go lets a stack grow to 512 MB, 33 million of its smallest frames.
	RunSteps = 50_000_000
	// TrialSteps is for the trial of one function, on all its inputs,
	// TrialInputSteps for a call on one of them, and TrialMakeSteps for making
	// one: the clauses of a type can call functions, on many values before one
	// meets them.
	TrialSteps      = 20_000_000
	TrialInputSteps = 1_000_000
	TrialMakeSteps  = 5_000_000
	// CallSteps is for a call on one input that prove holds the Lean model
	// to. Lean evaluates the same input more slowly.
	CallSteps = 1_000_000
)

// budget is the steps a trial has left, nil for one that counts none.
type budget struct{ left, given int64 }

// spent says that none are left, now that some of those given were made.
func (b *budget) spent() bool { return b != nil && b.unmade() <= 0 }

// unmade is what is left once the steps made of those given are taken off.
func (b *budget) unmade() int64 {
	if b.given == 0 {
		return b.left
	}
	return b.left - (b.given - steps.Left())
}

// give allows at most n steps from here on, and takes what was made of those
// given before off what is left.
func (b *budget) give(n int64) {
	b.left = b.unmade()
	b.given = min(b.left, n)
	steps.Give(b.given)
}

// make is drawInput within the steps that making an input has. slow says that
// it made them all.
func (b *budget) make(draw func() []rt.Value) (args []rt.Value, unmet string, broken *Failure, slow bool) {
	if b == nil {
		args, unmet, broken = drawInput(draw)
		return args, unmet, broken, false
	}
	b.give(TrialMakeSteps)
	args, unmet, broken = drawInput(draw)
	return args, unmet, broken, steps.Spent()
}

// call is callProp within the steps of one input. slow says that it made them
// all: whatever it came to, a failure it recovered from included, is not told.
// The steps of making an input are given again after it, since shrinking makes
// the next one from the last.
func (b *budget) call(fn func(args ...rt.Value) rt.Value, args []rt.Value) (f *Failure, slow bool) {
	if b == nil {
		return callProp(fn, args), false
	}
	b.give(TrialInputSteps)
	f = callProp(fn, args)
	slow = steps.Spent()
	b.give(TrialMakeSteps)
	if slow {
		return nil, true
	}
	return f, false
}

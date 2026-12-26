package rttesting

import (
	"testing"

	"github.com/135yshr/whisker/runtime/steps"
)

// The steps made of those last given count before the next are: no input is
// tried with none. It is not parallel, as the steps are of the process.
func TestSpentCountsTheStepsMadeSinceTheLastWereGiven(t *testing.T) {
	// The steps stay counted, and a test after this one is to have some.
	t.Cleanup(func() { steps.Give(1 << 62) })
	b := &budget{left: 10}
	if (*budget)(nil).spent() || b.spent() {
		t.Error("spent before any were given")
	}
	b.give(6)
	steps.Take(6)
	if b.spent() {
		t.Errorf("4 of 10 are left: %+v", b)
	}
	b.give(6)
	steps.Take(4)
	if !b.spent() || b.left != 4 {
		t.Errorf("all 10 are made: %+v", b)
	}
}

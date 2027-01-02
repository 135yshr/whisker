package rttesting

import (
	"fmt"
	"math/rand/v2"

	"github.com/135yshr/whisker/runtime/rt"
)

// Inputs are the inputs a trial is run on, one after another, for a caller that
// runs what it tries somewhere else, as `whisker compare` does. Nothing that is
// done with one changes the ones after it.
type Inputs struct {
	plan *inputPlan
	r    *rand.Rand
	made int
}

// NewInputs makes the inputs of the types named (as GenFor reads them), built
// on values, from seed. The generators of the process are built on values from
// then on, so one Inputs is used at a time.
func NewInputs(typeNames []string, values TrialValues, seed uint64) (*Inputs, error) {
	named = namedFrom(values)
	plan, why := planInputs(typeNames, nil)
	if why != "" {
		return nil, fmt.Errorf("%s", why)
	}
	return &Inputs{plan: plan, r: NewRand(seed)}, nil
}

// NewInputsOf is NewInputs for a caller with generators of its own: gens is
// called once the generators of the process are built on values, and what it
// answers makes the inputs, a value for each.
func NewInputsOf(gens func() ([]Gen, error), values TrialValues, seed uint64) (*Inputs, error) {
	named = namedFrom(values)
	all, err := gens()
	if err != nil {
		return nil, err
	}
	// A value of one parameter is now and then given to another, which is of
	// the same type where the generators are of the same name.
	types := make([]string, len(all))
	for i, g := range all {
		types[i] = g.Name
	}
	return &Inputs{plan: &inputPlan{types: types, gens: all}, r: NewRand(seed)}, nil
}

// Next is the next input, a value for each type.
func (in *Inputs) Next() []rt.Value {
	in.made++
	return in.plan.generate(in.r, in.made-1)
}

// Gens are the generators of the types, which make an input smaller (see
// Shrink).
func (in *Inputs) Gens() []Gen { return in.plan.gens }

// Shown is v as a failure writes it.
func Shown(v rt.Value) string { return formatValue(v) }

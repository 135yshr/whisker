package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
)

// EvalTogetherAndApart evaluates the model of f at count inputs drawn from seed
// as DiffGo does, and then at each of them alone.
func EvalTogetherAndApart(f *goreader.Func, z3 string, seed uint64, count int) (together, apart []GoOutcome, err error) {
	m, err := modelGoUnrolled(f)
	if err != nil {
		return nil, nil, err
	}
	_, cases := GoInputs(f, seed, count)
	if together, err = m.eval(z3, cases); err != nil {
		return nil, nil, err
	}
	for i := range cases {
		one, err := m.eval(z3, cases[i:i+1])
		if err != nil {
			return nil, nil, err
		}
		apart = append(apart, one...)
	}
	return together, apart, nil
}

// DiffGoOn compares f, run by run, with its model on the inputs cases, and
// answers each input on which they do not agree.
func DiffGoOn(f *goreader.Func, run GoRun, z3 string, cases [][]rt.Value) ([]string, error) {
	m, err := modelGoUnrolled(f)
	if err != nil {
		return nil, err
	}
	want, err := m.eval(z3, cases)
	if err != nil {
		return nil, err
	}
	got, err := run.Run(f, cases)
	if err != nil {
		return nil, err
	}
	var out []string
	for i := range cases {
		if !want[i].Limit && !agree(got[i], want[i]) {
			out = append(out, fmt.Sprintf("%s on %s: Go %s, the model %s", f.Qualified, goArgs(f, cases[i]), got[i], want[i]))
		}
	}
	return out, nil
}

// Brief reports whether o is given UnboundedSteps at most.
func Brief(o Obligation) bool { return o.brief }

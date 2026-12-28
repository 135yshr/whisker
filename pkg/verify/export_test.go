package verify

import "github.com/135yshr/whisker/pkg/goreader"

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

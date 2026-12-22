package verify

import (
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GoGen is the generator of the values of a Go parameter's type that the
// comparison with Go draws from (see DiffGo): `prove` draws the inputs it
// runs a Go function on from it too.
func GoGen(ty goreader.Type) rttesting.Gen {
	return genFor(ty)
}

// GoInputs are the generators of f's parameters, and the count inputs DiffGo
// runs f on, drawn from seed: the edges of each type first, each argument at
// its own edge, then values drawn.
func GoInputs(f *goreader.Func, seed uint64, count int) ([]rttesting.Gen, [][]rt.Value) {
	gens := make([]rttesting.Gen, len(f.Params))
	for i, p := range f.Params {
		gens[i] = genFor(p.Type)
	}
	return gens, DrawInputs(gens, seed, count)
}

// DrawInputs draws count inputs of gens from seed, as a prop_ function's are:
// the i-th input's j-th argument is the generator's (i+j)-th value, so the
// first inputs pair different edges of the types.
func DrawInputs(gens []rttesting.Gen, seed uint64, count int) [][]rt.Value {
	r := rttesting.NewRand(seed)
	cases := make([][]rt.Value, count)
	for i := range cases {
		cases[i] = make([]rt.Value, len(gens))
		for j, g := range gens {
			cases[i][j] = g.Generate(r, i+j)
		}
	}
	return cases
}

// GoArgs writes an input of f as a comparison with Go reports it: `a = 1, b =
// true`.
func GoArgs(f *goreader.Func, args []rt.Value) string {
	return goArgs(f, args)
}

package rttesting

import (
	"math"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A list meets the element type's edge values too, not only by chance.
func TestListElementsMeetEdgeValues(t *testing.T) {
	t.Parallel()
	seen := map[int64]bool{}
	for _, v := range genN(t, "list", 3, 100) {
		for _, e := range v.(*rt.List).Items {
			seen[e.(*rt.Int).Val] = true
		}
	}
	for _, edge := range []int64{math.MinInt64, math.MaxInt64} {
		if !seen[edge] {
			t.Errorf("no list held %d", edge)
		}
	}
}

// Two arguments of one run are not the same edge value twice: the very first
// case, which is all edge phase and no randomness, already pairs two different
// edges.
// Not parallel: runProp writes the package's output and results, which Reset and the runners share across the process.
func TestEdgeValuesAreNotPairedWithThemselves(t *testing.T) {
	var first []string
	runProp("p", []string{"a", "b"}, []string{"int", "int"}, nil,
		func(args ...rt.Value) rt.Value {
			if first == nil {
				first = []string{args[0].String(), args[1].String()}
			}
			return rt.NewUnit()
		}, 1, 1)
	if len(first) != 2 || first[0] == first[1] {
		t.Errorf("the first case paired %v", first)
	}
}

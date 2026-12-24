package formatter_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/formatter"
)

func TestTypeClausesAreLaidOutAsAFunctionsAre(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"on the line of the brace": {
			"type Range struct { lo Int, hi Int }   requires lo<=hi  requires \"R-2\":hi<1000\nprint(Range(1,2))\n",
			"type Range struct { lo Int, hi Int }\n  requires lo <= hi\n  requires \"R-2\": hi < 1000\nprint(Range(1, 2))\n",
		},
		"after a body over lines": {
			"type B struct {\n  x Int\n}\nrequires -x < 10 // small\n      requires x != 3\n",
			"type B struct {\n  x Int\n}\n  requires -x < 10 // small\n  requires x != 3\n",
		},
		"with comments between": {
			"type B struct { x Int }\n// why\n  requires x > 0\n// and\nrequires x < 9\n\nprint(1)\n",
			"type B struct { x Int }\n// why\n  requires x > 0\n// and\n  requires x < 9\n\nprint(1)\n",
		},
		"a binding after a type": {
			"type B struct { x Int }\nrequires := 4\nprint(requires)\n",
			"type B struct { x Int }\nrequires := 4\nprint(requires)\n",
		},
		"a call of a function called requires": {
			"effect fn requires(n Int) { print(n) }\ntype B struct { x Int }\nrequires(1)\n",
			"effect fn requires(n Int) { print(n) }\ntype B struct { x Int }\nrequires(1)\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := formatter.FormatSource(tc.in, "a.wsk")
			if got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
			if again := formatter.FormatSource(got, "a.wsk"); again != got {
				t.Errorf("formatting twice gives\n%s\nafter\n%s", again, got)
			}
		})
	}
}

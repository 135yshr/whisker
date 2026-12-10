package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
)

// The checker refuses a fuzz seed that is not a literal of its parameter's
// type. Generated without the checker, one is an internal error and not, as it
// once was, an entry of 0.
func TestAFuzzSeedTheCheckerWouldRefuseIsNeverTurnedIntoZero(t *testing.T) {
	for name, src := range map[string]string{
		"not a literal": "fn fuzzA(x Int) {\n  seed(1 + 2)\n}\n",
		"wrong type":    "fn fuzzA(x UInt) {\n  seed(7)\n}\n",
		"wrong count":   "fn fuzzA(x Int) {\n  seed(1, 2)\n}\n",
		"list":          "fn fuzzA(x List) {\n  seed([1])\n}\n",
	} {
		prog := parseWhisker(t, src)
		g := codegen.New()
		g.SetDialect(dialect.Whisker)
		_, _, _, err := g.GenerateFuzz(prog)
		if err == nil || !strings.Contains(err.Error(), "internal error") {
			t.Errorf("%s: got %v, want an internal error", name, err)
		}
	}
}

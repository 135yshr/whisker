package rttesting

import (
	"bytes"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A property's failure report quotes the input that failed as it was, and
// the program's own message as it was raised.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestAPropertyReportQuotesTheInputAsItWas(t *testing.T) {
	prevOut, prevResults := output, results
	defer func() { output, results = prevOut, prevResults }()
	var buf bytes.Buffer
	output = &buf

	examples := [][]rt.Value{{rt.NewString("a: b")}}
	runProp("prop_s", []string{"s"}, []string{"string"}, examples,
		func(args ...rt.Value) rt.Value {
			return &rt.Failure{Message: "error: bad"}
		}, 1, 1)

	got := buf.String()
	for _, want := range []string{`s = "a: b"`, "error: bad", "FAIL: prop_s - falsified by an example"} {
		if !strings.Contains(got, want) {
			t.Errorf("the report %q does not say %q", got, want)
		}
	}
}

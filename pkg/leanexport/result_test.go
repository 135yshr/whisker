package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A function that may fail gives a Result, which is written as the file's own
// inductive (see datatype.go), beside the pure functions next to it (#239).
func TestAFunctionThatMayFailIsWritten(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"whisker": "fn parse(s String) Result[Int, String] {\n  if s == \"\" { Err(\"empty\") } else { Ok(1) }\n}\nfn add(a Int, b Int) Int { a + b }\n",
	} {
		r := export(t, src, leanexport.Options{})
		if !strings.Contains(r.Source, "def add") || !strings.Contains(r.Source, "def parse (s : Whisker.Bytes) : Result Int Whisker.Bytes") {
			t.Errorf("%s: got:\n%s", name, r.Source)
		}
		leanAccepts(t, r.Source)
	}
}

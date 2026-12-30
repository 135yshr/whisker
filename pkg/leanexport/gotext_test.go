package leanexport_test

import (
	"strings"
	"testing"
)

// The functions of errors, fmt and strconv that verify models have no model in
// Lean: a Go function that calls one is left out, with that reason.
func TestAGoCallOfTextIsLeftOut(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ imports, body, why string }{
		"errors.New":   {"\"errors\"", "return 0, errors.New(\"zero\")", "errors.New is not written in Lean"},
		"strconv.Atoi": {"\"strconv\"", "return strconv.Atoi(\"1\")", "strconv.Atoi is not written in Lean"},
		"fmt.Sprintf":  {"\"fmt\"", "return len(fmt.Sprintf(\"%d\", n)), nil", "fmt.Sprintf is not written in Lean"},
		"fmt.Errorf":   {"\"fmt\"", "return 0, fmt.Errorf(\"zero\")", "errors.New is not written in Lean"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := exportGo(t, "import "+c.imports+"\n\nfunc F(n int) (int, error) {\n\tif n == 0 {\n\t\t"+c.body+"\n\t}\n\treturn n, nil\n}\n",
				"fn f(n Int) Result[Int, String] { lib.f(n) }\n")
			if strings.Contains(r.Source, "def lib.F") || skippedFor(r, "f") == "" {
				t.Errorf("written:\n%s", r.Source)
			}
			// The reason is under the function of the standard library.
			of, _, _ := strings.Cut(c.why, " ")
			if why := skippedFor(r, of); !strings.Contains(why, c.why) {
				t.Errorf("%s is skipped for %q, want %q", name, why, c.why)
			}
		})
	}
}

package leanexport_test

import (
	"strings"
	"testing"
)

// What the functions of errors, fmt, strconv and regexp that verify models
// have no model of in Lean: a Go function that calls it is left out, with
// that reason.
func TestAGoCallOfTextIsLeftOut(t *testing.T) {
	t.Parallel()
	const asked = "var ErrZero = errors.New(\"zero\")\n\n"
	for name, c := range map[string]struct{ imports, body, of, why string }{
		"regexp.MatchString": {"\"regexp\"", "ok, _ := regexp.MatchString(\"a\", \"a\")\n\t\tif ok {\n\t\t\treturn 1, nil\n\t\t}",
			"regexp.MatchString", "regexp.MatchString is not written in Lean"},
		"fmt.Sprintf of an error": {"(\n\t\"errors\"\n\t\"fmt\"\n)", "return len(fmt.Sprintf(\"%v\", ErrZero)), nil",
			"fmt.Sprintf", "fmt.Sprintf of an error is not written in Lean"},
		"fmt.Errorf of an error": {"(\n\t\"errors\"\n\t\"fmt\"\n)", "return 0, fmt.Errorf(\"at %v\", ErrZero)",
			"fmt.Sprintf", "fmt.Sprintf of an error is not written in Lean"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			decl := ""
			if strings.Contains(c.imports, "errors") {
				decl = asked
			}
			r := exportGo(t, "import "+c.imports+"\n\n"+decl+"func F(n int) (int, error) {\n\tif n == 0 {\n\t\t"+c.body+"\n\t}\n\treturn n, nil\n}\n",
				"fn f(n Int) Result[Int, String] { lib.f(n) }\n")
			if strings.Contains(r.Source, "def lib.F") || skippedFor(r, "f") == "" {
				t.Errorf("written:\n%s", r.Source)
			}
			// The reason is under the function of the standard library.
			if why := skippedFor(r, c.of); !strings.Contains(why, c.why) {
				t.Errorf("%s is skipped for %q, want %q", name, why, c.why)
			}
		})
	}
}

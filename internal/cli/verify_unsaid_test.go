package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The clauses of a type are not run on a counterexample, so one that may rest
// on the quoted text of which nothing is said is not reported as one.
func TestACounterexampleForATypeThatRestsOnAQuotedTextIsUnknown(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn qlen(s String) Int
{ match lib.q(s) { Ok(_) => 9, Err(e) => len(e) } }

type Name struct {
  text String
}
  requires 10 / qlen(text) >= 0

print(1)
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nimport \"fmt\"\n\nfunc Q(s string) (int, error) { return 0, fmt.Errorf(\"%q\", s) }\n")
	out, errs, _ := verifyIn(t, path)
	if !strings.Contains(out, "unknown: type Name (the solver found ") || strings.Contains(out, "counterexample: type Name") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

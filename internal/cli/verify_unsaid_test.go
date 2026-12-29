package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The clauses of a type are not run on a counterexample, so one that may rest
// on the quoted text of which nothing is said is not reported as one. The Go
// that makes the text was not read before, so the type is skipped as it was.
func TestACounterexampleForATypeThatRestsOnAQuotedTextIsNotReported(t *testing.T) {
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
	out, errs, code := verifyIn(t, path)
	if code != 0 || !strings.Contains(out, "skipped: type Name (") || strings.Contains(out, "counterexample: type Name") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// A contract over Go that makes a text, not decided and with no input that can
// be generated to try it, is skipped as it was while that Go was not read.
func TestAContractOverAMadeTextThatCannotBeTriedIsSkipped(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn withFn(s String, f fn(Int) Int) Bool
  ensures !result
{ match lib.q(s) { Ok(_) => false, Err(e) => e == "ab" } }

print(1)
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nimport \"fmt\"\n\nfunc Q(s string) (int, error) { return 0, fmt.Errorf(\"%q\", s) }\n")
	out, errs, code := verifyIn(t, path)
	if code != 0 || !strings.Contains(out, "skipped: withFn (") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

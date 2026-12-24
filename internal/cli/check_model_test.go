package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// export lean does not read models yet: what calls Go with one is skipped.
func TestExportLeanSkipsWhatUsesAModel(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/bank"

type Tally struct { total Int }

model bank.Counter for Tally
  add = tallyAdd

fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) {
  ({ t | total: n }, Ok(()))
}

fn propBump(t Tally, n Int) {
  (after, _) := bank.bump(t, n)
  assertEq(after.total, n)
}

fn bumped(n Int) Int
  ensures result == result
{
  (after, _) := bank.bump(Tally(0), n)
  after.total
}
`)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go",
		"package bank\n\ntype Counter interface{ Add(n int) error }\n\nfunc Bump(c Counter, n int) error { return c.Add(n) }\n")
	var o, e bytes.Buffer
	runExport([]string{"lean", path}, &o, &e)
	want := "skipped: propBump (it uses the model of bank.Counter, and export lean reads models in a later version)"
	for _, want := range []string{want, "skipped: bumped (it uses the model of bank.Counter"} {
		if !strings.Contains(o.String()+e.String(), want) {
			t.Errorf("export lean lacks %q:\n%s\n%s", want, o.String(), e.String())
		}
	}
}

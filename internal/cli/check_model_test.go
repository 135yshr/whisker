package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Until verify reads models, a property that calls Go with one is skipped, and
// check does not pass it.
func TestCheckSkipsAPropertyThatUsesAModel(t *testing.T) {
	t.Parallel()
	needZ3(t)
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
`)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go",
		"package bank\n\ntype Counter interface{ Add(n int) error }\n\nfunc Bump(c Counter, n int) error { return c.Add(n) }\n")
	out, errs, code := checkIn(t, path)
	want := "skipped: property propBump (a call of bank.bump is not supported: it uses the model of bank.Counter, and verify reads models in a later version)"
	if code == 0 || !strings.Contains(out+errs, want) {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	var o, e bytes.Buffer
	runExport([]string{"lean", path}, &o, &e)
	want = "skipped: propBump (it uses the model of bank.Counter, and export lean reads models in a later version)"
	if !strings.Contains(o.String()+e.String(), want) {
		t.Errorf("export lean:\n%s\n%s", o.String(), e.String())
	}
}

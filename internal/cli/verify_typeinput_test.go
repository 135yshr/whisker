package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// An input that could not be shown to be one a program can make is still kept,
// so that a run of the function can decide it.
func TestTheInputOfAnUnknownWithAClauseParameterIsRun(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+rangeType+
		"\nfn read(r Range, n Int) Int\n  ensures true\n{\n  lib.getX(lib.make(n))\n}\n\nprint(read(Range(1, 2), 1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

type S struct{ X int }

func Make(n int) *S {
	if n == 918273645 {
		return nil
	}
	return &S{X: n}
}

func GetX(p *S) int { return p.X }
`)
	out, errs, code := verifyIn(t, path)
	if code != 1 || !strings.Contains(out, "counterexample: read (") || !strings.Contains(out, "n = 918273645") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

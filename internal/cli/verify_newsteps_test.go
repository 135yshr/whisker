package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A contract over Go that was not read before is tried or skipped where it is
// not decided, so z3 is given fewer steps on it, and as many as -steps says.
func TestAContractOverNewlyReadGoHasFewerSteps(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn count(n Int) Int
  requires n >= 0
  ensures result == n
{ lib.count(n) }
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

func bump(p *int) { *p = *p + 1 }

func Count(n int) int {
	t := 0
	for i := n; i > 0; i-- {
		bump(&t)
	}
	return t
}
`)
	for _, c := range []struct {
		args []string
		want uint32
	}{
		{[]string{"-no-try", path}, verify.NewlyReadSteps},
		{[]string{"-no-try", "-steps", "200000", path}, 200_000},
		{[]string{"-no-try", "-steps", "13M", path}, 13_000_000},
	} {
		out, errs, code := verifyIn(t, c.args...)
		if code != 0 || !strings.Contains(out, "skipped: count (") || !strings.Contains(out, fmt.Sprintf(" %d steps", c.want)) {
			t.Errorf("%v: code %d, want skipped in %d steps\nstdout:\n%s\nstderr:\n%s", c.args[:len(c.args)-1], code, c.want, out, errs)
		}
	}
}

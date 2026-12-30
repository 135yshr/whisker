package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A pure function may not call Go whose result runs Go with side effects when
// it is converted: the String of a Stringer, the Error of an error.
func TestCheckRefusesGoWhoseTextMethodsHaveEffects(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "lib/lib.go", `package lib

import (
	"fmt"
	"os"
)

type str struct{}

func (str) String() string { _, _ = os.Create("`+filepath.ToSlash(mark)+`"); return "x" }

type bad struct{}

func (bad) Error() string { _, _ = os.Create("`+filepath.ToSlash(mark)+`"); return "x" }

func Info(s string) fmt.Stringer { return str{} }

func Fail(s string) error { return bad{} }
`)
	for name, call := range map[string]string{"info.wsk": "lib.info(s)", "fail.wsk": "lib.fail(s)"} {
		writeGuardFile(t, dir, name, "import go \"example.com/app/lib\"\n\nfn f(s String) Bool\n  ensures result\n{\n  _ := "+call+"\n  true\n}\n")
		out, errs, code := checkIn(t, "-no-lean", filepath.Join(dir, name))
		if code == 0 || !strings.Contains(out+errs, "side effects") {
			t.Errorf("%s: exit %d:\n%s%s", name, code, out, errs)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the method with a side effect was run")
	}
}

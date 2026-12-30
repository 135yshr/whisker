package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A pure function may not call Go that the bridge runs a method of with a side
// effect to read what it gives: the Error of a trailing error, or what fmt
// writes of the key of a map, which a variable read may hold too. A String the
// bridge does not run is no reason to refuse.
func TestCheckJudgesWhatTheBridgeRunsOfAGoValue(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "lib/lib.go", `package lib

import (
	"fmt"
	"net/url"
	"os"
)

func touch() { _, _ = os.Create("`+filepath.ToSlash(mark)+`") }

type str struct{ n int }

func (str) String() string { touch(); return "x" }

type key struct{ n int }

func (key) String() string { touch(); return "x" }

type bad struct{}

func (bad) Error() string { touch(); return "x" }

func Info(s string) fmt.Stringer { return str{} }

func Fail(s string) error { return bad{} }

func Wrapped(s string) error { return &url.Error{Op: "a", URL: s, Err: bad{}} }

var Table = map[key]int{{1}: 1}
`)
	file := func(name, expr string) string {
		writeGuardFile(t, dir, name, "import go \"example.com/app/lib\"\n\nfn f(s String) Bool\n  ensures result\n{\n  _ := "+expr+"\n  true\n}\n")
		return filepath.Join(dir, name)
	}
	for name, expr := range map[string]string{"fail.wsk": "lib.fail(s)", "wrapped.wsk": "lib.wrapped(s)", "table.wsk": "lib.table"} {
		out, errs, code := checkIn(t, "-no-lean", file(name, expr))
		if code == 0 || !strings.Contains(out+errs, "side effects") {
			t.Errorf("%s: exit %d:\n%s%s", name, code, out, errs)
		}
	}
	out, errs, code := checkIn(t, "-no-lean", file("info.wsk", "lib.info(s)"))
	if code != 0 {
		t.Errorf("info.wsk: exit %d:\n%s%s", code, out, errs)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a method with a side effect was run")
	}
}

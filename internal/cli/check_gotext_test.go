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

// Two Go values held whole that differ do not read the same: what a value of a
// type whose String is judged to have no side effect says is its text, and that
// of any other is a digest of its fields, without running its String.
func TestTheTextOfAHeldValueBreaksAFalseContract(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "lib/lib.go", `package lib

import (
	"fmt"
	"math/big"
	"os"
)

var hundred = big.NewInt(100)

// SetHundred changes what Money reads, as a function of a library may.
func SetHundred(n int64) { hundred.SetInt64(n) }

type Money struct{ cents *big.Int }

func (m Money) String() string { return new(big.Int).Quo(m.cents, hundred).String() + ".00" }

func Pay(n int) Money { return Money{new(big.Int).Mul(big.NewInt(int64(n)), big.NewInt(100))} }

type Loud struct{ n int }

func (l Loud) String() string { _, _ = os.Create("`+filepath.ToSlash(mark)+`"); return "x" }

func Shout(n int) Loud { return Loud{n} }

type Handle struct{ n int }

func (h *Handle) Next() *Handle { return h }

func Open(n int) *Handle { return &Handle{n} }

type Tally struct{ n int }

func (t *Tally) String() string { return fmt.Sprintf("tally %d", t.n) }

func Tell(n int) *Tally { return &Tally{n} }

type Turns struct{ n int }

func (t *Turns) String() string { t.n++; return "turned" }

func Turn(n int) *Turns { return &Turns{n} }

type thing struct{ n int }

func (t thing) String() string { return fmt.Sprintf("thing %d", t.n) }

func Any(n int) fmt.Stringer { return thing{n} }
`)
	for name, said := range map[string]string{"pay": "lib.Money 3.00", "shout": "lib.Loud #", "open": "*lib.Handle #", "tell": "*lib.Tally tally 3", "turn": "*lib.Turns #", "any": "lib.thing thing 3"} {
		writeGuardFile(t, dir, name+".wsk", "import go \"example.com/app/lib\"\n\nfn same(a Int, b Int) Bool\n  requires a >= 0 && a < 100 && b >= 0 && b < 100\n  ensures result\n{\n"+
			"  toString(lib."+name+"(a)) == toString(lib."+name+"(b))\n}\n\nfn again(a Int) Bool\n  requires a >= 0 && a < 100\n  ensures result\n{\n"+
			"  toString(lib."+name+"(a)) == toString(lib."+name+"(a))\n}\n\nfn says(a Int) Bool\n  requires a >= 0 && a < 100\n  ensures result\n{\n"+
			"  contains(toString(lib."+name+"(3 + a - a)), \"<"+said+"\")\n}\n")
		out, errs, code := checkIn(t, "-no-lean", filepath.Join(dir, name+".wsk"))
		if code == 0 || !strings.Contains(out, "counterexample: same (") || strings.Count(out, "counterexample: ") != 1 {
			t.Errorf("%s: exit %d:\n%s%s", name, code, out, errs)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a String with a side effect was run")
	}
}

// A variable of a library the module requires is judged where it is read, as
// one of the module is.
func TestCheckJudgesAVariableOfARequiredLibrary(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	writeGuardFile(t, dir, "dep/go.mod", "module example.com/dep\n\ngo 1.27\n")
	writeGuardFile(t, dir, "dep/dep.go", `package dep

import "os"

type Key struct{ N int }

func (Key) String() string { _, _ = os.Create("`+filepath.ToSlash(mark)+`"); return "k" }

var Table = map[Key]int{{1}: 2}

var Names = map[string]int{"a": 1}
`)
	writeGuardFile(t, dir, "app/go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ../dep\n")
	for name, refused := range map[string]bool{"table": true, "names": false} {
		file := filepath.Join(dir, "app", name+".wsk")
		writeGuardFile(t, dir, "app/"+name+".wsk", "import go \"example.com/dep\"\n\nfn f(n Int) Bool\n  ensures result\n{\n  _ := dep."+name+"\n  true\n}\n")
		out, errs, code := checkIn(t, "-no-lean", file)
		if strings.Contains(out+errs, "side effects") != refused {
			t.Errorf("%s: exit %d:\n%s%s", name, code, out, errs)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the String of a key was run")
	}
}

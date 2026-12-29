package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// exportedGo is a package of the user's module with exported variables that a
// program could change, through what each holds, and some it could only copy.
const exportedGo = `package lib

type Config struct{ Max int }

func (c *Config) SetMax(n int) { c.Max = n }

var Default = &Config{Max: 10}

func DefaultMax() int { return Default.Max }

var Sizes = map[string]int{"a": 10}

func Size() int { return Sizes["a"] }

type Box struct{ Items []int }

var Held = Box{Items: []int{10}}

func First() int { return Held.Items[0] }

type Count int

func (c *Count) Inc() { *c++ }

var Counter Count = 10

func Counted() int { return int(Counter) }

var Table = []int{10}

func Zero(xs []int) { xs[0] = 0 }

func Looked() int { return Table[0] }

type Pair struct {
	A    [2]int
	Name string
}

var Fixed = [2]int{10, 20}

var Both = Pair{A: [2]int{10}, Name: "p"}

var Limit = 10

func Kept() int { return Fixed[0] + Both.A[0] + Limit }
`

// A program that imports a package can reach an exported variable of it, so a
// contract that rests on one it could change is not proved.
func TestAContractOnAnExportedVariableAProgramCanChangeIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for _, c := range []struct{ name, call, change, why string }{
		{"a method of a pointer", "lib.defaultMax()", "lib.default.setMax(99)", "Default is exported and holds a pointer"},
		{"a map", "lib.size()", "_ := lib.size()", "Sizes is exported and holds a map"},
		{"a struct with a slice", "lib.first()", "_ := lib.first()", "Held is exported and holds a slice"},
		{"a pointer method of a number", "lib.counted()", "_ := lib.counted()", "Counter is exported and holds a Count, which has a method with a pointer receiver"},
		{"handed to a function that writes", "lib.looked()", "lib.zero(lib.table)", "Table is exported and holds a slice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := pureGoApp(t, "import go \"example.com/app/lib\"\n\nfn got() Int\n  ensures result == 10\n{\n  "+c.call+"\n}\n\neffect fn change() {\n  "+c.change+"\n}\n")
			writeGuardFile(t, filepath.Dir(path), "lib/lib.go", exportedGo)
			out, errs, code := verifyIn(t, path)
			for line := range strings.Lines(out) {
				if strings.HasPrefix(line, "proved: ") {
					t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
				}
			}
			if !strings.Contains(out+errs, c.why) {
				t.Errorf("want %q\ncode %d\nstdout:\n%s\nstderr:\n%s", c.why, code, out, errs)
			}
		})
	}
}

// An exported variable that holds nothing to write through is copied by what
// names it, and what rests on it is proved.
func TestAContractOnAnExportedValueIsProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/lib\"\n\nfn got() Int\n  ensures result == 30\n{\n  lib.kept()\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", exportedGo)
	out, errs, code := verifyIn(t, path)
	if code != 0 || !strings.HasPrefix(out, "proved: got\n") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

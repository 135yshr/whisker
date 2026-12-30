package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// Each shape of a Whisker type is compared: the model agrees with the program
// as it is, and one with a difference planted in it is found, on the smallest
// input, with the values written as the program writes them.
func TestProveComparesEachShapeOfAWhiskerType(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	for _, c := range []struct {
		name, decls, typ, def, planted, want string
	}{
		{
			name: "record", decls: "type Point struct {\n  x Int\n  y Int\n}\n\n", typ: "Point",
			def:     "def keep (v : Point) : Point := v\n",
			planted: "def keep (v : Point) : Point := { v with y := 7 }\n",
			want:    "on v = {0, 0}: Go returns {0, 0}, Lean returns {0, 7} (seed 3)\n",
		},
		{
			name: "new type", decls: "type Age Int\n\n", typ: "Age",
			def:     "def keep (v : Age) : Age := v\n",
			planted: "def keep (v : Age) : Age := { value := 7 }\n",
			want:    "on v = {0}: Go returns {0}, Lean returns {7} (seed 3)\n",
		},
		{
			name: "sum type", decls: "type Shape struct {\n  Circle(r Int)\n  Dot\n}\n\n", typ: "Shape",
			def:     "def keep (v : Shape) : Shape := v\n",
			planted: "def keep (v : Shape) : Shape := match v with | .Circle _ => .Dot | .Dot => .Dot\n",
			want:    "on v = Circle(0): Go returns Circle(0), Lean returns Dot (seed 3)\n",
		},
		{
			name: "Option", typ: "Option[Int]",
			def:     "def keep (v : Option Int) : Option Int := v\n",
			planted: "def keep (v : Option Int) : Option Int := none\n",
			want:    "on v = Some(0): Go returns Some(0), Lean returns None (seed 3)\n",
		},
		{
			name: "Result", typ: "Result[Int, Bool]",
			def:     "def keep (v : Result Int Bool) : Result Int Bool := v\n",
			planted: "def keep (v : Result Int Bool) : Result Int Bool := match v with | .Ok n => .Ok n | .Err _ => .Ok 0\n",
			want:    "on v = Err(false): Go returns Err(false), Lean returns Ok(0) (seed 3)\n",
		},
		{
			name: "a generic record in a list", decls: "type Box[T] struct {\n  item T\n}\n\n", typ: "List[Box[(Int, Option[String])]]",
			def:     "def keep (v : List (Box (Int × Option Whisker.Bytes))) : List (Box (Int × Option Whisker.Bytes)) := v\n",
			planted: "def keep (v : List (Box (Int × Option Whisker.Bytes))) : List (Box (Int × Option Whisker.Bytes)) := v.drop 1\n",
			want:    "Lean returns [] (seed 3)\n",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := c.decls + "fn keep(v " + c.typ + ") " + c.typ + "\n  ensures true\n{\n  v\n}\n"
			setenv(t, "WHISKER_PROP_COUNT", "40")

			ai, calls := countingAI("")
			withAI(t, ai)
			_, errOut, _ := proveFile(t, src, "-seed", "3", "-tries", "1", "-no-try")
			if *calls != 1 || !strings.Contains(errOut, "compared with Go: keep on 40 inputs (seed 3)\n") || strings.Contains(errOut, "not compared") {
				t.Fatalf("%d calls:\n%s", *calls, errOut)
			}

			ai, calls = countingAI("")
			withAI(t, ai)
			withPlant(t, replaced(t, c.def, c.planted))
			_, errOut, code := proveFile(t, src, "-seed", "3")
			if code != 1 || *calls != 0 || !strings.Contains(errOut, "  differs from Go: keep (") || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut)
			}
		})
	}
}

// Go functions that take and give a slice, an array, a map and a struct that
// holds one are compared, and so are those that stop on an index, on a write
// to a nil map and on a make of a negative length: the model stops with the
// same kind of defect.
const shapesGo = `package lib

type Pair struct {
	Name  string
	Items []int16
}

func Keep(xs []int) []int { return xs }

func Arr(a [3]int8) [3]int8 { return a }

func Same(m map[string]int) map[string]int { return m }

func Held(p Pair) Pair { return p }

func At(xs []int, i int) int { return xs[i] }

func Zeros(n int8) []int { return make([]int, n) }

func Put(n int, k string) int {
	var m map[string]int
	if n > 0 {
		m = map[string]int{}
	}
	m[k] = n
	return m[k]
}

func Use(x int) int {
	a := Arr([3]int8{1, 2, 3})
	xs := Keep([]int{x})
	m := Same(map[string]int{"a": x})
	p := Held(Pair{Name: "a", Items: []int16{1}})
	z := Zeros(2)
	return At(xs, 0) + m["a"] + int(a[0]) + len(p.Items) + len(z) + Put(1, "k")
}
`

func TestProveComparesEachShapeOfAGoType(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn use(x Int) Int\n  ensures true\n{\n  lib.use(x)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", shapesGo)
	setenv(t, "WHISKER_PROP_COUNT", "30")

	run := func(t *testing.T) (string, int, int) {
		t.Helper()
		ai, calls := countingAI("")
		withAI(t, ai)
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "9", "-tries", "1", "-no-try"}, io.Discard, &errOut)
		return errOut.String(), *calls, code
	}
	errOut, calls, _ := run(t)
	if calls != 1 || strings.Contains(errOut, "not compared") {
		t.Fatalf("%d calls:\n%s", calls, errOut)
	}
	for _, f := range []string{"lib.Keep", "lib.Arr", "lib.Same", "lib.Held", "lib.At", "lib.Zeros", "lib.Put"} {
		if !strings.Contains(errOut, " "+f+" on ") {
			t.Errorf("%s was not compared:\n%s", f, errOut)
		}
	}

	for _, c := range []struct{ name, old, new, want string }{
		{"slice", "def lib.Keep (xs : List Int64) : List Int64 := xs\n", "def lib.Keep (xs : List Int64) : List Int64 := xs.drop 1\n", "differs from Go: lib.Keep ("},
		{"array", "def lib.Arr (a : List Int8) : List Int8 := a\n", "def lib.Arr (a : List Int8) : List Int8 := a.reverse\n", "differs from Go: lib.Arr ("},
		{"map", "def lib.Same (m : Option (List (Whisker.Bytes × Int64))) : Option (List (Whisker.Bytes × Int64)) := m\n", "def lib.Same (m : Option (List (Whisker.Bytes × Int64))) : Option (List (Whisker.Bytes × Int64)) := m.map (fun es => es.drop 1)\n", "differs from Go: lib.Same ("},
		{"struct of a slice", "def lib.Held (p : lib.Pair) : lib.Pair := p\n", "def lib.Held (p : lib.Pair) : lib.Pair := { p with Items := [] }\n", "differs from Go: lib.Held ("},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			withPlant(t, replaced(t, c.old, c.new))
			errOut, calls, code := run(t)
			if code != 1 || calls != 0 || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, %d calls:\n%s", code, calls, errOut)
			}
		})
	}
}

// A Go function of several results is compared part by part, and an error by
// which sentinel it is: two of one message are told apart.
func TestProveComparesSeveralResultsAndErrors(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn use(x Int) Int\n  ensures true\n{\n  lib.use(x)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nimport (\n\t\"errors\"\n\t\"io\"\n)\n\nvar (\n\tErrLow = errors.New(\"low\")\n\terrToo = errors.New(\"low\")\n)\n\n"+
			"func Check(n int) error {\n\tif n < -5 {\n\t\treturn errToo\n\t}\n\tif n < 0 {\n\t\treturn ErrLow\n\t}\n\tif n == 0 {\n\t\treturn io.EOF\n\t}\n\treturn nil\n}\n\n"+
			"func Both(n int) (int, error) {\n\treturn n, Check(n)\n}\n\nfunc Use(x int) int {\n\tv, err := Both(x)\n\tif err != nil {\n\t\treturn 0\n\t}\n\treturn v\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "60")
	run := func(t *testing.T) (string, int) {
		t.Helper()
		ai, calls := countingAI("")
		withAI(t, ai)
		var errOut bytes.Buffer
		runProve(envOf(t), []string{path, "-seed", "1", "-tries", "1", "-no-try"}, io.Discard, &errOut)
		return errOut.String(), *calls
	}
	said, calls := run(t)
	if calls != 1 || strings.Contains(said, "not compared") || !strings.Contains(said, " lib.Check on ") || !strings.Contains(said, " lib.Both on ") {
		t.Fatalf("%d calls:\n%s", calls, said)
	}
	for _, c := range []struct{ name, old, new, want string }{
		{"another sentinel of the same message", "Whisker.GoError.lib.errToo\n  else", "Whisker.GoError.lib.ErrLow\n  else", "differs from Go: lib.Check ("},
		{"nil for an error", "Whisker.GoError.io.EOF\n", "Whisker.GoError.nil\n", "differs from Go: lib.Check ("},
		{"a part of a tuple", "(n, lib.Check n)", "(n + 1, lib.Check n)", "differs from Go: lib.Both ("},
	} {
		t.Run(c.name, func(t *testing.T) {
			withPlant(t, replaced(t, c.old, c.new))
			said, calls := run(t)
			if calls != 0 || !strings.Contains(said, c.want) {
				t.Errorf("%d calls:\n%s", calls, said)
			}
		})
	}
}

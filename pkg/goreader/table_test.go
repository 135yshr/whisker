package goreader_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A package variable whose value is written out of constants, and that nothing
// in the module writes or shares, is read as that value.
func TestATableIsRead(t *testing.T) {
	t.Parallel()
	const tables = "type S struct {\n\tN int\n\tXs []int\n}\n\ntype P struct{ N int }\n\nfunc (p P) First() int { return p.N }\n\nfunc (p *P) Len() int { return p.N }\n\n" +
		"var xs = []int{1, 2, 3}\n\nvar m = map[string]S{\"a\": {N: 1, Xs: []int{4}}, \"b\": {}}\n\nvar p = &P{N: 2}\n\nvar arr = [...]int{2: 7, 0: 1}\n\n"
	for _, c := range []struct{ name, use string }{
		{"an index", "xs[0]"},
		{"a value under a key", "m[\"a\"].N"},
		{"len", "len(xs) + len(m) + cap(xs)"},
		{"what a pointer points at", "p.N + (*p).N"},
		{"an array copied", "func() int { a := arr; a[0] = 9; return a[0] }()"},
		{"a range", "func() int { s := 0; for _, x := range xs { s += x }; for k := range m { s += len(k) }; return s }()"},
		{"a range of what holds slices", "func() int { s := 0; for _, v := range m { s += v.N + v.Xs[0] }; return s }()"},
		{"a variable that is only read", "func() int { v, ok := m[\"a\"]; if ok { return v.Xs[0] }; w := m[\"b\"]; w = S{}; return w.N }()"},
		{"handed to a function that reads it", "sum(xs, 2)"},
		{"handed to a function that hands it on", "twice(xs)"},
		{"a method with a value receiver", "p.First()"},
		{"a method of what it points at", "p.Len()"},
		{"copied from", "copy(make([]int, 2), xs) + len(append([]int{}, xs...))"},
		{"compared with nil", "func() int { if xs == nil || m != nil { return 1 }; return 0 }()"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := tables + "func sum(ys []int, n int) int {\n\tif n == 0 {\n\t\treturn len(ys)\n\t}\n\treturn ys[0] + sum(ys, n-1)\n}\n\nfunc twice(ys []int) int { return sum(ys, 1) + sum(ys, 2) }\n\nfunc Use() int { return " + c.use + " }\n\nfunc F(n int) int { return n + xs[1] + arr[2] + p.N + m[\"a\"].N }"
			f := mustRead(t, lib(t, src), "F")
			var names []string
			for _, tb := range f.Tables {
				names = append(names, tb.Qualified)
			}
			if strings.Join(names, " ") != "lib.xs lib.arr lib.p lib.m" {
				t.Errorf("the tables are %q", names)
			}
		})
	}
}

// The value of a table is what is written, with an element at the index it is
// written with; a number is the constant.
func TestTheValueOfATable(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "var n = 3\n\nvar arr = [...]int8{2: 7, 0: 1, 2 + 2: 5}\n\nfunc F(i int) int { return n + int(arr[i]) }"), "F")
	if len(f.Tables) != 2 {
		t.Fatalf("%d tables, want 2", len(f.Tables))
	}
	if l, ok := f.Tables[0].Value.(*goreader.Lit); !ok || l.Int.Int64() != 3 {
		t.Errorf("n is %#v", f.Tables[0].Value)
	}
	c, ok := f.Tables[1].Value.(*goreader.Composite)
	if !ok {
		t.Fatalf("arr is %#v", f.Tables[1].Value)
	}
	var got []string
	for _, e := range c.Fields {
		got = append(got, e.(*goreader.Lit).Int.String())
	}
	if strings.Join(got, " ") != "1 0 7 0 5" {
		t.Errorf("arr is %v", got)
	}
}

// A variable that something could write, or share with what could, is not
// read, and the reason names where.
func TestAVariableThatCouldBeWrittenIsNotATable(t *testing.T) {
	t.Parallel()
	const decls = "type S struct {\n\tN int\n\tXs []int\n}\n\nfunc (s *S) Set() { s.N = 1 }\n\nfunc (s S) Write() { s.Xs[0] = 1 }\n\nfunc (s *S) Put(n int) { s.N = n }\n\nfunc (s S) Take(ys []int) { ys[0] = 1 }\n\ntype I interface{ Take([]int) }\n\n" +
		"var xs = []int{1, 2, 3}\n\nvar arr = [3]int{1, 2, 3}\n\nvar m = map[string]S{\"a\": {N: 1, Xs: []int{4}}}\n\nvar p = &S{N: 2}\n\nvar s = S{N: 3, Xs: []int{1}}\n\nvar ps = []*S{p2}\n\nvar p2 *S\n\nvar other []int\n\nvar hold struct{ xs []int }\n\nvar fn = write\n\n" +
		"func write(ys []int) { ys[0] = 1 }\n\nfunc onward(ys []int) { write(ys) }\n\nfunc keep(ys []int) { other = ys }\n\nfunc back(ys []int) []int { return ys }\n\nfunc named(ys []int) (r []int) { r = ys; return }\n\nfunc many(ys ...int) { ys[0] = 1 }\n\nfunc gen[T any](ys []T) { var z T; ys[0] = z }\n\nfunc ptr(q *S) { q.N++ }\n\n"
	for _, c := range []struct{ name, v, stmt, why string }{
		{"assigned", "xs", "xs = nil", "xs is written"},
		{"an element assigned", "xs", "xs[0] = 1", "xs is written"},
		{"an element incremented", "arr", "arr[1]++", "arr is written"},
		{"an element assigned with an operator", "arr", "arr[1] += 2", "arr is written"},
		{"a key assigned", "m", "m[\"b\"] = S{}", "m is written"},
		{"written in a parallel assignment", "arr", "_, arr[0] = 1, 2", "arr is written"},
		{"written by a range", "arr", "for arr[0] = range 3 {\n\t}", "arr is written"},
		{"an element of a field assigned", "s", "s.Xs[0] = 1", "s is written"},
		{"written through what it points at", "p", "p.N = 1", "p is written"},
		{"what it points at replaced", "p", "*p = S{}", "p is written"},
		{"deleted from", "m", "delete(m, \"a\")", "m is handed to what is not a function of the module"},
		{"cleared", "xs", "clear(xs)", "xs is handed to what is not a function of the module"},
		{"copied into", "xs", "copy(xs, []int{1})", "xs is handed to what is not a function of the module"},
		{"appended to", "xs", "_ = append(xs, 1)", "xs is handed to what is not a function of the module"},
		{"its address taken", "arr", "_ = &arr", "arr has its address taken"},
		{"the address of an element", "xs", "_ = &xs[0]", "xs has its address taken"},
		{"the address of a field", "s", "_ = &s.N", "s has its address taken"},
		{"sliced", "arr", "_ = arr[:]", "arr is sliced"},
		{"a slice cut", "xs", "_ = xs[1:]", "xs is sliced"},
		{"a method that writes", "p", "p.Set()", "p is held by s, which is written"},
		{"a pointer method on the variable", "s", "s.Set()", "s has a method called that could write it"},
		{"a method that writes an element", "s", "s.Write()", "s is held by s, which is written"},
		{"a method as a value", "s", "_ = s.Write", "s has a method called that could write it"},
		{"given to another variable", "xs", "other = xs", "xs is given to other"},
		{"given to a local that is written", "xs", "ys := xs\n\tys[0] = 1", "xs is held by ys, which is written"},
		{"given to a declared local that is written", "xs", "var ys = xs\n\tys[0] = 1", "xs is held by ys, which is written"},
		{"given to a local that is given on", "xs", "ys := xs\n\tzs := ys\n\tzs[0]++", "xs is held by zs, which is written"},
		{"an element that holds a slice, written", "m", "v := m[\"a\"]\n\tv.Xs[0] = 1", "m is held by v, which is written"},
		{"an element looked up, written", "m", "v, ok := m[\"a\"]\n\t_ = ok\n\tv.Xs[0] = 1", "m is held by v, which is written"},
		{"an element of a range, written", "m", "for _, v := range m {\n\t\tv.Xs[0] = 1\n\t}", "m is held by v, which is written"},
		{"put in a struct", "xs", "hold.xs = xs", "xs is given to something that is not a variable"},
		{"put in a literal", "xs", "_ = S{Xs: xs}", "xs is used other than to be read"},
		{"in a closure", "xs", "func() { xs[0] = 1 }()", "xs is written"},
		{"handed to a function that writes it", "xs", "write(xs)", "xs is held by ys, which is written"},
		{"handed on to one that writes it", "xs", "onward(xs)", "xs is held by ys, which is written"},
		{"handed to one that keeps it", "xs", "keep(xs)", "xs is held by ys, which is given to other"},
		{"handed to one that gives it back", "xs", "back(xs)[0] = 1", "xs is held by ys, which is used other than to be read"},
		{"handed to one that names its result", "xs", "named(xs)[0] = 1", "xs is held by ys, which is given to r"},
		{"spread over what a function takes", "xs", "many(xs...)", "xs is handed to many among arguments"},
		{"handed to a generic function", "xs", "gen(xs)", "xs is handed to gen, which is generic"},
		{"handed to a function value", "xs", "fn(xs)", "xs is handed to what is not a function of the module"},
		{"handed to an interface", "xs", "var i I\n\ti.Take(xs)", "xs is handed to a method of an interface"},
		{"handed out of the module", "xs", "sort.Ints(xs)", "xs is handed to Ints, which is not a function of the module"},
		{"boxed", "xs", "fmt.Println(xs)", "xs is handed to Println, which is not a function of the module"},
		{"a pointer handed to a function that writes", "p", "ptr(p)", "p is held by q, which is written"},
		{"handed to a method expression as its receiver", "p", "(*S).Put(p, 1)", "p is handed to Put, called as a method expression"},
		{"handed to a method expression", "xs", "S.Take(S{}, xs)", "xs is handed to Take, called as a method expression"},
		{"sent", "xs", "c := make(chan []int, 1)\n\tc <- xs", "xs is used other than to be read"},
		{"made of a variable", "ps", "", "the value of ps is not made of constants alone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			read := map[string]string{"xs": "xs[0]", "arr": "arr[0]", "m": "m[\"a\"].N", "p": "p.N", "s": "s.N", "ps": "ps[0].N"}[c.v]
			head := ""
			for _, p := range []string{"fmt", "sort"} {
				// Checking them from source takes a while: only where they
				// are used.
				if strings.Contains(c.stmt, p+".") {
					head = "import \"" + p + "\"\n\n"
				}
			}
			r := lib(t, head+decls+"func Use() {\n\t"+c.stmt+"\n}\n\nfunc F(n int) int { return n + "+read+" }")
			_, rej := r.Read(libPath, "F")
			if rej == nil || !strings.HasPrefix(rej.Reason, "a package variable is not read, but for") || !strings.Contains(rej.Reason, c.why) || !strings.Contains(rej.Reason, "lib/lib.go:") {
				t.Errorf("got %v, want %q", rej, c.why)
			}
		})
	}
}

// What a variable is that is no table whatever its uses are.
func TestAVariableNotWrittenOutOfConstantsIsNotATable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, decl, use, why string }{
		{"no value", "var v int", "v", "v is declared without a value of its own"},
		{"the results of a call", "var v, w = two()\n\nfunc two() (int, int) { return 1, 2 }", "v + w", "v is declared without a value of its own"},
		{"a call", "var v = one()\n\nfunc one() int { return 1 }", "v", "the value of v is not made of constants alone"},
		{"another variable", "var w = 1\n\nvar v = []int{w}", "v[0]", "the value of v is not made of constants alone"},
		{"a string", "var v = \"a\"", "len(v)", "v is a string, which the linker may be told to set"},
		{"a string of a named type", "type T string\n\nvar v T = \"a\"", "len(v)", "v is a string, which the linker may be told to set"},
		{"what is not read", "var v = []float64{1}", "len(v)", "floating point is not read"},
		{"too long", "var v = []int{" + strings.Repeat("1, ", 1025) + "}", "v[0]", "v holds more than 1024 constants"},
		{"too long by its zero values", "var v = []int{2000: 1}", "v[0]", "v holds more than 1024 constants"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, c.decl+"\n\nfunc F(n int) int { return n + "+c.use+" }").Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Reason, c.why) {
				t.Errorf("got %v, want %q", rej, c.why)
			}
		})
	}
	if _, rej := lib(t, "var v = []int{"+strings.Repeat("1, ", 1024)+"}\n\nfunc F(n int) int { return n + v[0] }").Read(libPath, "F"); rej != nil {
		t.Errorf("a table of 1024 constants: %v", rej)
	}
}

// An exported variable is looked at in every package of the module, by what
// each name is there: a local that hides the import is not it.
func TestAnExportedTableIsNotWrittenFromAnotherPackage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, other, why string }{
		{"read", "import \"example.com/m/lib\"\n\nfunc G() int { return lib.A[0] + len(lib.A) }", ""},
		{"written", "import \"example.com/m/lib\"\n\nfunc G() { lib.T[0] = 1 }", "T is written at other/other.go:5"},
		{"written under another name", "import x \"example.com/m/lib\"\n\nfunc G() { x.T = nil }", "T is written at other/other.go:5"},
		{"written by a dot import", "import . \"example.com/m/lib\"\n\nfunc G() { T[0]++ }", "T is written at other/other.go:5"},
		{"handed to a function there", "import \"example.com/m/lib\"\n\nfunc G() { w(lib.T) }\n\nfunc w(q []int) { q[0] = 1 }", "T is held by q, which is written at other/other.go:7"},
		{"handed back to a reader here", "import \"example.com/m/lib\"\n\nfunc G() int { return lib.Sum(lib.T) }", "T is exported and holds a slice"},
		{"handed back to a writer here", "import \"example.com/m/lib\"\n\nfunc G() { lib.Zero(lib.T) }", "T is held by xs, which is written at lib/lib.go:11"},
		{"a local named as the package", "import \"example.com/m/lib\"\n\nfunc G() int {\n\tn := lib.A[0]\n\tlib := struct{ A []int }{[]int{1}}\n\tlib.A[0] = n\n\treturn lib.A[0]\n}", ""},
		{"an array written", "import \"example.com/m/lib\"\n\nfunc G() { lib.A[0] = 1 }", "A is written at other/other.go:5"},
		{"a package that does not check", "import \"example.com/m/lib\"\n\nfunc G() string { return lib.T[0] }", "the package example.com/m/other cannot be read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			read := "T"
			if strings.Contains(c.other, "lib.A") {
				read = "A"
			}
			r := newReader(t, map[string]string{
				"lib/lib.go":     "package lib\n\nvar T = []int{1, 2}\n\nfunc F(n int) int { return n + " + read + "[1] }\n\nvar A = [2]int{1, 2}\n\nfunc Sum(xs []int) int { return xs[0] + xs[1] }\n\nfunc Zero(xs []int) { xs[0] = 0 }\n",
				"other/other.go": "package other\n\n" + c.other + "\n",
			})
			_, rej := r.Read(libPath, "F")
			switch {
			case c.why == "" && rej != nil:
				t.Errorf("not read: %v", rej)
			case c.why != "" && (rej == nil || !strings.Contains(rej.Reason, c.why)):
				t.Errorf("got %v, want %q", rej, c.why)
			}
		})
	}
}

// A local that hides a table is the local, and an element written with its
// index is read where all are constants.
func TestALocalHidesATable(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "var xs = []int{1, 2}\n\nfunc F(n int) int {\n\txs := []int{n}\n\txs[0]++\n\treturn xs[0]\n}"), "F")
	if len(f.Tables) != 0 {
		t.Errorf("read as a table: %+v", f.Tables[0])
	}
	_, rej := lib(t, "func F(n int) int {\n\ta := [...]int{1: n, 0: 2}\n\treturn a[0]\n}").Read(libPath, "F")
	if rej == nil || !strings.Contains(fmt.Sprint(rej), "written with its index is read only where every element is a constant") {
		t.Errorf("got %v", rej)
	}
}

// An exported variable is named by what imports its package, a program that
// does among it, so it is a table only where nothing can be reached through it
// to write.
func TestAnExportedTableHoldsNothingToWriteThrough(t *testing.T) {
	t.Parallel()
	const types = "type N int\n\nfunc (n *N) Inc() { *n++ }\n\ntype V struct{ n int }\n\nfunc (v V) Twice() int { return 2 * v.n }\n\ntype S struct {\n\tA [2]int\n\tName string\n}\n\ntype W struct{ N }\n\ntype L = N\n\ntype H struct{ xs []int }\n\n"
	for _, c := range []struct{ name, decl, use, why string }{
		{"a number", "var T = 3", "T", ""},
		{"an array", "var T = [2][2]int{{1}}", "T[0][0]", ""},
		{"a struct", "var T = S{A: [2]int{1}, Name: \"a\"}", "T.A[0]", ""},
		{"a method with a value receiver", "var T = V{1}", "T.Twice()", ""},
		{"a slice", "var T = []int{1}", "T[0]", "T is exported and holds a slice"},
		{"a map", "var T = map[string]int{}", "len(T)", "T is exported and holds a map"},
		{"a pointer", "var T = &S{}", "T.A[0]", "T is exported and holds a pointer"},
		{"a field that is a slice", "var T = H{}", "len(T.xs)", "T is exported and holds a slice"},
		{"an element that is a pointer", "var T = [1]*S{}", "T[n].A[0]", "T is exported and holds a pointer"},
		{"a pointer method", "var T N = 1", "int(T)", "T is exported and holds a N, which has a method with a pointer receiver"},
		{"a pointer method of an element", "var T = [1]N{1}", "int(T[0])", "holds a N, which has a method"},
		{"a pointer method embedded", "var T = W{1}", "int(T.N)", "holds a N, which has a method"},
		{"a pointer method through an alias", "var T L = 1", "int(T)", "holds a N, which has a method"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, types+c.decl+"\n\nfunc F(n int) int { return n + "+c.use+" }").Read(libPath, "F")
			switch {
			case c.why == "" && rej != nil:
				t.Errorf("not read: %v", rej)
			case c.why != "" && (rej == nil || !strings.Contains(rej.Reason, c.why)):
				t.Errorf("got %v, want %q", rej, c.why)
			}
		})
	}
}

// The constants of a table are counted before its value is built: a few
// written can stand for more zero values than memory holds.
func TestATableIsCountedBeforeItIsBuilt(t *testing.T) {
	t.Parallel()
	const why = "T holds more than 1024 constants"
	for _, c := range []struct{ name, decl string }{
		{"slices of arrays", "var T = [][][64]int{" + strings.Repeat("{4095: {}}, ", 60) + "}"},
		{"a long array", "var T = [1 << 40]int{}"},
		{"arrays of long arrays", "var T = [1 << 31][1 << 31][4]int{}"},
		{"a far index", "var T = []int{1 << 62: 1}"},
		{"structs of arrays", "type A struct{ x, y [1 << 20]int }\n\nvar T = []A{{}}"},
		{"under a key", "var T = map[int][4096]int{1: {}}"},
		{"behind a pointer", "var T = []*[4096]int{{}}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := lib(t, c.decl+"\n\nfunc F(n int) int { _ = T[n]; return n }")
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, rej := r.Read(libPath, "F")
			runtime.ReadMemStats(&after)
			if rej == nil || !strings.Contains(rej.Reason, why) {
				t.Fatalf("got %v, want %q", rej, why)
			}
			// The other tests allocate beside it.
			if used := after.TotalAlloc - before.TotalAlloc; used > 1<<30 {
				t.Errorf("%d bytes were allocated", used)
			}
		})
	}
	if _, rej := lib(t, "var t = [64][16]int{}\n\nfunc F(n int) int { return n + t[n][0] }").Read(libPath, "F"); rej != nil {
		t.Errorf("a table of 1024 zero values: %v", rej)
	}
}

// A literal in a function that writes a few elements is not built where they
// stand for too much.
func TestALiteralIsCountedBeforeItIsBuilt(t *testing.T) {
	t.Parallel()
	for _, lit := range []string{"[][64]int{4095: {}}", "[][64][64]int{" + strings.Repeat("{}, ", 17) + "}"} {
		_, rej := lib(t, "func F(n int) int { return n + len("+lit+") }").Read(libPath, "F")
		if rej == nil || !strings.Contains(rej.Reason, "stands for more than 65536 values") {
			t.Errorf("%s: got %v", lit, rej)
		}
	}
	rows := "type R struct{ A, B, C, D, E, F, G, H, I, J int }\n\nfunc F(n int) int { return n + len([]R{" + strings.Repeat("{A: 1}, ", 410) + "}) }"
	if _, rej := lib(t, rows).Read(libPath, "F"); rej != nil {
		t.Errorf("410 rows of ten fields: %v", rej)
	}
	twice := "type S0 struct{ A, B int }\n\n"
	for i := range 22 {
		twice += fmt.Sprintf("type S%d struct{ A, B S%d }\n\n", i+1, i)
	}
	_, rej := lib(t, twice+"func F(n int) int { return n + len(map[string]S22{\"a\": {}}) }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Reason, "a struct of more than 65536 fields in all") {
		t.Errorf("a struct doubled 22 times: got %v", rej)
	}
}

// A struct may hold more fields in all than an array holds elements: an array
// of the most it holds and one field beside it is read.
func TestAStructOfAnArrayAndAFieldIsRead(t *testing.T) {
	t.Parallel()
	const src = "type S struct {\n\tW int\n\tC [64][64]bool\n}\n\nfunc F(s S) int { return s.W }"
	if _, rej := lib(t, src).Read(libPath, "F"); rej != nil {
		t.Errorf("a struct of 4097 fields: %v", rej)
	}
}

// A literal whose &T is left out is a pointer of its own to what is written.
func TestAPointerLiteralWithItsTypeLeftOut(t *testing.T) {
	t.Parallel()
	const decls = "type Q struct{ v, w int }\n\n"
	for _, c := range []struct{ name, src string }{
		{"a slice", "var t = []*Q{{1, 2}, {w: 3}, {}}\n\nfunc F(n int) int { return n + t[0].v }"},
		{"with its index", "var t = []*Q{2: {v: 1}}\n\nfunc F(n int) int { return n + t[2].v }"},
		{"an array", "var t = [2]*Q{{v: 1}}\n\nfunc F(n int) int { return n + t[0].v }"},
		{"a map", "var t = map[string]*Q{\"a\": {v: 3}, \"b\": {1, 2}}\n\nfunc F(n int) int { return n + t[\"a\"].v }"},
		{"in a function", "func F(n int) int { return []*Q{{v: n}, {1, n}}[1].w + map[string]*Q{\"a\": {v: n}}[\"a\"].v }"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			mustRead(t, lib(t, decls+c.src), "F")
		})
	}
}

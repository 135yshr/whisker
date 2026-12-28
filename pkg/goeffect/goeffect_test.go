package goeffect_test

import (
	"go/importer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goeffect"
)

// std reads the standard library once for all the tests.
var std = importer.ForCompiler(token.NewFileSet(), "source", nil)

// analyzer judges a module m of one package for each of files, by the path of
// the package after m/ and its source.
func analyzer(t *testing.T, files map[string]string) *goeffect.Analyzer {
	t.Helper()
	dir := t.TempDir()
	pkgs := map[string]goeffect.Package{}
	for name, src := range files {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f.go"), []byte("package "+name+"\n"+src), 0o644); err != nil {
			t.Fatal(err)
		}
		pkgs["m/"+name] = goeffect.Package{Dir: d, Files: []string{"f.go"}, Shown: name}
	}
	return goeffect.New(goeffect.Config{
		Packages: func() (map[string]goeffect.Package, error) { return pkgs, nil },
		Import:   func(path string) (*types.Package, error) { return std.Import(path) },
		GOARCH:   "amd64",
	})
}

// TestNoEffect holds the functions F that do nothing but give a result.
func TestNoEffect(t *testing.T) {
	for name, src := range map[string]string{
		"loops and locals": `func F(s string) int { n := 0; for i := len(s) - 1; i >= 0; i -= 2 { n += int(s[i]) }; return n }`,
		"a table read": `var table = [][2]rune{{'a', 'z'}}
func F(r rune) bool { for _, e := range table { if r >= e[0] && r <= e[1] { return true } }; return false }`,
		"a map read":            `var names = map[string]int{"a": 1}` + "\n" + `func F(s string) int { return names[s] }`,
		"a map filled at init":  "var names = map[int]int{}\nfunc init() { for i := range 3 { names[i] = i } }\nfunc F(n int) int { return names[n] }",
		"a local slice changed": `func F(s string) string { b := []byte(s); for i := range b { b[i] ^= 1 }; b = append(b, 'x'); return string(b) }`,
		"a local slice changed by a callee, where no argument leads to one": `func rev(b []byte) { for i := range b { b[i] = b[len(b)-1-i] } }
func F(s string) string { b := []byte(s); rev(b); return string(b) }`,
		"a struct filled through a pointer": `type st struct { n int; out []int }
func (s *st) add(i int) { s.n++; s.out = append(s.out, i) }
func F(n int) int { var s st; for i := range n { s.add(i) }; return len(s.out) }`,
		"a builder": `import "strings"
func F(s string) string { var b strings.Builder; b.WriteString(s); b.WriteByte('x'); return b.String() }`,
		"a buffer handed on": `import ("bytes"; "fmt"; "io")
func put(w io.Writer, s string) { fmt.Fprintf(w, "%s!", s) }
func F(s string) string { b := &bytes.Buffer{}; put(b, s); return b.String() }`,
		"a formatted error": `import ("errors"; "fmt")
var ErrBad = errors.New("bad")
type E struct{ n int }
func (e *E) Error() string { return "e" }
func F(n int) error { if n > 3 { return &E{n} }; return fmt.Errorf("n is %d: %w", n, ErrBad) }`,
		"function values": `import "strings"
func up(r rune) rune { return r + 1 }
func each(s string, f func(rune) rune) string { return strings.Map(f, s) }
func F(s string) string { n := 'a'; return each(s, up) + each(s, func(r rune) rune { n++; return n }) }`,
		"an interface of its own": `type shape interface{ area() int }
type sq struct{ n int }
func (s sq) area() int { return s.n * s.n }
func F(n int) int { var s shape = sq{n}; return s.area() }`,
		"a regular expression": `import "regexp"
var re = regexp.MustCompile("a+")
func F(s string) bool { return re.MatchString(s) }`,
		"a local text changed through a pointer, beside a regular expression": `import "regexp"
var re = regexp.MustCompile("a+")
func cut(s *string) { *s = (*s)[1:] }
func F(s string) bool { cut(&s); return re.MatchString(s) }`,
		"a sort of its own": `import "sort"
func F(s string) string { b := []rune(s); sort.Slice(b, func(i, j int) bool { return b[i] < b[j] }); return string(b) }`,
		"a function kept in a variable": `var fold = func(r rune) rune { return r | 32 }
func F(r rune) rune { return fold(r) }`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, eff := analyzer(t, map[string]string{"lib": src}).Func("m/lib", "F"); eff != nil {
				t.Errorf("refused: %v", eff)
			}
		})
	}
}

// TestEffect holds the functions F that may do more, and why each is refused.
func TestEffect(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"a clock":                    {`import "time"` + "\nfunc F() int64 { return time.Now().Unix() }", "lib/f.go:3: it calls time.Now"},
		"the environment":            {`import "os"` + "\nfunc F() string { return os.Getenv(\"A\") }", "os.Getenv"},
		"through a callee":           {`import "os"` + "\nfunc g() string { return os.Args[0] }\nfunc F() string { return g() }", "lib/f.go:3: it uses os.Args"},
		"a random number":            {`import "math/rand"` + "\nfunc F() int { return rand.Int() }", "rand.Int"},
		"a function as a value":      {`import "os"` + "\nfunc F() string { f := os.Getenv; return f(\"A\") }", "os.Getenv"},
		"a counter":                  {"var n int\nfunc F() int { n++; return n }", "package variable n"},
		"a cache":                    {"var cache = map[int]int{}\nfunc F(n int) int { cache[n] = n; return cache[n] }", "package variable cache"},
		"a cache another fills":      {"var cache = map[int]int{}\nfunc Set(n int) { cache[n] = n }\nfunc F(n int) int { return cache[n] }", "lib/f.go:3 changes it"},
		"a cache under another name": {"var cache = map[int]int{}\nfunc F(n int) int { c := cache; c[n]++; return c[n] }", "it changes a map[int]int"},
		"a table given to a callee that changes it":     {"var table = []int{1, 2}\nfunc set(xs []int) { xs[0]++ }\nfunc F() int { set(table); return table[0] }", "lib/f.go:3: it changes a int"},
		"a part of a table":                             {"type e struct{ n int }\nvar table = []e{{1}}\nfunc set(p *e) { p.n++ }\nfunc F() int { xs := table; set(&xs[0]); return xs[0].n }", "it changes a lib.e"},
		"an array seen as a slice":                      {"var table = [][2]int{{1, 2}}\nfunc set(p []int) { p[0]++ }\nfunc F() int { xs := table; set(xs[0][:]); return xs[0][0] }", "it changes a int"},
		"a number in a table":                           {"type e struct{ n int }\nvar table = []e{{1}}\nfunc set(p *int) { *p++ }\nfunc F() int { xs := table; set(&xs[0].n); return xs[0].n }", "it changes a int"},
		"an argument":                                   {"func F(xs []int) int { xs[0] = 1; return xs[0] }", "it changes a int"},
		"an argument, appended to":                      {"func F(xs []int) []int { return append(xs[:0], 1) }", "it changes a int"},
		"what an argument points at":                    {"type T struct{ n int }\nfunc F(t *T) int { t.n++; return t.n }", "it changes a lib.T"},
		"a buffer in a variable":                        {"import \"bytes\"\nvar b = &bytes.Buffer{}\nfunc F() int { c := b; c.WriteByte(1); return b.Len() }", "it changes a bytes.Buffer"},
		"a writer in a variable":                        {"import (\"bytes\"; \"io\")\nvar b = &bytes.Buffer{}\nfunc F() int { var w io.Writer = b; w.Write(nil); return b.Len() }", "outlives the call"},
		"a map's order":                                 {"func F(n int) int { m := map[int]int{1: 1, 2: 2}; for k := range m { return k }; return 0 }", "ranges over a map"},
		"the order of maps.Keys":                        {"import \"maps\"\nfunc F(n int) int { for k := range maps.Keys(map[int]int{1: 1, 2: 2}) { return k }; return 0 }", "maps.Keys"},
		"a goroutine":                                   {"func F() int { go func() {}(); return 1 }", "goroutine"},
		"a channel":                                     {"func F() int { c := make(chan int, 1); c <- 1; return <-c }", "channel"},
		"a print":                                       {"func F() int { println(1); return 1 }", "prints"},
		"an address written":                            {"import \"fmt\"\ntype T struct{ n *int }\nfunc F(n int) string { return fmt.Sprintf(\"%v\", T{&n}) }", "may write an address"},
		"an address by %p":                              {"import \"fmt\"\nfunc F(n int) string { return fmt.Sprintf(\"%p\", []int{n}) }", "may write an address"},
		"a value of any type":                           {"import \"fmt\"\nfunc g(v any) string { return fmt.Sprint(v) }\nfunc F(n int) string { return g(&n) }", "fmt.Sprint"},
		"unsafe":                                        {"import \"unsafe\"\nfunc F(s string) int { return int(*unsafe.StringData(s)) }", "unsafe"},
		"a String that counts":                          {"import \"fmt\"\nvar n int\ntype T struct{ i int }\nfunc (T) String() string { n++; return \"\" }\nfunc F(i int) string { return fmt.Sprint(T{i}) }", "package variable n"},
		"an Error reached through error":                {"import \"fmt\"\nvar n int\ntype T struct{}\nfunc (*T) Error() string { n++; return \"\" }\nfunc g() error { return &T{} }\nfunc F() string { return fmt.Sprint(g()) }", "package variable n"},
		"a method of an interface that counts":          {"var n int\ntype I interface{ m() int }\ntype T struct{}\nfunc (T) m() int { n++; return n }\nfunc F() int { var i I = T{}; return i.m() }", "package variable n"},
		"a function in a table that counts":             {"var n int\nvar fs = []func() int{func() int { n++; return n }}\nfunc F() int { return fs[0]() }", "package variable n"},
		"a function that keeps a count":                 {"func mk() func() int { n := 0; return func() int { n++; return n } }\nvar next = mk()\nfunc F() int { return next() }", "may keep something between calls"},
		"a function made at init":                       {"var next func() int\nfunc init() { n := 0; next = func() int { n++; return n } }\nfunc F() int { return next() }", "may keep something between calls"},
		"a function given":                              {"func F(f func() int) int { return f() }", "it takes a value of func() int"},
		"an interface given":                            {"import \"io\"\nfunc F(r io.Reader) int { return 1 }", "it takes a value of io.Reader"},
		"a function given back":                         {"func F() func() int { n := 0; return func() int { n++; return n } }", "it gives a function"},
		"a variable computed from the environment":      {"import \"os\"\nvar home = os.Getenv(\"HOME\")\nfunc F() string { return home }", "os.Getenv"},
		"a variable an init reads from the environment": {"import \"os\"\nvar home string\nfunc init() { home = os.Getenv(\"HOME\") }\nfunc F() string { return home }", "os.Getenv"},
		"a lock":              {"import \"sync\"\nvar mu sync.Mutex\nfunc F() int { mu.Lock(); return 1 }", "sync.Mutex.Lock"},
		"no body":             {"func F() int", "not written in Go"},
		"a link":              {"import _ \"unsafe\"\n//go:linkname g runtime.nanotime\nfunc g() int64\nfunc F() int64 { return g() }", "linkname"},
		"type parameters":     {"func F[T any](x T) T { return x }", "type parameters"},
		"the local time zone": {"import \"time\"\nfunc F() string { return time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local).Format(\"x\") }", "time.Local"},
		"no such function":    {"func G() {}", "no function F"},
	} {
		t.Run(name, func(t *testing.T) {
			_, eff := analyzer(t, map[string]string{"lib": c.src}).Func("m/lib", "F")
			if eff == nil {
				t.Fatal("answered free of effects")
			}
			if !strings.Contains(eff.Error(), c.want) {
				t.Errorf("got %q, want it to say %q", eff, c.want)
			}
		})
	}
}

// TestAcrossPackages follows a call, a type and an interface into another
// package of the build.
func TestAcrossPackages(t *testing.T) {
	a := analyzer(t, map[string]string{
		"lib": `import "m/dep"
func F(n int) int { return dep.New(n).Get() }
func G(n int) int { return dep.Count(n) }
func H(n int) string { return dep.Show(T{}) }
type T struct{}
var shown int
func (T) Name(dep.Box) string { shown++; return "" }`,
		"dep": `type Box struct{ n int }
type Namer interface{ Name(Box) string }
func New(n int) *Box { return &Box{n} }
func (b *Box) Get() int { return b.n }
var total int
func Count(n int) int { total += n; return total }
func Show(n Namer) string { return n.Name(Box{}) }`,
	})
	if _, eff := a.Func("m/lib", "F"); eff != nil {
		t.Errorf("F: %v", eff)
	}
	if _, eff := a.Func("m/lib", "G"); eff == nil || !strings.HasPrefix(eff.Error(), "dep/f.go:7: ") {
		t.Errorf("G: got %v", eff)
	}
	if _, eff := a.Func("m/lib", "H"); eff == nil || !strings.Contains(eff.Error(), "shown") {
		t.Errorf("H: got %v", eff)
	}
}

func TestMethods(t *testing.T) {
	a := analyzer(t, map[string]string{"lib": `type base struct{ n int }
func (b base) Twice() int { return b.n * 2 }
func (b *base) Inc() { b.n++ }
type T struct{ base }`})
	if _, eff := a.Func("m/lib", "T.Twice"); eff != nil {
		t.Error(eff)
	}
	if _, eff := a.Func("m/lib", "T.Inc"); eff == nil {
		t.Error("T.Inc changes its receiver")
	}
}

func TestLiterals(t *testing.T) {
	a := analyzer(t, map[string]string{"lib": `var sep = "::"
func g(r rune) bool { return r == 'x' || r > 0x3000 }
func other() string { return "unused" }
func F(s string) bool { return s == "a\tb" || s == sep || g(rune(s[0])) }`})
	j, eff := a.Func("m/lib", "F")
	if eff != nil {
		t.Fatal(eff)
	}
	if !slices.Equal(j.Strings, []string{"::", "a\tb"}) || !slices.Equal(j.Runes, []rune{'x'}) || !slices.Equal(j.Ints, []int64{0, 0x3000}) {
		t.Errorf("got %q %q %v", j.Strings, j.Runes, j.Ints)
	}
}

func TestInit(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"tables":             {"var n = build()\nvar all = map[int]int{}\nfunc build() []int { return make([]int, 3) }\nfunc init() { fill() }\nfunc fill() { all[1] = 2; n[0]++ }", ""},
		"a range over a map": {"var m = map[int]int{1: 2}\nvar n = back(m)\nfunc back(m map[int]int) map[int]int { o := map[int]int{}; for k, v := range m { o[v] = k }; return o }", ""},
		"a file":             {"import \"os\"\nvar f, _ = os.Open(\"x\")", "os.Open"},
		"a start":            {"func init() { go func() {}() }", "goroutine"},
		"another's variable": {"import \"os\"\nfunc init() { os.Args = nil }", "changes the variable os.Args"},
	} {
		t.Run(name, func(t *testing.T) {
			eff := analyzer(t, map[string]string{"lib": c.src}).Init("m/lib")
			switch {
			case c.want == "" && eff != nil:
				t.Error(eff)
			case c.want != "" && (eff == nil || !strings.Contains(eff.Error(), c.want)):
				t.Errorf("got %v, want it to say %q", eff, c.want)
			}
		})
	}
}

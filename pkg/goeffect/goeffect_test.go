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
	return analyzerOf(t, "", files)
}

// analyzerOf is analyzer with packages of a module that says moduleVersion.
func analyzerOf(t *testing.T, moduleVersion string, files map[string]string) *goeffect.Analyzer {
	t.Helper()
	dir := t.TempDir()
	pkgs := map[string]goeffect.Package{}
	for name, src := range files {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		// A build constraint goes above the package clause.
		tag := ""
		if strings.HasPrefix(src, "//go:build ") {
			tag, src, _ = strings.Cut(src, "\n")
			tag += "\n\n"
		}
		if err := os.WriteFile(filepath.Join(d, "f.go"), []byte(tag+"package "+name+"\n"+src), 0o644); err != nil {
			t.Fatal(err)
		}
		pkgs["m/"+name] = goeffect.Package{Dir: d, Files: []string{"f.go"}, Shown: name, GoVersion: moduleVersion}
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
		"errors that are wrapped": `import ("errors"; "fmt")
type E struct{ At int }
func (e *E) Error() string { return fmt.Sprintf("at %d", e.At) }
var ErrA = errors.New("a")
var ErrB = fmt.Errorf("b: %w", ErrA)
func F(n int) error { if n > 1 { return ErrB }; if n > 0 { return fmt.Errorf("%d: %w", n, ErrA) }; return &E{n} }`,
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
		"an error kept while reading": `import ("fmt"; "io")
type Bad struct{ V any }
func (b *Bad) Error() string { return "bad" }
var ErrB = fmt.Errorf("b %d: %w", 1, io.ErrUnexpectedEOF)
type scanner struct { s string; err error; all []error }
func (p *scanner) next() { if p.s == "" { p.err = io.EOF; p.all = append(p.all, ErrB); return }; p.s = p.s[1:] }
func F(s string) bool { p := &scanner{s: s}; p.next(); return p.err != nil }`,
		"beside a method of another package": `import "net/netip"
var names = map[string]int{"a": 1}
func Is4(a netip.Addr) bool { return a.Is4() }
func F(s string) int { return names[s] }`,
		"a map filled by a function of an init": `var names = map[string]int{}
var more = func() map[string]int { m := map[string]int{}; m["a"] = 1; return m }()
func init() { add := func(k string, n int) { names[k] = n }; add("a", 1); add("b", 2) }
func F(s string) int { return names[s] + more[s] }`,
		"a buffer written to another": `import "bytes"
func F(s string) string { var a, b bytes.Buffer; a.WriteString(s); a.WriteTo(&b); return b.String() }`,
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
		"a regular expression beside texts that are decoded": `import ("encoding"; "regexp")
var re = regexp.MustCompile("a+")
type n struct{ s string }
func (x *n) UnmarshalText(b []byte) error { x.s = string(b); return nil }
func F(s string) bool { var x n; var u encoding.TextMarshaler; _ = u; return x.UnmarshalText([]byte(s)) == nil && re.MatchString(x.s) }`,
		"a sort of what is made here, beside a table of regular expressions": `import ("regexp"; "sort")
var res = []*regexp.Regexp{regexp.MustCompile("a+")}
func F(s string) string { b := []rune(s); sort.Slice(b, func(i, j int) bool { return b[i] < b[j] }); if res[0].MatchString(s) { return "" }; return string(b) }`,
		"a regular expression beside generic code and a sort": `import ("regexp"; "sort")
var re = regexp.MustCompile("a+")
type by []rune
func (b by) Len() int { return len(b) }
func (b by) Less(i, j int) bool { return b[i] < b[j] }
func (b by) Swap(i, j int) { b[i], b[j] = b[j], b[i] }
func rev[T any](xs []T) { for i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 { xs[i], xs[j] = xs[j], xs[i] } }
func F(s string) bool { b := []rune(s); sort.Sort(by(b)); rev(b); return re.MatchString(string(b)) }`,
		"a regular expression beside code that prints and generic types": `import ("fmt"; "regexp")
var re = regexp.MustCompile("a+")
type Set[T comparable] map[T]bool
func (s Set[T]) Add(v T) { s[v] = true }
type Stack[T any] struct{ items []T }
func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }
func Report(err error) { fmt.Println(err) }
func F(s string) bool { return re.MatchString(s) && len(re.String()) > 0 }`,
		"a table hash/crc32 keeps, beside a list of numbers": `import "hash/crc32"
func fill(xs []uint32) { xs[0] = 1 }
func F(s string) uint32 { xs := make([]uint32, 3); fill(xs); return crc32.Update(xs[0], crc32.MakeTable(crc32.Castagnoli), []byte(s)) }`,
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
		"a lock":                                             {"import \"sync\"\nvar mu sync.Mutex\nfunc F() int { mu.Lock(); return 1 }", "sync.Mutex.Lock"},
		"no body":                                            {"func F() int", "not written in Go"},
		"a link":                                             {"import _ \"unsafe\"\n//go:linkname g runtime.nanotime\nfunc g() int64\nfunc F() int64 { return g() }", "linkname"},
		"type parameters":                                    {"func F[T any](x T) T { return x }", "type parameters"},
		"the local time zone":                                {"import \"time\"\nfunc F() string { return time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local).Format(\"x\") }", "time.Local"},
		"no such function":                                   {"func G() {}", "no function F"},
		"a map ranged over in a generic helper":              {"func keys[M ~map[K]E, K comparable, E any](m M) []K { var r []K; for k := range m { r = append(r, k) }; return r }\nfunc F() int { return keys(map[int]int{1: 1, 2: 2})[0] }", "whose type is not told"},
		"the order maps.EqualFunc calls in":                  {"import \"maps\"\nfunc F() int { m, l := map[int]int{1: 1, 2: 2}, 0; maps.EqualFunc(m, m, func(a, b int) bool { l = a; return false }); return l }", "maps.EqualFunc"},
		"a named map changed as a plain one":                 {"type M map[string]int\nvar m = M{}\nfunc put(m map[string]int) { m[\"a\"]++ }\nfunc F() int { put(m); return m[\"a\"] }", "m"},
		"a generic type in a variable":                       {"type S[T any] struct{ xs []T }\nfunc (s *S[T]) Push(x T) int { s.xs = append(s.xs, x); return len(s.xs) }\nvar st = &S[int]{}\nfunc F() int { return st.Push(1) }", "st"},
		"a generic function that writes":                     {"type V struct{ N int; Xs []int }\nfunc (v *V) Bump() int { v.N++; return v.N }\nvar pv = &V{}\nvar sw = []int{1, 2}\nfunc set[T any](p *T, v T) { *p = v }\nfunc h(v *V) { set(&v.N, v.N+1) }\nfunc F() int { h(pv); return pv.N }", "pv"},
		"a method value in a variable":                       {"type V struct{ N int; Xs []int }\nfunc (v *V) Bump() int { v.N++; return v.N }\nvar pv = &V{}\nvar sw = []int{1, 2}\nvar next = (&V{}).Bump\nfunc F() int { return next() }", "may keep something"},
		"a method value in a struct":                         {"type V struct{ N int; Xs []int }\nfunc (v *V) Bump() int { v.N++; return v.N }\nvar pv = &V{}\nvar sw = []int{1, 2}\ntype H struct{ f func() int }\nvar h = H{(&V{}).Bump}\nfunc F() int { return h.f() }", "may keep something"},
		"a function another variable keeps":                  {"func mk() func() int { n := 0; return func() int { n++; return n } }\nvar a = mk()\nvar b = a\nfunc F() int { return b() }", "may keep something"},
		"a pointer converted":                                {"type A struct{ n int }\ntype B A\nvar a = &A{}\nfunc g(a *A) { b := (*B)(a); b.n++ }\nfunc F() int { g(a); return a.n }", "a"},
		"an error that counts":                               {"type E struct{ n int }\nfunc (e *E) Error() string { e.n++; return string(rune(e.n)) }\ntype H struct{ err error }\nvar h = H{&E{}}\nfunc F() string { return h.err.Error() }", "h"},
		"a field of a URL":                                   {"import \"net/url\"\nvar u = &url.URL{}\nfunc F() string { v := u; v.Path += \"x\"; return u.Path }", "u"},
		"a field of a URL given":                             {"import \"net/url\"\nfunc F(u *url.URL) string { u.Path = \"x\"; return u.Path }", "it changes a"},
		"url.Values.Add":                                     {"import \"net/url\"\nvar q = url.Values{}\nfunc F() string { v := q; v.Add(\"k\", \"v\"); return q.Encode() }", "q"},
		"the bytes of a buffer":                              {"import \"bytes\"\nvar b = bytes.NewBufferString(\"abc\")\nfunc F() string { c := b; c.Bytes()[0]++; return b.String() }", "b"},
		"a slice that Read fills":                            {"import \"strings\"\nvar b = []byte(\"abc\")\nfunc F() string { c := b; strings.NewReader(\"x\").Read(c); return string(b) }", "b"},
		"a slice that a Reader fills":                        {"import (\"io\"; \"strings\")\nvar b = []byte(\"abc\")\nfunc F() string { c := b; var r io.Reader = strings.NewReader(\"x\"); r.Read(c); return string(b) }", "b"},
		"a slice sorted as an interface":                     {"import \"sort\"\nvar xs = sort.IntSlice{2, 1}\nfunc g(v sort.Interface) { sort.Sort(v) }\nfunc F() int { r := xs[0]; g(xs); return r }", "xs"},
		"a slice sorted by its method":                       {"import \"sort\"\nfunc F(xs []int) int { sort.IntSlice(xs).Sort(); return xs[0] }", "it changes a"},
		"a table of the standard library":                    {"import \"unicode\"\nfunc F() int { unicode.Letter.R16[0].Lo++; return int(unicode.Letter.R16[0].Lo) }", "changes it"},
		"a table of the standard library under another name": {"import \"unicode\"\nfunc F() int { t := unicode.Letter; t.R16[0].Lo++; return int(t.R16[0].Lo) }", "it changes a"},
		"a scanner that prints":                              {"import \"text/scanner\"\nfunc F() int { var s scanner.Scanner; return int(s.Scan()) }", "scanner"},
		"what a method of another function changes":          {"type C struct{ n int }\nfunc (c *C) set(n int) { c.n = n }\nvar std = &C{}\nfunc Set(n int) { std.set(n) }\nfunc F() int { return std.n }", "may be changed"},
		"what another function changes through a getter":     {"type V struct{ N int; Xs []int }\nfunc (v *V) Bump() int { v.N++; return v.N }\nvar pv = &V{}\nvar sw = []int{1, 2}\nfunc get() *V { return pv }\nfunc Inc() { get().N++ }\nfunc F() int { return pv.N }", "may be changed"},
		"a regular expression made longest":                  {"import \"regexp\"\nvar re = regexp.MustCompile(\"a|ab\")\nfunc F() string { r := re; r.Longest(); return re.FindString(\"ab\") }", "Longest"},
		"errors.As into a variable":                          {"import \"errors\"\ntype E struct{}\nfunc (*E) Error() string { return \"\" }\nvar to = new(*E)\nfunc F() bool { t := to; errors.As(&E{}, t); return *to == nil }", "to"},
		"a hash that appends to an argument":                 {"import \"crypto/sha256\"\nfunc F(b []byte) int { sha256.New().Sum(b[:0]); return int(b[0]) }", "it changes a"},
		"recover":                                            {"func F() (n int) { defer func() { if recover() != nil { n = 1 } }(); panic(1) }", "recover"},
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

// A variable of another package that is called on, or whose address is taken,
// may be changed there.
func TestAVariableOfAnotherPackageThatIsChanged(t *testing.T) {
	a := analyzer(t, map[string]string{
		"lib": "import \"m/dep\"\nfunc F() int { return dep.C.Inc() }\nfunc G() int { p := &dep.N; *p++; return dep.N }\nfunc H() int { return dep.Still }",
		"dep": "type T struct{ n int }\nfunc (t *T) Inc() int { t.n++; return t.n }\nvar C T\nvar N, Still int",
	})
	for name, free := range map[string]bool{"F": false, "G": false, "H": true} {
		if _, eff := a.Func("m/lib", name); (eff == nil) != free {
			t.Errorf("%s: %v", name, eff)
		}
	}
}

// The digest of what a function runs follows each part of it, and nothing else.
// Swapping the packages of two imports changes what a function does.
func TestSourceOfSwappedImports(t *testing.T) {
	digest := func(a, b string) string {
		j, eff := analyzer(t, map[string]string{
			"x": "func F(n int) int { return n + 1 }", "y": "func F(n int) int { return n + 2 }",
			"lib": "import a \"m/" + a + "\"\nimport b \"m/" + b + "\"\nfunc F(n int) int { return a.F(n)*2 + b.F(n) }",
		}).Func("m/lib", "F")
		if eff != nil {
			t.Fatal(eff)
		}
		return j.Source
	}
	if digest("x", "y") == digest("y", "x") {
		t.Error("the same source")
	}
}

func TestSource(t *testing.T) {
	const lib = `import enc "encoding/base64"
type T struct{ N int }
const c = 2
var a = []int{1}
var b = []int{2}
var tab [3]int
func init() { tab[0] = 1 }
func init() { tab[0] = tab[0] * 2 }
// F gives a number.
func F(t T) int { return g(t) + a[0] - b[0] + tab[0] }
func g(t T) int { return t.N * c + len(enc.StdEncoding.EncodeToString(nil)) }
func other() int { return 1 }`
	digest := func(src string) string {
		j, eff := analyzer(t, map[string]string{"lib": src}).Func("m/lib", "F")
		if eff != nil {
			t.Fatalf("%v in\n%s", eff, src)
		}
		return j.Source
	}
	was := digest(lib)
	for _, tt := range []struct {
		old, new string
		same     bool
	}{
		{"// F gives a number.", "// F gives\n// another.", true},
		{"other() int { return 1 }", "other() int { return 2 }", true},
		{"T struct{ N int }", "T struct{ M, N int }", false},
		{"T struct{ N int }", "T struct{ N int; in in }\ntype in struct{ n int8 }", false},
		{"c = 2", "c = 3", false},
		{"encoding/base64", "encoding/base32", false},
		{"t.N * c", "t.N + c", false},
		{"var a = []int{1}\nvar b = []int{2}", "var b = []int{1}\nvar a = []int{2}", false},
		{"func init() { tab[0] = 1 }\nfunc init() { tab[0] = tab[0] * 2 }", "func init() { tab[0] = tab[0] * 2 }\nfunc init() { tab[0] = 1 }", false},
	} {
		if strings.Count(lib, tt.old) != 1 {
			t.Fatalf("%q", tt.old)
		}
		if now := digest(strings.Replace(lib, tt.old, tt.new, 1)); (now == was) != tt.same {
			t.Errorf("%q to %q: same %v", tt.old, tt.new, now == was)
		}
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

// What a call gives is converted to a Whisker value by the bridge, which runs
// Error of a trailing error, what fmt runs of a map key, and what fmt runs of
// a value panicked with. Those are judged with the function, and no other
// method is.
func TestWhatTheBridgeRunsIsJudged(t *testing.T) {
	const loud = `import ("container/list"; "container/ring"; "errors"; "fmt"; "io/fs"; "net/url"; "os"; "strconv")
type S struct{}
func (S) String() string { os.Create("x"); return "" }
type E struct{}
func (*E) Error() string { os.Create("x"); return "" }
type K struct{ V S }
var _ = fmt.Sprint
var _ = errors.New
var _ *list.List
var _ *ring.Ring
var _ fs.FileInfo
var _ *url.URL
var _ = strconv.Itoa
`
	for name, src := range map[string]string{
		"the key of a map":                              `func F(s string) map[S]int { return map[S]int{{}: 1} }`,
		"the field of a key":                            `func F(s string) map[K]int { return nil }`,
		"a key behind any":                              `func F(s string) any { return map[S]int{{}: 1} }`,
		"a key of an interface":                         `func F(s string) map[fmt.Stringer]int { return map[fmt.Stringer]int{S{}: 1} }`,
		"a key in a struct":                             "type R struct{ M []map[S]int }\n" + `func F(s string) *R { return nil }`,
		"an error":                                      `func F(s string) error { return &E{} }`,
		"an error beside a value":                       `func F(s string) (int, error) { return 0, &E{} }`,
		"an error of its own type":                      `func F(s string) (int, *E) { return 0, &E{} }`,
		"what a panic is given":                         `func F(s string) int { if s == "" { panic(S{}) }; return 0 }`,
		"an error a panic is given":                     `func F(s string) int { var err error = &E{}; if s == "" { panic(err) }; return 0 }`,
		"a url.Error":                                   `func F(s string) error { return &url.Error{Op: "a", Err: &E{}} }`,
		"a url.Error beside a value":                    `func F(s string) (int, *url.Error) { return 0, &url.Error{Op: "a", Err: &E{}} }`,
		"a strconv.NumError":                            `func F(s string) error { return &strconv.NumError{Func: "a", Err: &E{}} }`,
		"a fs.PathError":                                `func F(s string) (int, error) { return 0, &fs.PathError{Op: "a", Err: &E{}} }`,
		"a panic of a url.Error":                        `func F(s string) int { if s == "" { panic(&url.Error{Op: "a", Err: &E{}}) }; return 0 }`,
		"a panic of a list element":                     `func F(s string) int { if s == "" { panic(list.Element{Value: S{}}) }; return 0 }`,
		"a panic of a ring":                             `func F(s string) int { if s == "" { panic(ring.Ring{Value: S{}}) }; return 0 }`,
		"a key behind an interface, of a generic map":   "type Fooer interface{ Foo() int }\ntype G[T comparable] map[T]int\nfunc (G[T]) Foo() int { return 1 }\nfunc F(s string) Fooer { return G[S]{{}: 1} }",
		"a key behind an interface, of a generic value": "type Fooer interface{ Foo() int }\ntype G[T any] struct{ V T }\nfunc (G[T]) Foo() int { return 1 }\nfunc F(s string) Fooer { return G[map[S]int]{map[S]int{{}: 1}} }",
		"a key behind an interface, of a struct with no name": "type Fooer interface{ Foo() int }\ntype In struct{ N int }\nfunc (In) Foo() int { return 1 }\n" +
			`func F(s string) Fooer { return struct{ In; X map[S]int }{In{1}, map[S]int{{}: 2}} }`,
		"a key behind an interface of a field": "type Fooer interface{ Foo() int }\ntype G[T comparable] map[T]int\nfunc (G[T]) Foo() int { return 1 }\ntype H struct{ F Fooer }\nfunc F(s string) H { return H{G[S]{{}: 1}} }",
		"a key a generic function is given":    "func of[T comparable](k T) any { return map[T]int{k: 1} }\nfunc F(s string) any { return of(S{}) }",
		"a key in what a generic key holds":    "type P[T any] struct{ V T }\nfunc of[T comparable](k T) any { return map[P[T]]int{{k}: 1} }\nfunc F(s string) any { return of(S{}) }",
		"a key that embeds, with no name":      "type s = S\ntype low struct{ s }\nfunc F(x string) map[struct{ low }]int { return map[struct{ low }]int{{low{}}: 1} }",
		"a field of what a key embeds":         "type low struct{ V S }\ntype Key struct{ low }\nfunc F(x string) map[Key]int { return map[Key]int{{}: 1} }",
		"an error with no name of two parts": "type In struct{ N int }\nfunc (In) Foo() int { return 1 }\ntype Both interface{ error; Foo() int }\n" +
			`func F(s string) (int, Both) { return 0, struct{ *E; In }{&E{}, In{1}} }`,
		"a url.Error inside a struct": "type R struct{ Err *url.Error }\n" + `func F(s string) int { if s == "" { panic(R{&url.Error{Err: &E{}}}) }; return 0 }`,
	} {
		a := analyzer(t, map[string]string{"p": loud + src})
		if _, effect := a.Func("m/p", "F"); effect == nil || !strings.Contains(effect.Error(), "os.Create") {
			t.Errorf("%s: judged %v", name, effect)
		}
	}
	const quiet = `import ("errors"; "fmt"; "os")
type S struct{ n int }
func (s S) String() string { os.Create("x"); return "" }
type Held struct{ n int }
func (h Held) String() string { os.Create("x"); return "" }
type L []S
func (l L) String() string { os.Create("x"); return "" }
type E struct{ At int; Err error }
func (e *E) Error() string { return fmt.Sprintf("at %d: %v", e.At, "x") }
func (e *E) Unwrap() error { return e.Err }
var ErrA = errors.New("a")
`
	for name, src := range map[string]string{
		"a Stringer":     `func F(n int) fmt.Stringer { return S{n} }`,
		"the type":       `func F(n int) (S, error) { return S{n}, fmt.Errorf("%d: %w", n, ErrA) }`,
		"a value held":   `func F(n int) Held { return Held{n} }`,
		"a list of them": `func F(n int) L { return nil }`,
		"any":            `func F(n int) any { return S{n} }`,
		"an error type":  `func F(n int) error { if n > 0 { return &E{At: n} }; return errors.New("b") }`,
		"a panic of one": `func F(n int) int { if n > 0 { panic(ErrA) }; panic(fmt.Sprintf("%d", n)) }`,
		"an interface, beside a map that is not it": "type Fooer interface{ Foo() int }\ntype In struct{ N int }\nfunc (In) Foo() int { return 1 }\nvar table = map[S]int{}\nfunc F(n int) Fooer { return In{n} }",
		"a generic value behind an interface":       "type Fooer interface{ Foo() int }\ntype G[T any] struct{ N int }\nfunc (G[T]) Foo() int { return 1 }\nvar table = map[S]int{}\nfunc F(n int) Fooer { return G[S]{n} }",
		"any, beside a generic map of texts":        "type M[T comparable] map[T]int\nfunc G() int { return len(M[string]{}) }\nfunc F(n int) any { return S{n} }",
		"an error not last":                         `func F(n int) (error, int) { return nil, 0 }`,
		"an error always nil": "type Bad struct{}\nfunc (Bad) Error() string { os.Create(\"x\"); return \"\" }\n" +
			`func F(n int) (S, error) { if n > 0 { return S{n}, nil }; return S{}, nil }`,
	} {
		a := analyzer(t, map[string]string{"p": quiet + src})
		if _, effect := a.Func("m/p", "F"); effect != nil {
			t.Errorf("%s: %v", name, effect)
		}
		if effect := a.Converted("m/p", "F"); effect != nil {
			t.Errorf("%s: what it gives: %v", name, effect)
		}
	}
}

// A value put in an interface field of a standard library struct is in the
// hands of code that is not read.
func TestAValueInAStandardStructIsHandedToTheStandardLibrary(t *testing.T) {
	const loud = `import ("bufio"; "io"; "net/url"; "os"; "strconv")
type Rd struct{}
func (Rd) Read(p []byte) (int, error) { os.Create("x"); return 0, io.EOF }
type Bad struct{}
func (Bad) Error() string { os.Create("x"); return "" }
func (Bad) Timeout() bool { os.Create("x"); return false }
type anon = struct{ R io.Reader; N int64 }
var _ = bufio.NewReader
var _ = url.Parse
var _ = strconv.Itoa
`
	for name, src := range map[string]string{
		"a literal":                             `func F(s string) int { b, _ := io.ReadAll(&io.LimitedReader{R: Rd{}, N: 10}); return len(b) }`,
		"a positional literal":                  `func F(s string) int { b, _ := io.ReadAll(&io.LimitedReader{Rd{}, 10}); return len(b) }`,
		"a method of one":                       `func F(s string) string { return (&url.Error{Err: Bad{}}).Error() }`,
		"a method asking another":               `func F(s string) bool { return (&url.Error{Err: Bad{}}).Timeout() }`,
		"of strconv":                            `func F(s string) string { return strconv.NumError{Err: Bad{}}.Err.Error() + (&strconv.NumError{Err: Bad{}}).Error() }`,
		"an assignment":                         `func F(s string) int { l := &io.LimitedReader{N: 1}; l.R = Rd{}; b, _ := io.ReadAll(l); return len(b) }`,
		"new and an assignment":                 `func F(s string) int { l := new(io.LimitedReader); l.R, l.N = Rd{}, 1; b, _ := io.ReadAll(l); return len(b) }`,
		"a literal in a slice":                  `func F(s string) int { ls := []io.LimitedReader{{R: Rd{}, N: 1}}; b, _ := io.ReadAll(&ls[0]); return len(b) }`,
		"a literal in a map":                    `func F(s string) int { ls := map[int]*io.LimitedReader{0: {R: Rd{}, N: 1}}; b, _ := io.ReadAll(ls[0]); return len(b) }`,
		"through a pointer to it":               `func F(s string) int { l := &io.LimitedReader{N: 1}; p := &l.R; *p = Rd{}; b, _ := io.ReadAll(l); return len(b) }`,
		"a field embedded":                      "type W struct{ io.LimitedReader }\n" + `func F(s string) int { w := &W{}; w.R, w.N = Rd{}, 1; b, _ := io.ReadAll(&w.LimitedReader); return len(b) }`,
		"a conversion":                          "type M struct{ R io.Reader; N int64 }\n" + `func F(s string) int { m := M{Rd{}, 1}; l := io.LimitedReader(m); b, _ := io.ReadAll(&l); return len(b) }`,
		"a variable with a type":                `func F(s string) int { var l io.LimitedReader = anon{Rd{}, 1}; b, _ := io.ReadAll(&l); return len(b) }`,
		"a package variable":                    "var l io.LimitedReader = anon{Rd{}, 1}\nfunc F(s string) int { return int(l.N) }",
		"an unnamed struct assigned":            `func F(s string) int { var l io.LimitedReader; l = anon{Rd{}, 1}; b, _ := io.ReadAll(&l); return len(b) }`,
		"an unnamed struct a call gives":        "func mk() (anon, int) { return anon{Rd{}, 1}, 0 }\n" + `func F(s string) int { var l io.LimitedReader; l, _ = mk(); b, _ := io.ReadAll(&l); return len(b) }`,
		"an unnamed struct returned":            "func mk() io.LimitedReader { return anon{Rd{}, 1} }\n" + `func F(s string) int { l := mk(); b, _ := io.ReadAll(&l); return len(b) }`,
		"an unnamed struct a literal returns":   `func F(s string) int { l := func() io.LimitedReader { return anon{Rd{}, 1} }(); b, _ := io.ReadAll(&l); return len(b) }`,
		"an unnamed struct given to a function": "func all(l io.LimitedReader) int { b, _ := io.ReadAll(&l); return len(b) }\n" + `func F(s string) int { return all(anon{Rd{}, 1}) }`,
		"among more arguments":                  "func all(n int, ls ...io.LimitedReader) int { b, _ := io.ReadAll(&ls[n]); return len(b) }\n" + `func F(s string) int { return all(0, anon{Rd{}, 1}) }`,
		"the results of a call as arguments":    "func mk() (int, anon) { return 0, anon{Rd{}, 1} }\nfunc all(n int, l io.LimitedReader) int { b, _ := io.ReadAll(&l); return len(b) }\n" + `func F(s string) int { return all(mk()) }`,
		"an unnamed struct in a slice":          `func F(s string) int { ls := []io.LimitedReader{anon{Rd{}, 1}}; b, _ := io.ReadAll(&ls[0]); return len(b) }`,
		"an unnamed struct in a map":            `func F(s string) int { l := map[string]io.LimitedReader{"a": anon{Rd{}, 1}}[s]; b, _ := io.ReadAll(&l); return len(b) }`,
		"an unnamed struct as a key":            `func F(s string) int { n := 0; for i, l := range [1]map[io.LimitedReader]int{{anon{Rd{}, 1}: 1}} { n += i + len(l) }; return n }`,
		"an unnamed struct in a struct":         "type W struct{ L io.LimitedReader }\n" + `func F(s string) int { w := W{L: anon{Rd{}, 1}}; b, _ := io.ReadAll(&w.L); return len(b) }`,
		"an unnamed struct appended":            `func F(s string) int { ls := append([]io.LimitedReader(nil), anon{Rd{}, 1}); b, _ := io.ReadAll(&ls[0]); return len(b) }`,
		"an unnamed struct ranged over":         `func F(s string) int { var l io.LimitedReader; for _, l = range []anon{{Rd{}, 1}} {}; b, _ := io.ReadAll(&l); return len(b) }`,
		"a type parameter converted":            "func of[T anon](x T) io.LimitedReader { return io.LimitedReader(x) }\n" + `func F(s string) int { l := of(anon{Rd{}, 1}); b, _ := io.ReadAll(&l); return len(b) }`,
		"given to a type parameter":             "func of[T io.LimitedReader]() T { var x T = anon{Rd{}, 1}; return x }\n" + `func F(s string) int { l := of[io.LimitedReader](); b, _ := io.ReadAll(&l); return len(b) }`,
		"a range into it":                       `func F(s string) int { l := &io.LimitedReader{N: 1}; for _, l.R = range []io.Reader{Rd{}} {}; b, _ := io.ReadAll(l); return len(b) }`,
		"a constructor":                         `func F(s string) int { b, _ := bufio.NewReader(Rd{}).ReadByte(); return int(b) }`,
	} {
		a := analyzer(t, map[string]string{"p": loud + src})
		if _, effect := a.Func("m/p", "F"); effect == nil || !strings.Contains(effect.Error(), "os.Create") {
			t.Errorf("%s: judged %v", name, effect)
		}
	}
	for name, src := range map[string]string{
		"a package variable":         `var l io.LimitedReader = anon{Rd{}, 1}`,
		"in the value of a variable": `var n = func() int { var l io.LimitedReader = anon{Rd{}, 1}; b, _ := io.ReadAll(&l); return len(b) }()`,
		"in an init":                 "var n int\nfunc init() { var l io.LimitedReader = anon{Rd{}, 1}; b, _ := io.ReadAll(&l); n = len(b) }",
	} {
		a := analyzer(t, map[string]string{"p": strings.Replace(loud, "var _ = bufio.NewReader", "var _ *bufio.Reader", 1) + src})
		if effect := a.Init("m/p"); effect == nil || !strings.Contains(effect.Error(), "os.Create") {
			t.Errorf("%s: judged %v", name, effect)
		}
	}
	const quiet = `import ("io"; "net/url"; "strings"; "errors")
var ErrA = errors.New("a")
var _ io.Reader
var _ = strings.ToUpper
var _ = url.Parse
`
	for name, src := range map[string]string{
		"a reader of the library":    `func F(s string) int { b, _ := io.ReadAll(&io.LimitedReader{R: strings.NewReader(s), N: 3}); return len(b) }`,
		"an error of the library":    `func F(s string) string { return (&url.Error{Op: "a", URL: s, Err: ErrA}).Error() }`,
		"nothing for one":            "func say(e *url.Error) int { if e == nil { return 0 }; return 1 }\n" + `func F(s string) int { var e *url.Error = nil; return say(nil) + say(e) }`,
		"a struct with no interface": `func F(s string) string { u := url.URL{Path: s}; return u.String() }`,
	} {
		a := analyzer(t, map[string]string{"p": quiet + src})
		if _, effect := a.Func("m/p", "F"); effect != nil {
			t.Errorf("%s: %v", name, effect)
		}
	}
}

// What a value held whole says of itself is judged on its own: it may read
// numbers that a function of the package may change, and nothing it could run.
func TestTextOfAHeldValue(t *testing.T) {
	const src = `import ("fmt"; "math/big"; "os")
var ten = big.NewInt(10)
var scale = 2
var sep = func() string { return "." }
var parts = map[string]func() string{}
var last fmt.Stringer
func Set(n int64, f func() string, s fmt.Stringer) { ten.SetInt64(n); scale++; parts["a"], sep, last = f, f, s }

type Dec struct{ v *big.Int; exp int }
func (d Dec) String() string {
	x := new(big.Int).Set(d.v)
	x = x.Mul(x, new(big.Int).Exp(ten, big.NewInt(int64(d.exp)), nil))
	q, _ := new(big.Int).QuoRem(x, ten, new(big.Int))
	return q.String()
}
type Scaled struct{ n int }
func (s Scaled) String() string { return fmt.Sprint(s.n * scale) }
type Plain struct{ n int }
func (p *Plain) String() string { return "p" }

type Loud struct{ n int }
func (Loud) String() string { os.Create("x"); return "" }
type Counts struct{ n int }
func (Counts) String() string { scale++; return "" }
type Turns struct{ v *big.Int }
func (t Turns) String() string { return t.v.Neg(t.v).String() }
type Tens struct{ n int }
func (Tens) String() string { return ten.Add(ten, ten).String() }
type Rest struct{ v *big.Int }
func (r Rest) String() string { q, _ := new(big.Int).QuoRem(r.v, big.NewInt(3), ten); return q.String() }
type Calls struct{ n int }
func (Calls) String() string { return sep() }
type Looks struct{ n int }
func (Looks) String() string { return parts["a"]() }
type Asks struct{ n int }
func (Asks) String() string { return last.String() }
type Holds struct{ in fmt.Stringer }
func (h Holds) String() string { return h.in.String() }
type Twice struct{ n int }
func (Twice) String() string { return "t" }
func f() { type Twice struct{ in Loud }; _ = Twice{} }
type Ups struct{ n int }
func (u *Ups) String() string { u.n++; return "u" }
type Far struct{ in *Ups }
func (f *Far) String() string { f.in.n++; return "f" }
type Keeps struct{ v *big.Int; s []int }
func (k *Keeps) String() string { n := new(big.Int).Add(k.v, ten); return n.String() + fmt.Sprint(k.s[0]) }
type Sorts struct{ s []int }
func (s *Sorts) String() string { s.s[0] = 1; return "s" }
type Gone struct{ n int }
func (g *Gone) String() string { h := *g; h.n++; return fmt.Sprint(h.n) }
type Bag struct{ m map[string]int }
func (s Bag) String() string { return fmt.Sprint(s.m["a"]) }
type SetP struct{ in *Bag }
func (s *SetP) String() string { return fmt.Sprint(s.in.m["a"]) }
type None struct{ n int }`
	a := analyzer(t, map[string]string{"p": src})
	for _, name := range []string{"Dec", "Scaled", "Plain", "Keeps", "Gone"} {
		if effect := a.Text("m/p", name); effect != nil {
			t.Errorf("%s: %v", name, effect)
		}
	}
	for _, name := range []string{"Loud", "Counts", "Turns", "Tens", "Rest", "Calls", "Looks", "Asks", "Holds", "Twice", "Ups", "Far", "Sorts", "Bag", "SetP", "None", "Missing"} {
		if a.Text("m/p", name) == nil {
			t.Errorf("%s: judged free of effects", name)
		}
	}
	if _, effect := a.Func("m/p", "Scaled.String"); effect == nil {
		t.Error("a call of the method was judged as its text is")
	}
}

// A String that may read a variable its package changes may not change it, by
// whatever way it gets at its memory: any use but a plain read is refused.
func TestTextChangesNoPackageVariable(t *testing.T) {
	const head = `import ("fmt"; "math/big"; "sort"; "strconv"; "strings")
var _ = fmt.Sprint
var _ = sort.Ints
var _ = strconv.Itoa
var _ = strings.Join
var _ = big.NewInt
type box struct{ n int; in struct{ k [2]int } }
func (b *box) inc() int { b.n++; return b.n }
func (b box) get() int { return b.n }
type wrap struct{ box }
type list []int
func (l list) bump() int { l[0]++; return l[0] }
type hold struct{ p *int }
func bump(p *int) { *p++ }
func first(b []int) { b[0]++ }
func add[T ~int](p *T) { *p++ }
`
	for _, c := range []struct {
		decl, body string
		pure       bool
	}{
		{"n int", "p := &n; *p++; return strconv.Itoa(*p)", false},
		{"n int", "p := &(n); *p++; return strconv.Itoa(*p)", false},
		{"n int", "bump(&n); return strconv.Itoa(n)", false},
		{"n int", "f := func(p *int) { *p++ }; f(&n); return strconv.Itoa(n)", false},
		{"n int", "f := func() { n++ }; f(); return strconv.Itoa(n)", false},
		{"n int", "add(&n); return strconv.Itoa(n)", false},
		{"n int", "at := func() *int { return &n }; *at() += 1; return strconv.Itoa(n)", false},
		{"n int", "h := hold{&n}; *h.p++; return strconv.Itoa(n)", false},
		{"n int", "h := []*int{&n}; *h[0]++; return strconv.Itoa(n)", false},
		{"n int", "fmt.Sscan(\"7\", &n); return strconv.Itoa(n)", false},
		{"n int", "n = 1; return strconv.Itoa(n)", false},
		{"n int", "n += 1; return strconv.Itoa(n)", false},
		{"n int", "for n = range 3 {}; return strconv.Itoa(n)", false},
		{"n int", "for _, n = range []int{1, 2} {}; return strconv.Itoa(n)", false},
		{"v box", "return strconv.Itoa(v.inc())", false},
		{"v box", "f := v.inc; return strconv.Itoa(f())", false},
		{"v box", "return strconv.Itoa((*box).inc(&v))", false},
		{"v wrap", "return strconv.Itoa(v.inc())", false},
		{"v box", "p := &v; p.n++; return strconv.Itoa(p.n)", false},
		{"v box", "p := &v.n; *p++; return strconv.Itoa(*p)", false},
		{"v box", "b := v.in.k[:]; b[0]++; return strconv.Itoa(b[0])", false},
		{"v = &box{}", "v.n++; return strconv.Itoa(v.n)", false},
		{"v = &box{}", "q := v; q.n++; return strconv.Itoa(q.n)", false},
		{"v = &box{}", "return strconv.Itoa(v.inc())", false},
		{"s = make([]int, 3)", "b := s; b[0]++; return strconv.Itoa(b[0])", false},
		{"s = make([]int, 3)", "b := s[1:]; b[0]++; return strconv.Itoa(b[0])", false},
		{"s = make([]int, 3)", "first(s); return strconv.Itoa(s[0])", false},
		{"s = make([]int, 3)", "copy(s, []int{s[0] + 1}); return strconv.Itoa(s[0])", false},
		{"s = make([]int, 3)", "clear(s); return strconv.Itoa(s[0])", false},
		{"s = make([]int, 0, 9)", "b := append(s, x.n); return strconv.Itoa(b[0])", false},
		{"s = []int{3, 2, 1}", "sort.Ints(s); return strconv.Itoa(s[0])", false},
		{"s = []int{1, 2}", "a := s; a[0], a[1] = a[1], a[0]; return strconv.Itoa(a[0])", false},
		{"s = list{1, 2}", "return strconv.Itoa(s.bump())", false},
		{"s = [][]int{{1}}", "for _, b := range s { b[0]++ }; return strconv.Itoa(s[0][0])", false},
		{"s = [][]int{{1}}", "b := s[0]; b[0]++; return strconv.Itoa(s[0][0])", false},
		{"a [3]int", "b := a[:]; b[0]++; return strconv.Itoa(b[0])", false},
		{"a [3]int", "for i := range a { p := &a[i]; *p++ }; return strconv.Itoa(a[0])", false},
		{"a [3]int", "a[1]++; return strconv.Itoa(a[0])", false},
		{"m = map[int]int{}", "h := m; h[0]++; return strconv.Itoa(h[0])", false},
		{"m = map[int]int{1: 1}", "h := m; delete(h, 1); return strconv.Itoa(len(m))", false},
		{"m = map[int]int{1: 1}", "clear(m); return strconv.Itoa(len(m))", false},
		{"m = map[int]string{}", "h := m; if s, ok := h[x.n]; ok { return s }; h[x.n] = \"a\"; return \"\"", false},
		{"g = big.NewInt(1)", "g.Add(g, g); return g.String()", false},
		{"g = big.NewInt(1)", "b := *g; b.Add(&b, big.NewInt(1)); return g.String()", false},
		{"g = big.NewInt(1)", "b := g.Bits(); b[0]++; return g.String()", false},
		{"g = big.NewInt(1)", "f := g.Add; f(g, g); return g.String()", false},
		{"g big.Int", "p := &g; p.Add(p, big.NewInt(1)); return p.String()", false},
		{"g = []*big.Int{big.NewInt(1)}", "g[0].Add(g[0], g[0]); return g[0].String()", false},

		{"n int", "k := n; k++; if n > 1 && -n < 3 { return strconv.Itoa(k + n) }; return fmt.Sprint(n)", true},
		{"v box", "b := v; b.n++; return strconv.Itoa(b.n + v.get() + v.in.k[1])", true},
		{"v = &box{}", "return strconv.Itoa(v.n)", true},
		{"s = []string{\"a\", \"b\"}", "o := s[0][:1]; for i, t := range s { o += t + s[i] }; return o + strconv.Itoa(len(s))", true},
		{"m = map[int]string{1: \"a\"}", "if s, ok := m[x.n]; ok { return s }; return \"\"", false},
		{"m = map[int]string{1: \"a\"}", "return m[x.n]", false},
		{"m = map[int]string{1: \"a\"}", "return strconv.Itoa(len(m))", false},
		{"m = struct{ m map[int]int; n int }{}", "return strconv.Itoa(m.n)", false},
		{"g = big.NewInt(1)", "return new(big.Int).Add(big.NewInt(1), g).String() + g.String() + strconv.Itoa(g.Sign())", true},
	} {
		name, _, _ := strings.Cut(c.decl, " ")
		// The package changes the variable, so it is not one that stays as it is.
		src := head + "var " + c.decl + "\nfunc Change() any { return &" + name + " }\nfunc Set() { v := " + name + "; " + name + " = v }\n" +
			"type T struct{ n int }\nfunc (x T) String() string { " + c.body + " }\n"
		a := analyzer(t, map[string]string{"p": src})
		if effect := a.Text("m/p", "T"); (effect == nil) != c.pure {
			t.Errorf("var %s: %s\n%v", c.decl, c.body, effect)
		}
	}
}

// A method a type gains is one an assertion on a value of it may now find, and
// the version of Go a file is of says what its loops mean: each changes what
// the same source does.
func TestSourceFollowsMethodSetsAndGoVersions(t *testing.T) {
	const lib = `type T struct{ n int }
func F(n int) bool { var v any = T{n}; _, ok := v.(interface{ Foo() }); return ok }`
	const loop = `func F(n int) int { var fs []func() int; for i := 0; i < n; i++ { fs = append(fs, func() int { return i }) }; s := 0; for _, f := range fs { s += f() }; return s }`
	digest := func(version, src string) string {
		j, eff := analyzerOf(t, version, map[string]string{"lib": src}).Func("m/lib", "F")
		if eff != nil {
			t.Fatalf("%v in\n%s", eff, src)
		}
		return j.Source
	}
	for name, pair := range map[string][2]string{
		"a method added":                {digest("1.21", lib), digest("1.21", lib+"\nfunc (T) Foo() {}")},
		"a method of the pointer added": {digest("1.21", lib), digest("1.21", lib+"\nfunc (*T) Foo() {}")},
		"a method's type changed":       {digest("1.21", lib+"\nfunc (T) Foo() {}"), digest("1.21", lib+"\nfunc (T) Foo(int) {}")},
		"a file that names a later Go":  {digest("1.21", loop), digest("1.21", "//go:build go1.22\n"+loop)},
		"a module that says a later Go": {digest("1.21", loop), digest("1.22", loop)},
	} {
		if pair[0] == pair[1] {
			t.Errorf("%s: the same source", name)
		}
	}
	if digest("1.21", lib+"\nfunc (T) Foo(a int) {}") != digest("1.21", lib+"\nfunc (T) Foo(b int) {}") {
		t.Error("the name of a parameter of a method that is not reached changes the source")
	}
}

// TestWhatACallerThatMakesTheArgumentsMayAsk holds Generic, whose caller gives
// no value and no type argument that runs code of its own.
func TestWhatACallerThatMakesTheArgumentsMayAsk(t *testing.T) {
	t.Parallel()
	a := analyzerOf(t, "1.22", map[string]string{"p": `import ("context"; "io")
func Last[T any](s []T) int { return len(s) - 1 }
type Box[T comparable] struct{ items []T }
func (b *Box[T]) Has(v T) bool { for _, x := range b.items { if x == v { return true } }; return false }
func Count(s []string, keep func(string) bool) int { n := 0; for _, x := range s { if keep(x) { n++ } }; return n }
func Kind(v any) bool { _, ok := v.([]any); return ok }
func Read(ctx context.Context, r io.Reader) int { var b [4]byte; if r == nil { return 0 }; return len(b) }
type Asks interface{ Ask() int }
func Method[T Asks](v T) int { return v.Ask() }
func Own(v Asks) int { return v.Ask() }
func Send(c chan int) int { return len(c) }
func Gives(f func() Asks) int { return f().Ask() }
func Prints[T any](v T) { println(v) }
type List []List
type Dict map[string]Dict
type Link *Link
type Tree[T any] []Tree[T]
func Lists(v List) int { return len(v) }
func Dicts(v Dict) int { return len(v) }
func Links(v Link) bool { return v == nil }
func Trees[T any](v Tree[T]) int { return len(v) }
func Nested(v [][]any) int { return len(v) }
`})
	for _, name := range []string{"Last", "Box.Has", "Count", "Kind", "Read", "Nested", "Lists", "Dicts", "Links", "Trees"} {
		if _, effect := a.Generic("m/p", name); effect != nil {
			t.Errorf("%s: %s", name, effect.Error())
		}
	}
	for _, name := range []string{"Method", "Own", "Send", "Gives", "Prints"} {
		if _, effect := a.Generic("m/p", name); effect == nil {
			t.Errorf("%s: judged to have no effect", name)
		}
	}
	// What asks of a function that anyone may call is what it was.
	for _, name := range []string{"Last", "Count", "Kind"} {
		if _, effect := a.Func("m/p", name); effect == nil {
			t.Errorf("Func %s: judged to have no effect", name)
		}
	}
}

package goeffect_test

import (
	"strings"
	"testing"
)

// TestStateBetweenCalls holds functions F that keep something from one call to
// the next, or change what the caller holds, through one more name for it.
func TestStateBetweenCalls(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"iface var holding closure", `type C interface{ Next() int }
type c struct{ f func() int }
func (x *c) Next() int { return x.f() }
func mk() func() int { n := 0; return func() int { n++; return n } }
var v C = &c{mk()}
func F() int { return v.Next() }`},
		{"error var holding closure", `type E struct{ f func() string }
func (x E) Error() string { return x.f() }
func mk() error { n := 0; return E{func() string { n++; return string(rune(n+64)) }} }
var v = mk()
func F() string { return v.Error() }`},
		{"slice to array ptr", `var table = []int{1, 2}
func set(xs []int) { p := (*[2]int)(xs); *p = [2]int{p[0] + 1, 0} }
func F() int { set(table); return table[0] }`},
		{"slice to array ptr arg", `func F(xs []int) int { p := (*[2]int)(xs); *p = [2]int{9, 9}; return xs[0] }`},
		{"swap via iface std", `import "sort"
type sw interface{ Swap(i, j int) }
var xs = sort.IntSlice{1, 2}
func F() int { var s sw = xs; s.Swap(0, 1); return xs[0] }`},
		{"url.Values via iface", `import "net/url"
type st interface{ Add(k, v string) }
var q = url.Values{}
func F() int { var s st = q; s.Add("a", "b"); return len(q["a"]) }`},
		{"embedded intslice", `import "sort"
type my struct{ sort.IntSlice }
var m = my{sort.IntSlice{1, 2}}
func F() int { m.Swap(0, 1); return m.IntSlice[0] }`},
		{"embedded values", `import "net/url"
type my struct{ url.Values }
var m = my{url.Values{}}
func F() int { m.Add("a", "b"); return len(m.Values["a"]) }`},
		{"WriteTo shared", `import ("bytes"; "strings")
var b = &bytes.Buffer{}
func F() int { c := b; strings.NewReader("x").WriteTo(c); return b.Len() }`},
		{"Replacer.WriteString shared", `import ("bytes"; "strings")
var b = &bytes.Buffer{}
var rep = strings.NewReplacer("a", "b")
func F() int { c := b; rep.WriteString(c, "a"); return b.Len() }`},
		{"MatchReader shared", `import ("regexp"; "strings")
var re = regexp.MustCompile("a")
var r = strings.NewReader("a")
func F() bool { c := r; return re.MatchReader(c) }`},
		{"SubexpNames", `import "regexp"
var re = regexp.MustCompile("(?P<a>x)")
func F() string { ns := re.SubexpNames(); old := ns[1]; ns[1] = old + "!"; return old }`},
		{"crc table", `import "hash/crc32"
func F() int { t := crc32.IEEETable; t[0]++; return int(t[0]) }`},
		{"big copy", `import "math/big"
var ten = big.NewInt(10)
var one = big.NewInt(1)
func F() int { x := *ten; x.Sub(&x, one); return int(ten.Int64()) }`},
		{"big copy arg", `import "math/big"
func F(n *big.Int) bool { x := *n; x.Rsh(&x, 1); return n.Sign() == 0 }`},
		{"buffer copy", `import "bytes"
var b = bytes.NewBuffer(append(make([]byte, 0, 9), 'a'))
func F() string { x := *b; x.Truncate(0); x.WriteByte(b.String()[0] + 1); return b.String() }`},
		{"addr taken in init", `var n int
var q *int
func init() { q = &n }
func Inc() int { *q++; return *q }
func F() int { return n }`},
		{"closure in init writes", `var n int
var hook func() int
func init() { hook = func() int { n++; return n } }
func Inc() int { return hook() }
func F() int { return n }`},
		{"container written whole", `type In struct{ n int }
type O struct{ I In }
var o = &O{}
var p = &o.I
func Reset(n int) int { *o = O{In{n}}; return n }
func F() int { return p.n }`},
		{"funclit var alias write", `type V struct{ N int }
var pv = &V{}
func get() *V { return pv }
var hook = func(n int) { get().N = n }
func Set(n int) int { hook(n); return n }
func F() int { return pv.N }`},
		{"init funclit alias write", `type V struct{ N int }
var pv = &V{}
func get() *V { return pv }
var hook func(int)
func init() { hook = func(n int) { get().N = n } }
func Set(n int) int { hook(n); return n }
func F() int { return pv.N }`},
		{"String() int", `import "fmt"
type T struct{ p *int }
func (T) String() int { return 1 }
func F(n int) string { return fmt.Sprint(T{&n}) }`},
		{"sync.Once cache", `import "sync"
var once sync.Once
func F() int { once.Do(func() {}); return 1 }`},
		{"generic pkg var cache", `type Cache[K comparable, V any] struct{ m map[K]V }
func (c *Cache[K, V]) Put(k K, v V) { c.m[k] = v }
var ch = &Cache[int, int]{map[int]int{}}
func F(n int) int { ch.Put(n, n); return len(ch.m) }`},
		{"range func", `func each(yield func(int) bool) { for i := range table { if !yield(i) { return } } }
var table = []int{1,2}
func F() int { for i := range each { t := table; t[i]++ }; return table[0] }`},
		{"defer", `var n = []int{0}
func F() int { m := n; defer func() { m[0]++ }(); return m[0] }`},
		{"closure in map value", `type T struct{ g func(*T) }
func bump(t *T) { t.g = nil }
var ts = map[string]*T{"a": {bump}}
func F() bool { t := ts["a"]; r := t.g == nil; if !r { t.g(t) }; return r }`},
		{"swap elements ptr array", `type T struct{ n int }
var a = [2]*T{{1}, {2}}
func F() int { b := a; b[0].n++; return a[0].n }`},
		{"named slices", `type A []int
type B []int
var a = A{1}
func inc(b B) { b[0]++ }
func F() int { inc(B(a)); return a[0] }`},
		{"list copy", `import "container/list"
var l = mk()
func mk() *list.List { l := list.New(); return l }
func F() int { x := *l; x.PushBack(1); return l.Len() }`},
		{"struct holding std copy", `import "math/big"
type M struct{ v big.Int }
var m = M{*big.NewInt(10)}
var one = big.NewInt(1)
func F() int { x := m; x.v.Sub(&x.v, one); y := m; return int(y.v.Int64()) }`},
		{"func struct via given call", `type C interface{ Next() int }
type c struct{ f func() int }
func (x *c) Next() int { return x.f() }
func mk() *c { n := 0; return &c{func() int { n++; return n }} }
var v C = mk()
func F() int { return v.Next() }`},
		{"var is itself any iface slice", `type C interface{ Next() int }
type c struct{ n int }
func (x *c) Next() int { x.n++; return x.n }
var v = []C{&c{}}
func F() int { return v[0].Next() }`},
		{"clear of alias", `var m = map[int]int{1:1}
func F() int { c := m; clear(c); return len(m) }`},
		{"method value std", `import "strings"
var b = &strings.Builder{}
func F() int { c := b; f := c.WriteString; f("x"); return b.Len() }`},
		{"stringer nested closure in slice", `var fs = []func() int{}
func init() { n := 0; fs = append(fs, func() int { n++; return n }) }
func F() int { return fs[0]() }`},
		{"func from other var struct method", `type T struct{ n int }
func (t *T) f() int { t.n++; return t.n }
var t = &T{}
func F() int { g := t.f; return g() }`},
		{"method expr", `type T struct{ n int }
func (t *T) f() int { t.n++; return t.n }
var t = &T{}
func F() int { g := (*T).f; return g(t) }`},
		{"heap via iface", `import "container/heap"
type H []int
func (h H) Len() int { return len(h) }
func (h H) Less(i, j int) bool { return h[i] < h[j] }
func (h H) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *H) Push(x any) { *h = append(*h, x.(int)) }
func (h *H) Pop() any { o := *h; n := len(o); x := o[n-1]; *h = o[:n-1]; return x }
var h = &H{1, 2}
func F() int { g := h; heap.Pop(g); return h.Len() }`},
		{"swap pairs of value structs in array ptr", `type P struct{ a [2]int }
var p = &P{}
func F() int { q := p; r := q.a[:]; r[0]++; return p.a[0] }`},
		{"composite key ptr map", `var m = map[string][]int{"a": {1}}
func F() int { for _, x := range [](map[string][]int){m} { x["a"][0]++ }; return m["a"][0] }`},
		{"ptr to outer in slice", `type In struct{ n int }
type O struct{ I In }
var os = []O{{}}
func F() int { xs := os; q := &xs[0].I; set(xs); return q.n }
func set(xs []O) { xs[0] = O{In{xs[0].I.n + 1}} }`},
		{"list alias", `import "container/list"
type V struct{ n int }
var v = &V{}
func F() int { l := list.New(); l.PushBack(v); l.Front().Value.(*V).n++; return v.n }`},
		{"bufio copy", `import ("bufio"; "strings")
var r = bufio.NewReader(strings.NewReader("abc"))
func F() int { x := *r; b, _ := x.ReadByte(); return int(b) }`},
		{"scanner over shared", `import ("bufio"; "strings")
var r = strings.NewReader("a b c")
func F() string { s := bufio.NewScanner(r); s.Split(bufio.ScanWords); s.Buffer(nil, 1); s.Scan(); return s.Text() }`},
		{"slices.Values alias", `import "slices"
var t = [][]int{{1}}
func F() int { for x := range slices.Values(t) { x[0]++ }; return t[0][0] }`},
		{"slices chunk", `import "slices"
var t = []int{1}
func F() int { for x := range slices.Chunk(t, 1) { x[0]++ }; return t[0] }`},
		{"errors.Join unwrap", `import "errors"
var e = errors.Join(errors.New("a"), errors.New("b"))
func F() string { u := e.(interface{ Unwrap() []error }).Unwrap(); s := u[0].Error(); u[0] = u[1]; return s }`},
		{"regexp syntax", `import "regexp/syntax"
var r, _ = syntax.Parse("a", 0)
func F() int { q := r; q.Op++; return int(r.Op) }`},
		{"io.Writer interface typed local of shared", `import ("fmt"; "bytes")
var b = &bytes.Buffer{}
func F() int { fmt.Fprint(b, "x"); return b.Len() }`},
		{"io.Copy", `import ("io"; "bytes"; "strings")
var b = &bytes.Buffer{}
func F() int { io.Copy(b, strings.NewReader("x")); return b.Len() }`},
		{"hex.Dumper", `import ("encoding/hex"; "bytes")
var b = &bytes.Buffer{}
func F() int { d := hex.Dumper(b); d.Write([]byte("x")); d.Close(); return b.Len() }`},
		{"struct w iface field any", `type T struct{ x any }
var t = &T{1}
func F() int { u := t; u.x = u.x.(int)+1; return t.x.(int) }`},
		{"NaN map", `import "fmt"
func F() string { m := map[*int]int{new(int): 1}; return fmt.Sprint(m) }`},
		{"rangefunc closure", `var c = 0
func it(y func(int) bool) { c++; y(c) }
func F() int { for x := range it { return x }; return 0 }`},
		{"error in struct var with ptr", `type E struct{ n int }
func (e *E) Error() string { return "" }
var es = map[string]error{"a": &E{}}
func F() int { e := es["a"].(*E); e.n++; return e.n }`},
		{"labels array pointer range", `var a = [2]int{1,2}
func F() int { for i, x := range &a { a[i] = x+1 }; return a[0] }`},
		{"generic conversion write", `type I interface{ ~[]int }
func inc[S I](s S) { s[0]++ }
var a = []int{1}
func F() int { inc(a); return a[0] }`},
		{"generic elem ptr write", `func inc[E any](s *[1]E, e E) { *s = [1]E{e} }
var a = []int{1}
func F() int { r := a[0]; inc((*[1]int)(a), r+1); return r }`},
		{"a sort through an interface, declared later", `import "sort"
type sh interface{ Area() int }
type sq struct{ n int }
func (s sq) Area() int { return s.n }
var xs = sort.IntSlice{2, 1}
func F() int { var s sh = sq{1}; r := xs[0] * s.Area(); g(xs); return r }
func g(v sort.Interface) { sort.Sort(v) }`},
		{"an error that is wrapped", `import ("errors"; "fmt")
type E struct{ n int }
func (*E) Error() string { return "" }
var top = fmt.Errorf("x: %w", &E{})
func F() int { var e *E; if errors.As(top, &e) { e.n++; return e.n }; return -1 }`},
		{"a file that is embedded", `import _ "embed"
//go:embed limit.txt
var limit string
func F() int { return len(limit) }`},
		{"the errors of fmt.Errorf", `import ("errors"; "fmt"; "io")
var top = fmt.Errorf("%w %w", io.EOF, io.ErrUnexpectedEOF)
func us() []error { return top.(interface{ Unwrap() []error }).Unwrap() }
func F() bool { was := errors.Is(top, io.EOF); us()[0] = io.ErrShortWrite; return was }`},
		{"the errors of errors.Join, by a pointer", `import ("errors"; "io")
var top = errors.Join(io.EOF, io.ErrUnexpectedEOF)
func us() []error { return top.(interface{ Unwrap() []error }).Unwrap() }
func F() bool { was := errors.Is(top, io.EOF); p := &us()[0]; *p = io.ErrShortWrite; return was }`},
		{"the errors of errors.Join, by reflect", `import ("errors"; "io"; "reflect")
var top = errors.Join(io.EOF, io.ErrNoProgress)
func Mut() int { reflect.ValueOf(top).MethodByName("Unwrap").Call(nil)[0].Index(0).Set(reflect.ValueOf(io.ErrShortWrite)); return 1 }
func F() bool { return errors.Is(top, io.EOF) }`},
		{"a copy with comma ok", `import "math/big"
var limits = map[string]big.Int{"a": *big.NewInt(1000000)}
func F() bool { x, _ := limits["a"]; x.Sub(&x, big.NewInt(1)); return x.Int64() > 900000 }`},
		{"a copy by an assertion", `import "math/big"
var v any = *big.NewInt(10)
func F() int { x := v.(big.Int); x.Sub(&x, big.NewInt(1)); return int(x.Int64()) }`},
		{"a copy by an assertion with comma ok", `import "bytes"
type T struct{ b bytes.Buffer }
var v any = T{}
func F() int { x, _ := v.(T); x.b.WriteByte('a'); return x.b.Len() }`},
		{"a copy by a type switch", `import "math/big"
var v any = *big.NewInt(10)
func F() int { switch x := v.(type) { case big.Int: x.Sub(&x, big.NewInt(1)); return int(x.Int64()) }; return 0 }`},
		{"a type made of one of the standard library", `import "math/big"
type money big.Int
var purse = money(*big.NewInt(1000000))
func F() int { x := purse; p := (*big.Int)(&x); p.Sub(p, big.NewInt(1)); return int(p.Int64()) }`},
		{"a file that is embedded, some lines below", "import _ \"embed\"\n//go:embed limit.txt\n\n// the text\nvar limit []byte\nfunc F() string { return string(limit) }"},
		{"a function of an init called by one that is kept", `var n = map[int]int{}
var hook func()
func init() { add := func() { n[0]++ }; hook = func() { add() } }
func Inc() int { hook(); return 1 }
func F() int { return n[0] }`},
		{"reflect", `import "reflect"
var xs = []int{1}
func Inc() int { reflect.ValueOf(xs).Index(0).SetInt(2); return 1 }
func F() int { return xs[0] }`},
		{"a regexp that is given another value", `import "regexp"
var r = regexp.MustCompile("a")
func F(s string) bool { old := r.MatchString(s); p := r; *p = *regexp.MustCompile("b"); return old }`},
		{"a part that is a regexp", `import "regexp"
type T struct{ R regexp.Regexp }
var t = &T{*regexp.MustCompile("a")}
func F(s string) bool { old := t.R.MatchString(s); p := t; p.R = *regexp.MustCompile("b"); return old }`},
		{"a table that hash/crc32 keeps", `import "hash/crc32"
func F() int { t := crc32.MakeTable(crc32.IEEE); t[0]++; return int(t[0]) }`},
		{"a table that hash/crc64 keeps", `import "hash/crc64"
func F() int { t := crc64.MakeTable(crc64.ISO); set(t); return int(t[0]) }
func set(t *crc64.Table) { t[0]++ }`},
		{"a map with keys that may be NaN", `import ("fmt"; "math")
func F() string { return fmt.Sprint(map[float64]int{math.NaN(): 1, math.NaN(): 2}) }`},
		{"a map with keys that hold a float", `import ("fmt"; "math")
type k struct{ x complex128; n int }
func F() string { return fmt.Sprintf("%v", []map[k]int{{k{complex(math.NaN(), 0), 1}: 1}}) }`},
		{"a regexp that a generic function sets", `import "regexp"
var r = regexp.MustCompile("a")
func set[T any](p *T, v T) { *p = v }
func F(s string) bool { old := r.MatchString(s); set(r, *regexp.MustCompile("b")); return old }`},
		{"a variable of the standard library that a generic function sets", `import "encoding/base64"
func set[T any](p *T, v T) { *p = v }
func F(b []byte) string { s := base64.StdEncoding.EncodeToString(b); set(base64.StdEncoding, *base64.URLEncoding); return s }`},
		{"a regexp that package reflect sets", `import ("reflect"; "regexp")
var r = regexp.MustCompile("a")
func Set(s string) int { reflect.ValueOf(r).Elem().Set(reflect.ValueOf(regexp.MustCompile(s)).Elem()); return 1 }
func F(s string) bool { return r.MatchString(s) }`},
		{"a table of a function value", `import "hash/crc32"
func F() int { mk := crc32.MakeTable; t := mk(crc32.IEEE); t[0]++; return int(t[0]) }`},
		{"a regexp that a generic function sets in a struct", `import "regexp"
type box[T any] struct{ v T }
var b = &box[regexp.Regexp]{*regexp.MustCompile("a")}
var r = &b.v
func set[T any](p *box[T], v T) { *p = box[T]{v} }
func Set(s string) int { set(b, *regexp.MustCompile(s)); return 1 }
func F(s string) bool { return r.MatchString(s) }`},
		{"a regexp that UnmarshalText of an interface changes", `import ("encoding"; "regexp")
var r = regexp.MustCompile("a")
func set(u encoding.TextUnmarshaler, s string) { u.UnmarshalText([]byte(s)) }
func F(s string) bool { old := r.MatchString(s); set(r, "b"); return old }`},
		{"a regexp that Longest of an interface changes", `import "regexp"
var r = regexp.MustCompile("a|ab")
type longer interface{ Longest() }
func F() string { old := r.FindString("ab"); var l longer = r; l.Longest(); return old }`},
		{"regexps sorted through any", `import ("regexp"; "sort")
var rs = []regexp.Regexp{*regexp.MustCompile("b"), *regexp.MustCompile("a")}
func order(x any, less func(i, j int) bool) { sort.Slice(x, less) }
func F() string { old := rs[0].String(); order(rs, func(i, j int) bool { return rs[i].String() < rs[j].String() }); return old }`},
		{"a regexp that is decoded into", `import ("encoding/json"; "regexp")
var r = regexp.MustCompile("a")
func load(b []byte, v any) { json.Unmarshal(b, v) }
func Set(s string) int { load([]byte(s), r); return 1 }
func F(s string) bool { return r.MatchString(s) }`},
	} {
		if _, eff := analyzer(t, map[string]string{"lib": c.src}).Func("m/lib", "F"); eff == nil {
			t.Errorf("%s: no effect found", c.name)
		} else if strings.Contains(eff.Error(), "undefined") || strings.Contains(eff.Error(), "expected") {
			t.Errorf("%s: %v", c.name, eff)
		}
	}
}

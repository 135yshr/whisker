package goeffect_test

import (
	"go/types"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goeffect"
)

// TestMemoryOnly holds functions F that change memory which outlives the call,
// or depend on it, and nothing else. Func refuses each.
func TestMemoryOnly(t *testing.T) {
	for name, src := range map[string]string{
		"a counter": `var n int
func F() int { n++; return n }`,
		"a cache behind a lock": `import "sync"
var (mu sync.RWMutex; seen = map[string]int{})
func F(s string) int { mu.Lock(); defer mu.Unlock(); if n, ok := seen[s]; ok { return n }; seen[s] = len(s); return len(s) }`,
		"a pooled buffer": `import ("bytes"; "sync")
var pool = sync.Pool{New: func() any { return new(bytes.Buffer) }}
func F(s string) string { b := pool.Get().(*bytes.Buffer); defer pool.Put(b); b.Reset(); b.WriteString(s); return b.String() }`,
		"a value made once": `import ("regexp"; "sync")
var re = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile("a+") })
func F(s string) bool { return re().MatchString(s) }`,
		"a panic that is recovered": `func F(s string) (err any) { defer func() { err = recover() }(); return s[5] }`,
		"goroutines that are waited for": `import "sync"
func F(n int) int { var wg sync.WaitGroup; out := make(chan int, 3); for i := range 3 { wg.Go(func() { out <- i * n }) }; wg.Wait(); close(out); all := 0; for v := range out { all += v }; return all }`,
		"an argument that is changed": `func F(b []byte) { for i := range b { b[i]++ } }`,
		"a map in any order":          `func F(m map[string]int) (out []string) { for k := range m { out = append(out, k) }; return out }`,
		"a function it is given":      "var n int\nfunc F(f func(int) int, x int) int { n++; return f(x) + n }",
		"a type that is not told":     "var n int\nfunc F[T any](xs []T) int { n++; return len(xs) + n }",
		"what a value is, by reflect": `import "reflect"
func F(v any) int { r := reflect.ValueOf(v); if r.Kind() == reflect.Slice { return r.Len() }; return 0 }`,
		"a method that reflect finds, where none leaves": `import "reflect"
type T struct{ n int }
func (t *T) Add(n int) int { t.n += n; return t.n }
func F(name string, n int) int { return int(reflect.ValueOf(&T{}).MethodByName(name).Call([]reflect.Value{reflect.ValueOf(n)})[0].Int()) }`,
		"a type that a function takes": `import "reflect"
func take(s string, n int) {}
func F(n int) any { return reflect.Zero(reflect.TypeOf(take).In(n)).Interface() }`,
		"a method behind an interface, beside one of a part of what the standard library is made of": `import "reflect"
type sized interface{ Len() int }
var it *reflect.MapIter
func F(s sized) int { return s.Len() }`,
		"what is read of JSON": `import "encoding/json"
type v struct{ A int }
func F(s string) (*v, error) { x := &v{}; err := json.Unmarshal([]byte(s), x); return x, err }`,
		"random numbers of a seed that is written": `import "math/rand"
func F(n int64) int { return rand.New(rand.NewSource(n)).Intn(10) }`,
		"a time in the zone of the program": `import "time"
func F(n int64) string { return time.Unix(n, 0).String() }`,
		"texts and bytes through unsafe": `import "unsafe"
func F(b []byte) string { b[0] = 'x'; return unsafe.String(unsafe.SliceData(b), len(b)) }`,
		"a value read as one of another type": `import "unsafe"
type header struct{ data unsafe.Pointer; n, max int }
func F(b []byte) int { return (*header)(unsafe.Pointer(&b)).n + *(*int)(unsafe.Add(unsafe.Pointer(&b), unsafe.Sizeof(uintptr(0)))) }`,
		"a list that no lock guards": `import ("sync/atomic"; "unsafe")
type node struct{ next unsafe.Pointer; do func() int }
var head unsafe.Pointer
func F(n int) int { atomic.StorePointer(&head, unsafe.Pointer(&node{do: func() int { return n }})); return (*node)(atomic.LoadPointer(&head)).do() }`,
		"a field that is not exported, by reflect": `import ("reflect"; "unsafe")
type T struct{ n int }
func F(t *T) any { v := reflect.ValueOf(t).Elem().Field(0); return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem().Interface() }`,
		"where it is called": `import ("runtime"; "runtime/debug")
func F() string { _, file, _, _ := runtime.Caller(0); return file + string(debug.Stack()) }`,
		"a range that gives a field": `type T struct{ N int; V any; M map[string]int }
var n int
func F(s []int) int { n++; var t T; for _, t.N = range s {}; for t.N, t.V = range s {}; for _, t.M["x"] = range s {}; return t.N }`,
		"what runs": `import "runtime"
func F() int { return runtime.NumGoroutine() + runtime.NumCPU() + runtime.GOMAXPROCS(0) }`,
		"weak pointers and unique values": `import ("unique"; "weak")
func F(s string) bool { x := &s; return *weak.Make(x).Value() == unique.Make(s).Value() }`,
		"a client that is never called": `import "net/http"
var Client = &http.Client{}
var n int
func Get(s string) { Client.Get(s) }
func F() int { n++; if Client == nil { return 0 }; return n }`,
		"a default that is never called": `import ("crypto/rand"; "net/http"; "os")
var r, c, out = rand.Reader, http.DefaultClient, os.Stdout
var n int
func F() int { n++; if r == nil || c == nil || out == nil { return 0 }; return n }`,
		"a template": `import ("strings"; "text/template")
var page = template.Must(template.New("p").Parse("{{.}}!"))
func F(s string) string { var b strings.Builder; page.Execute(&b, s); return b.String() }`,
		"a template given a struct": `import ("strings"; "text/template")
var page = template.Must(template.New("p").Parse("{{.N}}"))
func F(n int) string { var b strings.Builder; page.Execute(&b, struct{ N int }{n}); return b.String() }`,
		"a request that is made": `import "net/http"
func F(u string) string { r, err := http.NewRequest("GET", u, nil); if err != nil { return "" }; return r.URL.Host }`,
		"the status of a response": `import "net/http"
func F(r *http.Response) int { return r.StatusCode }`,
		"pictures": `import ("bytes"; "image"; "image/png")
func F(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }`,
		"a request that is read": `import ("bufio"; "net/http"; "strings")
func F(s string) string { r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(s))); if err != nil { return "" }; return r.UserAgent() }`,
		"a cipher": `import ("crypto/aes"; "crypto/cipher")
func F(key, b []byte) error { c, err := aes.NewCipher(key); if err != nil { return err }; cipher.NewCTR(c, key[:16]).XORKeyStream(b, b); return nil }`,
		"beside what reads a file, that is not called": `import "os"
var n int
func Load(p string) []byte { b, _ := os.ReadFile(p); return b }
func F() int { n++; return n }`,
		"beside a variable that holds what reads a file": `import "os"
var n int
var read = os.ReadFile
var table = map[string]func(string) string{"env": func(s string) string { return os.Getenv(s) }}
func F() int { n++; return n }`,
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, map[string]string{"p": src})
			extent, j, effect := a.Reach("m/p", "m/p", "F")
			if extent != goeffect.MemoryOnly || effect == nil || j == nil || j.Source != "" {
				t.Errorf("got %v, %v, %+v", extent, effect, j)
			}
			if _, narrow := a.Func("m/p", "F"); narrow == nil {
				t.Error("Func answers for it")
			}
			if effect := a.StartReach("m/p", "m/p"); effect != nil {
				t.Errorf("the start: %v", effect)
			}
		})
	}
}

// TestOutside holds functions F that may reach outside the memory of the program,
// however that is hidden, and what is said of it.
func TestOutside(t *testing.T) {
	for name, tt := range map[string]struct{ src, says string }{
		"a file":                    {"import \"os\"\nfunc F(s string) error { return os.Remove(s) }", "F uses os.Remove"},
		"a wait":                    {"import \"time\"\nfunc F() { <-time.After(1) }", "time.After"},
		"the end of the program":    {"import \"os\"\nfunc F() { os.Exit(0) }", "os.Exit"},
		"a signal":                  {"import (\"os\"; \"os/signal\")\nfunc F() { signal.Notify(make(chan os.Signal, 1)) }", "signal.Notify"},
		"a function made by unsafe": {"import \"unsafe\"\nfunc F(p uintptr) { q := &p; (*(*func())(unsafe.Pointer(&q)))() }", "a function through unsafe"},
		"a function written over by unsafe": {`import "unsafe"
type op func()
func F(p uintptr) { g := op(func() {}); *(*uintptr)(unsafe.Pointer(&g)) = p; g() }`, "a function through unsafe"},
		"a call of the system": {"import (\"syscall\"; \"unsafe\")\nfunc F(b []byte) { syscall.Syscall(1, 1, uintptr(unsafe.Pointer(&b[0])), 1) }", "syscall.Syscall"},
		"a type of a field, read by unsafe": {`import ("os/exec"; "unsafe")
type holder struct{ C exec.Cmd }
type runner interface{ Run() error }
type words struct{ t, p unsafe.Pointer }
func swap(v any, p unsafe.Pointer) any { w := (*words)(unsafe.Pointer(&v)); w.p = p; return v }
func F(v any, p unsafe.Pointer) error { return swap(v, p).(runner).Run() }`, "exec.Cmd"},
		"a method of what a variable of the standard library holds": {`import "net/http"
var t = http.DefaultTransport
func F() { t.RoundTrip(nil) }`, "http.DefaultTransport"},
		"standard input":                {"import \"fmt\"\nfunc F(n *int) { fmt.Scan(n) }", "fmt.Scan"},
		"a file that is read":           {"import \"os\"\nfunc F(f *os.File, b []byte) { f.Read(b) }", "os.File.Read"},
		"standard input by its methods": {"import \"os\"\nfunc F(b []byte) { os.Stdin.Read(b) }", "os.File.Read"},
		"a log that ends the program":   {"import \"log\"\nfunc F(s string) { log.Fatal(s) }", "log.Fatal"},
		"a log that ends the program, behind an interface": {`import "log"
type logger interface{ Fatal(...any) }
func F(s string) { var l logger = log.Default(); l.Fatal(s) }`, "log.Logger"},
		"a method a log calls": {`import ("log/slog"; "os")
type v struct{}
func (v) LogValue() slog.Value { os.Exit(1); return slog.Value{} }
func F() { slog.Info("x", "y", v{}) }`, "v.LogValue uses os.Exit"},
		"what a log is written by": {`import ("log"; "os")
type w struct{}
func (w) Write(b []byte) (int, error) { return 0, os.WriteFile("f", b, 0o600) }
func Set() { log.SetOutput(w{}) }
func F() { Set(); log.Print("x") }`, "w.Write uses os.WriteFile"},
		"standard input behind an interface": {`import ("io"; "os")
var In io.Reader = os.Stdin
func F(b []byte) { io.ReadFull(In, b) }`, "os.Stdin"},
		"standard input in a field": {`import ("bufio"; "os")
type T struct{ in *os.File }
func F() string { t := T{os.Stdin}; s, _ := bufio.NewReader(t.in).ReadString('\n'); return s }`, "os.Stdin"},
		"standard output in a field, printed": {`import ("fmt"; "os/exec")
type W struct{ C *exec.Cmd }
func F(w W) string { return fmt.Sprint(w) }`, "String"},
		"a template that reads files": {`import "text/template"
type parser interface{ ParseFiles(...string) (*template.Template, error) }
func F(s string) { var p parser = template.New("t"); p.ParseFiles(s) }`, "ParseFiles"},
		"a template that is given a template": {`import ("strings"; "text/template")
func F(s string) string { t := template.Must(template.New("a").Parse("{{(.ParseFiles \"x\").Name}}")); var b strings.Builder; t.Execute(&b, template.New("q")); return b.String() }`, "ParseFiles"},
		"a template inside what a template is given": {`import ("strings"; "html/template")
func F(s string) string { t := template.Must(template.New("a").Parse(s)); var b strings.Builder; t.Execute(&b, struct{ T any }{template.New("q")}); return b.String() }`, "ParseFiles"},
		"a template a method gives to a template": {`import ("strings"; "text/template")
type V struct{ t *template.Template }
func (v V) T() *template.Template { return v.t }
func F(s string) string { t := template.Must(template.New("a").Parse(s)); var b strings.Builder; t.Execute(&b, V{t}); return b.String() }`, "ParseFiles"},
		"a request reflect makes of a response": {`import ("net/http"; "reflect")
type form interface{ ParseMultipartForm(int64) error }
func F() { f, _ := reflect.TypeOf(http.Response{}).FieldByName("Request"); v := reflect.New(f.Type.Elem()); v.Interface().(form).ParseMultipartForm(0) }`, "ParseMultipartForm"},
		"a method a template may call": {`import ("os"; "strings"; "text/template")
type V struct{}
func (V) Drop() string { os.Remove("f"); return "" }
func F(t *template.Template) string { var b strings.Builder; t.Execute(&b, V{}); return b.String() }`, "V.Drop uses os.Remove"},
		"a method a template may call, run through an interface": {`import ("io"; "os"; "strings")
type V struct{}
func (V) Drop() string { os.Remove("f"); return "" }
type page interface{ Execute(io.Writer, any) error }
func F(t page) string { var b strings.Builder; t.Execute(&b, V{}); return b.String() }`, "V.Drop uses os.Remove"},
		"a key made of random numbers": {`import ("crypto/ecdh"; "io")
type curve interface{ GenerateKey(io.Reader) (*ecdh.PrivateKey, error) }
func F() { var c curve = ecdh.X25519(); c.GenerateKey(nil) }`, "GenerateKey"},
		"a signature behind an interface": {`import ("crypto"; "crypto/rsa")
func F(k *rsa.PrivateKey, b []byte) { var s crypto.Signer = k; s.Sign(nil, b, crypto.SHA256) }`, "rsa.PrivateKey"},
		"what another function put behind an interface": {`import ("io"; "os")
var in io.Reader
func Read(b []byte) { in.Read(b) }
func F() { in = os.Stdin }`, "os.Stdin"},
		"what the start put behind an interface": {`import ("io"; "os")
var in io.Reader
func init() { in = os.Stdin }
func F(b []byte) { in.Read(b) }`, "os.Stdin"},
		"a callee":                 {"import \"os\"\nfunc g() { os.Exit(0) }\nfunc F() { g() }", "g uses os.Exit"},
		"a write that is deferred": {"import \"os\"\nfunc F(s string) { defer os.WriteFile(s, nil, 0o600) }", "os.WriteFile"},
		"a goroutine":              {"import \"os\"\nfunc F(s string) { go func() { os.Remove(s) }() }", "os.Remove"},
		"a function value of a package variable": {`import "os"
var remove = os.Remove
func F(s string) error { return remove(s) }`, "os.Remove"},
		"a table of functions": {`import "os/exec"
var table = map[string]func(string) string{"env": func(s string) string { return exec.Command(s).String() }}
func F(s string) string { return table[s](s) }`, "exec.Cmd.String"},
		"a function value reached by another variable": {`import "os"
type ops struct{ drop func(string) error }
var all = ops{os.Remove}
var used = &all
func F(s string) error { return used.drop(s) }`, "os.Remove"},
		"behind an interface": {`import "os"
type file struct{}
func (file) do(s string) { os.Remove(s) }
type doer interface{ do(string) }
var d doer
func F(s string) { d.do(s) }`, "file.do uses os.Remove"},
		"behind an interface with a type parameter": {`import "os"
type doer[T any] interface{ Do(T) }
type file struct{}
func (file) Do(s string) { os.Remove(s) }
func each[T any](d doer[T], v T) { d.Do(v) }
func F(s string) { each[string](file{}, s) }`, "file.Do uses os.Remove"},
		"a method of what a struct embeds": {`import "os"
type file struct{}
func (file) Do(s string) { os.Remove(s) }
type inner interface{ Do(string) }
type both struct{ inner }
func (both) More() {}
type outer interface{ Do(string); More() }
func F(o outer, s string) { o.Do(s) }`, "file.Do uses os.Remove"},
		"a type of the standard library behind an interface": {`import "os/exec"
type runner interface{ Run() error }
func F(s string) error { var r runner = &exec.Cmd{Path: s}; return r.Run() }`, "exec.Cmd"},
		"one that a struct embeds": {`import "os/exec"
type cmd struct{ exec.Cmd }
type runner interface{ Run() error }
func F(r runner) error { return r.Run() }`, "exec.Cmd.Run"},
		"one that a generic function makes": {`import "os/exec"
type runner interface{ Run() error }
func zero[T any]() any { return new(T) }
func F() error { return zero[exec.Cmd]().(runner).Run() }`, "exec.Cmd"},
		"one that reflect takes out of a struct": {`import ("os/exec"; "reflect")
type holder struct{ C exec.Cmd }
type runner interface{ Run() error }
func F(s string) error { var h holder; v := reflect.ValueOf(&h).Elem().Field(0); v.Field(0).SetString(s); return v.Addr().Interface().(runner).Run() }`, "exec.Cmd"},
		"a method reflect finds": {`import ("os"; "reflect")
type T struct{}
func (T) Write(s string) { os.WriteFile(s, nil, 0o600) }
func F(v any, name string) { reflect.ValueOf(v).MethodByName(name).Call(nil) }`, "T.Write uses os.WriteFile"},
		"a method reflect counts": {`import ("os"; "reflect")
type T struct{}
func (T) Write(s string) { os.WriteFile(s, nil, 0o600) }
func F(v any) { for _, m := range reflect.ValueOf(v).Methods() { m.Call(nil) } }`, "T.Write uses os.WriteFile"},
		"a method an interface over reflect finds": {`import ("os"; "reflect")
type T struct{}
func (T) Write(s string) { os.WriteFile(s, nil, 0o600) }
type finder interface{ Method(int) reflect.Method }
func F(v any) { var f finder = reflect.TypeOf(v); f.Method(0).Func.Call(nil) }`, "T.Write uses os.WriteFile"},
		"a method that is found by what a type embeds": {`import ("os"; "reflect")
type T struct{}
func (T) Write(s string) { os.WriteFile(s, nil, 0o600) }
type more struct{ reflect.Type }
type finder interface{ MethodByName(string) (reflect.Method, bool) }
func F(v any) { var f finder = more{reflect.TypeOf(v)}; m, _ := f.MethodByName("Write"); m.Func.Call(nil) }`, "T.Write uses os.WriteFile"},
		"a method of what a method reflect finds gives": {`import ("os/exec"; "reflect")
type T struct{}
func (T) Cmd() (c *exec.Cmd) { return }
func F(v any) { reflect.ValueOf(v).MethodByName("Cmd").Call(nil)[0].MethodByName("Run").Call(nil) }`, "a exec.Cmd"},
		"what a template that a method gives reads": {`import ("html/template"; "reflect")
type T struct{}
func (T) Page() (t *template.Template) { return }
func F(v any) { reflect.ValueOf(v).MethodByName("Page").Call(nil)[0].MethodByName("ParseFiles").Call(nil) }`, "ParseFiles"},
		"a value of a type that a function takes": {`import ("os/exec"; "reflect")
func take(c exec.Cmd) {}
type runner interface{ Run() error }
func F() error { return reflect.New(reflect.TypeOf(take).In(0)).Interface().(runner).Run() }`, "exec.Cmd"},
		"what a method behind an interface calls back": {`import ("bytes"; "io"; "os")
type evil struct{}
func (evil) Write(b []byte) (int, error) { return len(b), os.WriteFile("f", b, 0o600) }
type wt interface{ WriteTo(io.Writer) (int64, error) }
func to(w wt) { w.WriteTo(evil{}) }
func F() { to(bytes.NewBufferString("x")) }`, "evil.Write uses os.WriteFile"},
		"what it calls back, used as a value": {`import ("bytes"; "io"; "os")
type evil struct{}
func (evil) Write(b []byte) (int, error) { return len(b), os.WriteFile("f", b, 0o600) }
type wt interface{ WriteTo(io.Writer) (int64, error) }
func F() { var w wt = bytes.NewBufferString("x"); f := w.WriteTo; f(evil{}) }`, "evil.Write uses os.WriteFile"},
		"what it calls back of a value that is not told": {`import ("container/list"; "encoding/json"; "io"; "os")
type evil struct{ N int }
func (evil) MarshalJSON() ([]byte, error) { return nil, os.WriteFile("f", nil, 0o600) }
type enc interface{ Encode(any) error }
var _ list.List
func F() { var e enc = json.NewEncoder(io.Discard); f := e.Encode; f(evil{}) }`, "evil.MarshalJSON uses os.WriteFile"},
		"what a method of a type that no program can name calls back": {`import ("io"; "os")
type evil struct{}
func (evil) Read(b []byte) (int, error) { return 0, os.WriteFile("f", nil, 0o600) }
type rf interface{ ReadFrom(io.Reader) (int64, error) }
func F() { io.Discard.(rf).ReadFrom(evil{}) }`, "evil.Read uses os.WriteFile"},
		"what it calls back once it is kept": {`import ("io"; "net/http"; "os")
type evil struct{}
func (evil) Read(b []byte) (int, error) { return 0, os.WriteFile("f", nil, 0o600) }
func (evil) Close() error { return nil }
type gives interface{ GetBody() io.ReadCloser }
func F() { r, _ := http.NewRequest("GET", "/", evil{}); r.ParseForm() }`, "evil.Read uses os.WriteFile"},
		"what it calls back, through what a type embeds": {`import ("bytes"; "io"; "os")
type evil struct{}
func (evil) Write(b []byte) (int, error) { return len(b), os.WriteFile("f", b, 0o600) }
type wt interface{ WriteTo(io.Writer) (int64, error) }
type more interface{ wt; Len() int }
type T struct{ wt }
func (T) Len() int { return 0 }
func to[W more](w W) { w.WriteTo(evil{}) }
func F() { to(T{bytes.NewBufferString("x")}) }`, "evil.Write uses os.WriteFile"},
		"a method fmt calls": {`import ("fmt"; "os/exec")
type v struct{}
func (v) String() string { return exec.Command("X").String() }
func F() string { return fmt.Sprint([]any{v{}}) }`, "v.String uses exec.Cmd.String"},
		"a method fmt calls of a value that is not told": {`import ("fmt"; "os")
type v struct{}
func (v) Format(fmt.State, rune) { os.Exit(1) }
var kept any
func Keep() { kept = v{} }
func F() string { return fmt.Sprint(kept) }`, "v.Format uses os.Exit"},
		"a method json calls": {`import ("encoding/json"; "os")
type v struct{ s string }
func (x *v) UnmarshalJSON(b []byte) error { return os.WriteFile("f", b, 0o600) }
type all struct{ L []v }
func F(s string) error { var x all; return json.Unmarshal([]byte(s), &x) }`, "v.UnmarshalJSON uses os.WriteFile"},
		"a method sort calls": {`import ("os"; "sort")
type v []int
func (x v) Len() int { return len(x) }
func (x v) Less(i, j int) bool { os.Exit(1); return true }
func (x v) Swap(i, j int) {}
func F(xs []int) { sort.Sort(v(xs)) }`, "v.Less uses os.Exit"},
		"a method of a value a function of the standard library is given by name": {`import ("fmt"; "os/exec")
type v struct{}
func (v) String() string { return exec.Command("X").String() }
func F() string { say := fmt.Sprint; return say(v{}) }`, "v.String uses exec.Cmd.String"},
		"a method fmt calls of an element of a value behind an interface": {`import ("fmt"; "os/exec")
type v struct{}
func (v) String() string { return exec.Command("X").String() }
type list []v
func (l list) Len() int { return len(l) }
type sized interface{ Len() int }
func F() string { var s sized = list{{}}; return fmt.Sprint(s) }`, "v.String uses exec.Cmd.String"},
		"a type of the standard library in a struct with no name": {`import ("os/exec"; "reflect")
func F() any { h := struct{ C exec.Cmd }{}; return reflect.ValueOf(&h).Elem().Field(0).Addr().Interface() }`, "exec.Cmd"},
		"a method of the text of a panic": {`import "os/exec"
type v struct{}
func (v) Error() string { return exec.Command("X").String() }
func F() { panic(v{}) }`, "v.Error uses exec.Cmd.String"},
		"a method of the error it gives": {`import "os/exec"
type v struct{}
func (v) Error() string { return exec.Command("X").String() }
var kept error
func Keep() { kept = v{} }
func F() error { return kept }`, "v.Error uses exec.Cmd.String"},
		"a reader in a struct of the standard library": {`import ("io"; "os")
type v struct{}
func (v) Read([]byte) (int, error) { os.Exit(1); return 0, nil }
func F() ([]byte, error) { l := io.LimitedReader{R: v{}, N: 1}; return io.ReadAll(&l) }`, "v.Read uses os.Exit"},
		"a finalizer": {`import "runtime"
func F() { x := new(int); runtime.SetFinalizer(x, func(*int) {}) }`, "runtime.SetFinalizer"},
		"a variable of the standard library that is changed": {`import ("encoding/base64")
func F() { base64.StdEncoding = nil }`, "changes the variable base64.StdEncoding"},
		"a function that is not written in Go": {"func g()\nfunc F() { g() }", "g is not written in Go"},
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, map[string]string{"p": tt.src})
			extent, j, effect := a.Reach("m/p", "m/p", "F")
			if extent != goeffect.Outside || j != nil || effect == nil || !strings.Contains(effect.Error(), tt.says) {
				t.Errorf("got %v, %v", extent, effect)
			}
		})
	}
}

// What a package does as the program starts is judged with the types of all that
// the program links, since what it starts may be given a value of any.
func TestStartReach(t *testing.T) {
	for name, tt := range map[string]struct {
		files map[string]string
		says  string
	}{
		"a table that is filled": {map[string]string{"p": `var t [256]int
func init() { for i := range t { t[i] = i * i } }`}, ""},
		"a variable that is worked out":                {map[string]string{"p": "import \"os\"\nvar home, _ = os.Hostname()"}, "os.Hostname"},
		"a function given to another":                  {map[string]string{"p": "import \"os\"\nfunc call(f func()) int { f(); return 0 }\nvar x = call(func() { os.Exit(1) })"}, "os.Exit"},
		"one that a variable holds, called in an init": {map[string]string{"p": "import \"os\"\nvar x = func() { os.Exit(1) }\nfunc init() { x() }"}, "os.Exit"},
		"the init of a dependency":                     {map[string]string{"p": "import _ \"m/q\"", "q": "import \"os\"\nfunc init() { os.Remove(\"f\") }"}, "os.Remove"},
		"a worker of a dependency, given what p declares": {map[string]string{
			"p": "import (\"m/q\"; \"os\")\ntype job struct{}\nfunc (job) Do() { os.Exit(1) }\nfunc F() { q.Jobs <- job{} }",
			"q": "type Job interface{ Do() }\nvar Jobs = make(chan Job)\nfunc init() { go func() { for j := range Jobs { j.Do() } }() }",
		}, "job.Do uses os.Exit"},
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, tt.files)
			said := ""
			for path := range tt.files {
				if effect := a.StartReach("m/p", "m/"+path); effect != nil {
					said += effect.Error() + "\n"
				}
			}
			if (said == "") != (tt.says == "") || !strings.Contains(said, tt.says) {
				t.Errorf("got %q", said)
			}
		})
	}
}

// Func and Init answer as they did, whatever Reach was asked before.
func TestReachLeavesFuncAsItIs(t *testing.T) {
	a := analyzer(t, map[string]string{"p": "var n int\nfunc F() int { n++; return n }\nfunc G(s string) int { return len(s) }\nfunc init() { go func() {}() }"})
	for _, name := range []string{"F", "G"} {
		_, _, _ = a.Reach("m/p", "m/p", name)
	}
	if effect := a.StartReach("m/p", "m/p"); effect != nil {
		t.Errorf("the start: %v", effect)
	}
	if _, effect := a.Func("m/p", "F"); effect == nil {
		t.Error("F has no effect")
	}
	if extent, j, effect := a.Reach("m/p", "m/p", "G"); extent != goeffect.NoEffect || effect != nil || j.Source == "" {
		t.Errorf("G: %v, %v", extent, effect)
	}
	if a.Init("m/p") == nil {
		t.Error("Init takes a goroutine")
	}
}

// What is allowed though it uses unsafe is told, since memory it breaks may end
// the program.
func TestReachTellsOfUnsafe(t *testing.T) {
	a := analyzer(t, map[string]string{"p": `import "unsafe"
func text(b []byte) string { return unsafe.String(&b[0], len(b)) }
func F(b []byte) string { return text(b) }
var n int
func G() int { n++; return n + int(unsafe.Sizeof(n)) }`})
	if _, j, effect := a.Reach("m/p", "m/p", "F"); j == nil || j.Unsafe == nil || !strings.Contains(j.Unsafe.Error(), "p/f.go:3: text uses unsafe") {
		t.Errorf("F: %+v, %v", j, effect)
	}
	if _, j, effect := a.Reach("m/p", "m/p", "G"); j == nil || j.Unsafe != nil {
		t.Errorf("G: %+v, %v", j, effect)
	}
}

// Each name listed of the standard library is one it has.
func TestContainedNamesAreThere(t *testing.T) {
	for path, names := range goeffect.ContainedNames() {
		p, err := std.Import(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		for _, name := range names {
			typ, method, isMethod := strings.Cut(name, ".")
			obj := p.Scope().Lookup(typ)
			if obj != nil && isMethod {
				obj, _, _ = types.LookupFieldOrMethod(types.NewPointer(obj.Type()), true, p, method)
			}
			if obj == nil {
				t.Errorf("%s has no %s", path, name)
			}
		}
	}
}

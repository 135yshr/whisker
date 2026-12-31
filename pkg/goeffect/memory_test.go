package goeffect_test

import (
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
		"what is read of JSON": `import "encoding/json"
type v struct{ A int }
func F(s string) (*v, error) { x := &v{}; err := json.Unmarshal([]byte(s), x); return x, err }`,
		"random numbers of a seed that is written": `import "math/rand"
func F(n int64) int { return rand.New(rand.NewSource(n)).Intn(10) }`,
		"a time in the zone of the program": `import "time"
func F(n int64) string { return time.Unix(n, 0).String() }`,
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
		"a file":                   {"import \"os\"\nfunc F(s string) error { return os.Remove(s) }", "F uses os.Remove"},
		"the environment":          {"import \"os\"\nfunc F(s string) string { return os.Getenv(s) }", "os.Getenv"},
		"standard output":          {"import \"fmt\"\nfunc F(s string) { fmt.Println(s) }", "fmt.Println"},
		"a builtin that prints":    {"func F(s string) { println(s) }", "F prints"},
		"the clock":                {"import \"time\"\nfunc F() int64 { return time.Now().Unix() }", "time.Now"},
		"a wait":                   {"import \"time\"\nfunc F() { <-time.After(1) }", "time.After"},
		"a random number":          {"import \"math/rand\"\nfunc F() int { return rand.Int() }", "rand.Int"},
		"the end of the program":   {"import \"os\"\nfunc F() { os.Exit(0) }", "os.Exit"},
		"a signal":                 {"import (\"os\"; \"os/signal\")\nfunc F() { signal.Notify(make(chan os.Signal, 1)) }", "signal.Notify"},
		"unsafe":                   {"import \"unsafe\"\nfunc F(s string) *byte { return unsafe.StringData(s) }", "uses unsafe"},
		"a callee":                 {"import \"os\"\nfunc g() { os.Exit(0) }\nfunc F() { g() }", "g uses os.Exit"},
		"a write that is deferred": {"import \"os\"\nfunc F(s string) { defer os.WriteFile(s, nil, 0o600) }", "os.WriteFile"},
		"a goroutine":              {"import \"os\"\nfunc F(s string) { go func() { os.Remove(s) }() }", "os.Remove"},
		"a function value of a package variable": {`import "os"
var remove = os.Remove
func F(s string) error { return remove(s) }`, "os.Remove"},
		"a table of functions": {`import "os"
var table = map[string]func(string) string{"env": func(s string) string { return os.Getenv(s) }}
func F(s string) string { return table[s](s) }`, "os.Getenv"},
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
		"a method reflect finds": {`import "reflect"
func F(v any, name string) { reflect.ValueOf(v).MethodByName(name).Call(nil) }`, "MethodByName"},
		"a method an interface over reflect finds": {`import "reflect"
type finder interface{ Method(int) reflect.Method }
func F(v any) { var f finder = reflect.TypeOf(v); f.Method(0).Func.Call(nil) }`, "Method"},
		"a method fmt calls": {`import ("fmt"; "os")
type v struct{}
func (v) String() string { return os.Getenv("X") }
func F() string { return fmt.Sprint([]any{v{}}) }`, "v.String uses os.Getenv"},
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
		"a method of a value a function of the standard library is given by name": {`import ("fmt"; "os")
type v struct{}
func (v) String() string { return os.Getenv("X") }
func F() string { say := fmt.Sprint; return say(v{}) }`, "v.String uses os.Getenv"},
		"a method fmt calls of an element of a value behind an interface": {`import ("fmt"; "os")
type v struct{}
func (v) String() string { return os.Getenv("X") }
type list []v
func (l list) Len() int { return len(l) }
type sized interface{ Len() int }
func F() string { var s sized = list{{}}; return fmt.Sprint(s) }`, "v.String uses os.Getenv"},
		"a type of the standard library in a struct with no name": {`import ("os/exec"; "reflect")
func F() any { h := struct{ C exec.Cmd }{}; return reflect.ValueOf(&h).Elem().Field(0).Addr().Interface() }`, "exec.Cmd"},
		"a method of the text of a panic": {`import "os"
type v struct{}
func (v) Error() string { return os.Getenv("X") }
func F() { panic(v{}) }`, "v.Error uses os.Getenv"},
		"a method of the error it gives": {`import "os"
type v struct{}
func (v) Error() string { return os.Getenv("X") }
var kept error
func Keep() { kept = v{} }
func F() error { return kept }`, "v.Error uses os.Getenv"},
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
		"a variable that is worked out":                {map[string]string{"p": "import \"os\"\nvar home = os.Getenv(\"HOME\")"}, "os.Getenv"},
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

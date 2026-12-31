package goeffect_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goeffect"
)

// A method called through an interface is that of whatever is in it. These hold
// the functions F for which that is a type of the standard library, or one whose
// methods are not written as those of the interface are.

const runner = `type runner interface{ Run() error }
`

const generic = `import "os"
type I[T any] interface{ Do(T) }
type A struct{}
func (A) Do(int) { os.WriteFile("f", nil, 0o600) }
`

func TestBehindAnInterface(t *testing.T) {
	for name, c := range map[string]struct{ src, says string }{
		"a literal": {`import "os/exec"
` + runner + `func F(n int) bool { var r runner = &exec.Cmd{Path: "x"}; return r.Run() == nil }`, "exec.Cmd.Run"},
		"new": {`import "os/exec"
` + runner + `func F(n int) bool { return run(new(exec.Cmd)) }
func run(r runner) bool { return r.Run() == nil }`, "exec.Cmd.Run"},
		"a variable": {`import "os/exec"
` + runner + `func F(n int) bool { var c exec.Cmd; var r runner = &c; return r.Run() == nil }`, "exec.Cmd.Run"},
		"a type argument": {`import "os/exec"
` + runner + `func start[T any, P interface{ *T; runner }]() bool { var c T; return P(&c).Run() == nil }
func F(n int) bool { return start[exec.Cmd]() }`, "exec.Cmd.Run"},
		"a type argument, asserted": {`import "os/exec"
` + runner + `func start[T any]() bool { r, ok := any(new(T)).(runner); return ok && r.Run() == nil }
func F(n int) bool { return start[exec.Cmd]() }`, "exec.Cmd.Run"},
		"an argument of a generic type": {`import "os/exec"
` + runner + `type box[T any] struct{ v T }
func (b *box[T]) run() bool { r, ok := any(&b.v).(runner); return ok && r.Run() == nil }
func F(n int) bool { return (&box[exec.Cmd]{}).run() }`, "exec.Cmd.Run"},
		"an element": {`import "os/exec"
` + runner + `func F(n int) bool { var r runner; for _, r = range []*exec.Cmd{{Path: "x"}} { r.Run() }; return true }`, "exec.Cmd.Run"},
		"a field": {`import "os/exec"
` + runner + `type T struct{ in struct{ c exec.Cmd } }
func F(n int) bool { var t T; var r runner = &t.in.c; return r.Run() == nil }`, "exec.Cmd.Run"},
		"what a type embeds": {`import "os/exec"
` + runner + `type T struct{ exec.Cmd }
func F(n int) bool { var r runner = &T{}; return r.Run() == nil }`, "exec.Cmd.Run"},
		"a package variable": {`import "os/exec"
` + runner + `var r runner = &exec.Cmd{Path: "x"}
func F(n int) bool { return r.Run() == nil }`, "exec.Cmd"},
		"an error": {`import "os/exec"
type evil struct{}
func (evil) Error() string { return "" }
func say(err error) string { return err.Error() }
func F(n int) string { return say(&exec.Error{Err: evil{}}) }`, "exec.Error"},
		"a method that is not known, of a package that is": {`import "time"
type closer interface{ Stop() bool }
func F(n int) bool { var c closer = &time.Timer{}; return c.Stop() }`, "time.Timer.Stop"},
		"a generic interface": {generic + `func call[T any](x I[T], v T) { x.Do(v) }
func F(n int) bool { call[int](A{}, n); return true }`, "os.WriteFile"},
		"a generic interface, inferred": {generic + `func call[T any, D I[T]](x D, v T) { x.Do(v) }
func F(n int) bool { call(A{}, n); return true }`, "os.WriteFile"},
		"an interface with no name": {generic + `func call[T any](x interface{ Do(T) }, v T) { x.Do(v) }
func F(n int) bool { call[int](A{}, n); return true }`, "os.WriteFile"},
		"a struct with no name": {generic + `func call[T any](x I[T], v T) { x.Do(v) }
func F(n int) bool { call[int](struct{ A }{}, n); return true }`, "os.WriteFile"},
		"a type of a generic function": {`import "os"
type I interface{ Do(int) }
type B[T any] struct{}
func (B[T]) Do(T) { os.WriteFile("f", nil, 0o600) }
func call[T any](v T) { type local struct{ B[T] }; if x, ok := any(local{}).(I); ok { x.Do(1) } }
func F(n int) bool { call(n); return true }`, "os.WriteFile"},
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, map[string]string{"p": c.src})
			if _, effect := a.Func("m/p", "F"); effect == nil || !strings.Contains(effect.What, c.says) {
				t.Errorf("Func answers %v", effect)
			}
			if extent, _, effect := a.Reach("m/p", "m/p", "F"); extent != goeffect.Outside {
				t.Errorf("Reach answers %v, %v", extent, effect)
			}
		})
	}
}

// TestBehindAnInterfaceElsewhere asks the other questions that rest on the same.
func TestBehindAnInterfaceElsewhere(t *testing.T) {
	src := `import "os/exec"
` + runner + `func run(r runner) bool { return r.Run() == nil }
var V = run(&exec.Cmd{})
type T struct{ N int }
func (T) String() string { run(&exec.Cmd{}); return "" }`
	a := analyzer(t, map[string]string{"p": src})
	for name, effect := range map[string]*goeffect.Effect{"Init": a.Init("m/p"), "Text": a.Text("m/p", "T")} {
		if effect == nil || !strings.Contains(effect.What, "exec.Cmd.Run") {
			t.Errorf("%s answers %v", name, effect)
		}
	}
}

// TestKnownBehindAnInterface holds functions that stay answered for.
func TestKnownBehindAnInterface(t *testing.T) {
	for name, src := range map[string]string{
		"a builder": `import "strings"
type writer interface{ WriteString(string) (int, error); String() string }
func say(w writer, s string) string { w.WriteString(s); return w.String() }
func F(s string) string { return say(&strings.Builder{}, s) }`,
		"a duration": `import ("fmt"; "time")
func say(s fmt.Stringer) string { return s.String() }
func F(n int) string { return say(time.Duration(n)) }`,
		"one that is not known and has no such method": `import "sync"
type shape interface{ area() int }
type sq struct{ mu [0]sync.Mutex; n int }
func (s *sq) area() int { return s.n * s.n }
func F(n int) int { var s shape = &sq{n: n}; return s.area() }`,
		"a generic interface": `type I[T any] interface{ Do(T) T }
type A struct{}
func (A) Do(n int) int { return n + 1 }
func call[T any](x I[T], v T) T { return x.Do(v) }
func F(n int) int { return call[int](A{}, n) }`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, effect := analyzer(t, map[string]string{"p": src}).Func("m/p", "F"); effect != nil {
				t.Errorf("refused: %v", effect)
			}
		})
	}
}

// TestAnErrorOfTheStandardLibraryThatIsChanged holds one that outlives the call,
// in a variable whose type is error.
func TestAnErrorOfTheStandardLibraryThatIsChanged(t *testing.T) {
	src := `import ("errors"; "net/url")
func mk() error { return &url.Error{Op: "a"} }
var e = mk()
func F(n int) string { var u *url.Error; if errors.As(e, &u) { u.Op += "x"; return u.Op }; return "" }`
	if _, effect := analyzer(t, map[string]string{"p": src}).Func("m/p", "F"); effect == nil || !strings.Contains(effect.What, "url.Error") {
		t.Errorf("Func answers %v", effect)
	}
}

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

const boxed = `type box[T any] struct{ v T }
func (b *box[T]) held() any { return &b.v }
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
		"an argument of a generic type that is embedded": {`import "os/exec"
` + runner + boxed + `type T struct{ box[exec.Cmd] }
func F(n int) bool { var t T; return t.held().(runner).Run() == nil }`, "exec.Cmd"},
		"one embedded by its pointer, deeper": {`import "os/exec"
` + runner + boxed + `type mid struct{ *box[exec.Cmd] }
type T struct{ *mid }
func F(n int) bool { return run(new(T)) }
func run(t *T) bool { return t.held().(runner).Run() == nil }`, "exec.Cmd"},
		"one embedded in what an interface holds": {`import "os/exec"
` + runner + boxed + `type T struct{ box[exec.Cmd] }
func F(n int) bool { var h interface{ held() any } = new(T); return h.held().(runner).Run() == nil }`, "exec.Cmd"},
		"one embedded in a struct with no name": {`import "os/exec"
` + runner + boxed + `type mid struct{ box[exec.Cmd] }
func F(n int) bool { var t struct{ mid }; return t.held().(runner).Run() == nil }`, "exec.Cmd"},
		"a package variable": {`import "os/exec"
` + runner + `var r runner = &exec.Cmd{Path: "x"}
func F(n int) bool { return r.Run() == nil }`, "exec.Cmd"},
		"an error": {`import "os/exec"
func say(err error) string { return err.Error() }
func F(n int) string { return say(&exec.ExitError{}) }`, "Error"},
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

const evil = `import ("bufio"; "bytes"; "io"; "math/big"; "os"; "strings")
type evil struct{}
func (evil) Write(b []byte) (int, error) { return len(b), os.WriteFile("f", b, 0o600) }
func (evil) Read(b []byte) (int, error) { return 0, os.WriteFile("f", nil, 0o600) }
var ( _ bufio.Reader; _ bytes.Buffer; _ io.Reader; _ big.Int; _ strings.Reader )
type wt interface{ WriteTo(io.Writer) (int64, error) }
`

// A known method of the standard library behind an interface calls what it is
// given, or holds, as it does where it is called by its name.
func TestWhatIsBehindAnInterfaceCallsBack(t *testing.T) {
	for name, c := range map[string]struct{ src, says string }{
		"an argument": {`func F(n int) bool { return to(bytes.NewBufferString("x")) }
func to(w wt) bool { _, err := w.WriteTo(evil{}); return err == nil }`, "os.WriteFile"},
		"an argument that is an interface": {`func F(n int) bool { return to(bytes.NewBufferString("x"), evil{}) }
func to(w wt, out io.Writer) bool { _, err := w.WriteTo(out); return err == nil }`, "os.WriteFile"},
		"an argument that holds one": {`func F(n int) bool { return to(bytes.NewBufferString("x")) }
type more struct{ in evil }
func (m more) Write(b []byte) (int, error) { return m.in.Write(b) }
func to(w wt) bool { _, err := w.WriteTo(more{}); return err == nil }`, "os.WriteFile"},
		"another method": {`type rf interface{ ReadFrom(io.Reader) (int64, error) }
func F(n int) bool { return from(&bytes.Buffer{}) }
func from(r rf) bool { _, err := r.ReadFrom(evil{}); return err == nil }`, "os.WriteFile"},
		"a method that is used as a value": {`func F(n int) bool { return to(bytes.NewBufferString("x")) }
func to(w wt) bool { f := w.WriteTo; _, err := f(evil{}); return err == nil }`, "bytes.Buffer.WriteTo"},
		"a method expression": {`func F(n int) bool { return to(bytes.NewBufferString("x")) }
func to(w wt) bool { _, err := wt.WriteTo(w, evil{}); return err == nil }`, "bytes.Buffer.WriteTo"},
		"what a type embeds": {`type more interface{ wt; Len() int }
type T struct{ wt }
func (T) Len() int { return 0 }
func F(n int) bool { return to(T{strings.NewReader("x")}) }
func to(w more) bool { _, err := w.WriteTo(evil{}); return err == nil }`, "os.WriteFile"},
		"a generic interface": {`type gen[T any] interface{ WriteTo(T) (int64, error) }
func F(n int) bool { return to[io.Writer](bytes.NewBufferString("x"), evil{}) }
func to[T any](w gen[T], out T) bool { _, err := w.WriteTo(out); return err == nil }`, "a value whose type is not told"},
		"a constraint": {`func F(n int) bool { return to(bytes.NewBufferString("x")) }
func to[W wt](w W) bool { _, err := w.WriteTo(evil{}); return err == nil }`, "os.WriteFile"},
		"what a call back calls back": {`type evil2 struct{ in wt }
func (e evil2) Write(b []byte) (int, error) { _, err := e.in.WriteTo(evil{}); return len(b), err }
func F(n int) bool { return to(bytes.NewBufferString("x")) }
func to(w wt) bool { _, err := w.WriteTo(evil2{w}); return err == nil }`, "os.WriteFile"},
		"what the value holds, in a literal": {`func F(n int) bool { return read(&io.LimitedReader{R: evil{}, N: 1}) }
func read(r io.Reader) bool { _, err := r.Read(make([]byte, 1)); return err == nil }`, "os.WriteFile"},
		"what the value was made with": {`func F(n int) bool { return read(bufio.NewReader(evil{})) }
func read(r io.Reader) bool { _, err := r.Read(make([]byte, 1)); return err == nil }`, "os.WriteFile"},
		"what the value is given by a method": {`type resetter interface{ Reset(io.Reader); ReadByte() (byte, error) }
func F(n int) bool { return read(bufio.NewReader(strings.NewReader("x"))) }
func read(r resetter) bool { r.Reset(evil{}); _, err := r.ReadByte(); return err == nil }`, "os.WriteFile"},
		"a function": {`type splitter interface{ Split(bufio.SplitFunc); Scan() bool }
func F(n int) bool { return scan(bufio.NewScanner(strings.NewReader("x"))) }
func cut(b []byte, end bool) (int, []byte, error) { return 0, nil, os.WriteFile("f", b, 0o600) }
func scan(s splitter) bool { s.Split(cut); return s.Scan() }`, "os.WriteFile"},
		"what it gives": {`type maker interface{ Reader() io.Reader }
type T struct{}
func (T) Reader() io.Reader { return io.TeeReader(strings.NewReader("x"), evil{}) }
func F(n int) bool { var m maker = T{}; _, err := m.Reader().Read(make([]byte, 1)); return err == nil }`, "os.WriteFile"},
		"an argument that is changed": {`type divider interface{ DivMod(x, y, m *big.Int) (*big.Int, *big.Int) }
var kept = big.NewInt(1)
func F(n int) string { return div(new(big.Int)) }
func div(d divider) string { a, _ := d.DivMod(big.NewInt(7), big.NewInt(4), kept); return a.String() }`, "kept"},
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, map[string]string{"p": evil + c.src})
			if _, effect := a.Func("m/p", "F"); effect == nil || !strings.Contains(effect.What, c.says) {
				t.Errorf("Func answers %v", effect)
			}
		})
	}
}

// What the standard library puts in an interface may be of a type that no program
// can name, and that has more methods than the interface says.
func TestAHiddenTypeBehindAnInterfaceCallsBack(t *testing.T) {
	const more = `type rf interface{ ReadFrom(io.Reader) (int64, error) }
type calm struct{}
func (calm) Read(b []byte) (int, error) { return 0, io.EOF }
`
	for name, c := range map[string]struct{ src, says string }{
		"a variable":                            {`func F(n int) bool { _, err := io.Discard.(rf).ReadFrom(evil{}); return err == nil }`, "os.WriteFile"},
		"by an interface of the library":        {`func F(n int) bool { _, err := io.Discard.(io.ReaderFrom).ReadFrom(evil{}); return err == nil }`, "os.WriteFile"},
		"by one with no name":                   {`func F(n int) bool { x, ok := io.Discard.(interface{ ReadFrom(io.Reader) (int64, error) }); if ok { x.ReadFrom(evil{}) }; return ok }`, "os.WriteFile"},
		"what a function gives":                 {`func F(n int) bool { _, err := io.MultiReader(calm{}).(wt).WriteTo(evil{}); return err == nil }`, "os.WriteFile"},
		"what a function used as a value gives": {`func F(n int) bool { mk := io.NopCloser; _, err := mk(strings.NewReader("x")).(wt).WriteTo(evil{}); return err == nil }`, "io.NopCloser"},
		"what it holds":                         {`func F(n int) bool { _, err := io.NopCloser(strings.NewReader("x")).(wt).WriteTo(evil{}); return err == nil }`, "os.WriteFile"},
		"in a field": {`type T struct{ io.Writer }
func F(n int) bool { h := T{io.Discard}; var w io.Writer = h.Writer; _, err := w.(rf).ReadFrom(evil{}); return err == nil }`, "os.WriteFile"},
		"in a package variable": {`var out io.Writer = io.Discard
func F(n int) bool { _, err := out.(rf).ReadFrom(evil{}); return err == nil }`, "what it holds is not told"},
		"given to another function": {`func F(n int) bool { return from(io.Discard, evil{}) }
func from(w io.Writer, r io.Reader) bool { _, err := w.(rf).ReadFrom(r); return err == nil }`, "os.WriteFile"},
		"given to a method the library calls": {`type T struct{}
func (T) Format(s fmt.State, c rune) { s.(rf).ReadFrom(evil{}) }
func (T) String() string { return "" }
func F(n int) string { return fmt.Sprintf("%s", T{}) }`, "os.WriteFile"},
		"a method that is used as a value": {`func F(n int) bool { f := io.Discard.(rf).ReadFrom; _, err := f(evil{}); return err == nil }`, "ReadFrom of an interface as a value"},
		"an argument of a type parameter": {`type from[T any] interface{ ReadFrom(T) (int64, error) }
func F(n int) bool { return read[io.Reader](evil{}) }
func read[T any](v T) bool { _, err := io.Discard.(from[T]).ReadFrom(v); return err == nil }`, "os.WriteFile"},
		"an argument whose type is not told": {`type puts interface{ Put(any) }
func F(n int) bool { var x any = n; p, ok := io.Discard.(puts); if ok { p.Put(x) }; return ok }`, "a value whose type is not told"},
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(evil+more, `"io"`, `"fmt"; "io"`, 1) + "var _ fmt.State\n" + c.src
			if _, effect := analyzer(t, map[string]string{"p": src}).Func("m/p", "F"); effect == nil || !strings.Contains(effect.What, c.says) {
				t.Errorf("Func answers %v", effect)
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
		"what is given to a method, and has no effect": `import ("bytes"; "io"; "strings")
type wt interface{ WriteTo(io.Writer) (int64, error) }
type count struct{ n int }
func (c *count) Write(b []byte) (int, error) { c.n += len(b); return len(b), nil }
func F(s string) int { return to(bytes.NewBufferString(s)) + to(strings.NewReader(s)) }
func to(w wt) int { var c count; var b bytes.Buffer; w.WriteTo(&c); w.WriteTo(&b); return c.n + b.Len() }`,
		"what is given to a method of a type that is hidden, and has no effect": `import "io"
type rf interface{ ReadFrom(io.Reader) (int64, error) }
type calm struct{}
func (calm) Read(b []byte) (int, error) { return 0, io.EOF }
func F(n int) bool { _, err := io.Discard.(rf).ReadFrom(calm{}); return err == nil }`,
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

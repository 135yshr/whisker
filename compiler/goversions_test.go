package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/runtime/observe"
)

// twoVersions reads example.com/lib at v1.0.0 and v1.1.0, which hold older and
// newer, each needing example.com/dep at that version, which holds the two deps.
//
// Not parallel: it sets what the Go commands it runs read.
func twoVersions(t *testing.T, older, newer string, deps [2]string) (was, now *GoVersion) {
	t.Helper()
	short.Skip(t)
	modules := map[string]map[string]string{}
	for i, source := range []string{older, newer} {
		version := []string{"v1.0.0", "v1.1.0"}[i]
		mod := "module example.com/lib\n\ngo 1.22\n"
		if deps[i] != "" {
			mod += "\nrequire example.com/dep " + version + "\n"
			modules["example.com/dep@"+version] = map[string]string{"go.mod": "module example.com/dep\n\ngo 1.22\n", "dep.go": deps[i]}
		}
		modules["example.com/lib@"+version] = map[string]string{"go.mod": mod, "lib.go": source}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, modules))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	read := func(version string) *GoVersion {
		v, err := New(nil).ReadGoVersion(filepath.Join(t.TempDir(), "compare.wsk"), "example.com/lib", version)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(v.Close)
		return v
	}
	return read("v1.0.0"), read("v1.1.0")
}

func TestWhatTwoVersionsHaveAlikeIsToldByWhatItIs(t *testing.T) {
	const older = `package lib

import "example.com/dep"

const (
	A = iota
	B
)

const C = 7

type T struct{ n int }

func New(n int) *T { return &T{n} }

func (t *T) Add(n int) { t.n += B * n }
func (t *T) Inc()      { t.n += C }
func (t *T) Get() int  { return t.n }

func Calls(f func(x int) int) int     { return f(1) }
func Names[T any](v struct{ T int })  {}
func Order[K comparable, V int](m map[K]V, more ...byte) {}

type Deep struct{ dep.Inner }

func Make(n int) *Deep { return &Deep{dep.Inner{N: n}} }

type hidden struct{ n int }

func Hide(n int) *hidden { return &hidden{n} }

func Both(xs []*hidden, y *hidden) int { return len(xs) + y.n }

type Box[T any] struct{ x T }

func (b *Box[T]) Len() int { return 0 }

type Fail[T any] struct{ X T }

func (Fail[T]) Error() string { return "fail" }
func (Fail[T]) Unwrap() error { return nil }
`
	newer := strings.NewReplacer(
		"	A = iota\n", "	Z = iota\n	A = iota\n",
		"f func(x int) int", "f func(y int) int",
		"Names[T any]", "Names[U any]",
		"Order[K comparable, V int](m map[K]V, more ...byte)", "Order[A comparable, B int](m map[A]B, more ...uint8)",
	).Replace(older)
	const dep = `package dep

type Inner struct{ N int }

func (i Inner) Value() int { return i.N }
func (i Inner) Twice() int { return i.N * 2 }
`
	was, now := twoVersions(t, older, newer, [2]string{dep, strings.Replace(dep, "return i.N }", "return i.N + 1 }", 1)})
	if names := SharedErrors(was, now); names.types["example.com/lib.Fail"] != "lib.Fail" || !slices.Contains(names.opened, "example.com/lib.Fail") {
		t.Errorf("an error of a generic type: %v, %v", names.types, names.opened)
	}

	p := &planner{older: was, newer: now, making: map[string]bool{}, used: map[string]Used{}, refused: map[string]string{}}
	if p.unchanged("T.Add") || !p.unchanged("T.Inc") {
		t.Error("a constant is not told by its value")
	}
	for _, key := range []string{"Calls", "Names", "Order"} {
		if x, y := was.Function(key).Signature, now.Function(key).Signature; x == "" || x != y {
			t.Errorf("%s: %q and %q", key, x, y)
		}
	}
	if looks := Looks(was, now)["example.com/lib.Deep"]; !slices.Equal(looks, []string{"Twice"}) {
		t.Errorf("looks of Deep: %v", looks)
	}

	call, why := Plan(was, now, "Both")
	if why != "" || !slices.Equal(call.Observed.Makers, []string{"", "Hide"}) ||
		!slices.ContainsFunc(call.Observed.Uses, func(u Used) bool { return u.Name == "Hide" }) {
		t.Errorf("Both: %s %+v", why, call.Observed)
	}
	box, why := Plan(was, now, "Box.Len")
	if why != "" {
		t.Fatalf("Box.Len: %s", why)
	}
	bin, err := was.Build([]Observed{call.Observed, box.Observed}, nil, nil, ErrorNames{})
	if err != nil {
		t.Fatal(err)
	}
	o, err := NewObserver(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	for key, tokens := range map[string][]string{
		"Both":    {`[("m","Hide",1)]`, "2"},
		"Box.Len": {`("s")`},
	} {
		if got := o.Call("", key, tokens); got.Kind != observe.OK {
			t.Errorf("%s: %+v", key, got)
		}
	}
}

func TestACallToAProgramThatNeverStartsIsEndedInTime(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	if err := os.WriteFile(source, []byte("package main\n\nfunc init() { for {} }\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "stuck.exe")
	if out, err := exec.Command("go", "build", "-o", bin, source).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	o, err := NewObserver(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	o.stopped = stoppedTime // so that a call has laterCallTime
	done := make(chan observe.Obs, 1)
	go func() { done <- o.Call("", "F", []string{strings.Repeat("x", 1<<20)}) }()
	select {
	case got := <-done:
		if got.Kind != observe.Stopped {
			t.Errorf("%+v", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the call is not ended")
	}
}

// A value made to meet an interface is made by code both versions compile, and a
// method is called to look into a value only where both run the same one.
func TestAValueOfAnInterfaceIsMadeOfWhatBothVersionsHave(t *testing.T) {
	const older = `package lib

import "bytes"

type Gone struct{ N int }

func (g Gone) M() int { return g.N }

type Moved struct{ N int }

func (m Moved) M() int { return m.N }

type Kept struct{ N int }

func (k Kept) M() int { return k.N }

func F(x interface{ M() int }) int { return x.M() }

type Buffered struct{ bytes.Buffer }

func New(s string) *Buffered {
	b := &Buffered{}
	b.WriteString(s)
	return b
}
`
	newer := strings.NewReplacer(
		"type Gone struct{ N int }\n\nfunc (g Gone) M() int { return g.N }\n\n", "",
		"func (m Moved) M()", "func (m *Moved) M()",
	).Replace(older) + "\nfunc (b *Buffered) Len() int { return 100 + b.Buffer.Len() }\n"
	was, now := twoVersions(t, older, newer, [2]string{})
	call, why := Plan(was, now, "F")
	if why != "" {
		t.Fatalf("F: %s", why)
	}
	var made []string
	for _, u := range call.Observed.Uses {
		made = append(made, u.Name)
	}
	if want := []string{compare.AsMaker + "Kept"}; !slices.Equal(made, want) {
		t.Errorf("F is given %q, want %q", made, want)
	}
	for _, v := range []*GoVersion{was, now} {
		if _, err := v.Build([]Observed{call.Observed}, nil, nil, ErrorNames{}); err != nil {
			t.Error(err)
		}
	}
	looks := Looks(was, now)["example.com/lib.Buffered"]
	if slices.Contains(looks, "Len") || !slices.Contains(looks, "Cap") {
		t.Errorf("looks of Buffered: %v", looks)
	}
}

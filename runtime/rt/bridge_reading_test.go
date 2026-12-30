package rt_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// tree points back at itself, the way an HTML node or a syntax tree does.
type tree struct {
	Name   string
	Parent *tree
	Kids   []*tree
	Next   *tree
	Prev   *tree
}

// A value that points back at itself must be read, not followed forever: the
// stack overflow that followed ended the whole program, and no gag catches it.
func TestAValueThatPointsBackAtItselfIsRead(t *testing.T) {
	t.Parallel()
	root := &tree{Name: "root"}
	var prev *tree
	for i := range 500 {
		kid := &tree{Name: fmt.Sprint("kid", i), Parent: root, Prev: prev}
		if prev != nil {
			prev.Next = kid
		}
		root.Kids = append(root.Kids, kid)
		prev = kid
	}

	got := rt.CallGo("parse", func() *tree { return root })
	m, ok := got.(*rt.Map)
	if !ok {
		t.Fatalf("got %T, want a Dict", got)
	}
	if dictAt(m, "name").String() != "root" {
		t.Errorf("name = %s, want root", dictAt(m, "name"))
	}
	// What loops back is held, and is still the same Go value to hand on.
	kids := dictAt(m, "kids").(*rt.List)
	first := kids.Items[0].(*rt.Map)
	if _, held := dictAt(first, "parent").(*rt.Opaque); !held {
		t.Errorf("parent = %T, want it held", dictAt(first, "parent"))
	}
	_ = got.String() // printing it must end too
}

type link struct {
	N    int
	Next *link
}

// A chain deeper than the reading goes is held past that depth rather than
// followed to the end of the stack.
func TestAVeryLongChainIsHeldBeyondADepth(t *testing.T) {
	t.Parallel()
	var head *link
	for i := range 100000 {
		head = &link{N: i, Next: head}
	}
	got := rt.CallGo("chain", func() *link { return head })
	if _, ok := got.(*rt.Map); !ok {
		t.Fatalf("got %T, want a Dict", got)
	}
	_ = got.String()
}

func TestAUint64IsAUIntWhateverItsSize(t *testing.T) {
	t.Parallel()
	big := rt.CallGo("sum", func() uint64 { return math.MaxUint64 })
	if strings.Contains(big.String(), "-") || !strings.Contains(big.String(), "18446744073709551615") {
		t.Fatalf("got %q, want the number it is", big.String())
	}
	// It is a number a program can use, and it goes back as it came.
	back := rt.CallGo("format", func(u uint64) string { return fmt.Sprint(u) }, big)
	if back.String() != "18446744073709551615" {
		t.Errorf("round trip gave %q", back.String())
	}
	if u, ok := big.(*rt.UInt); !ok || u.Val != math.MaxUint64 {
		t.Errorf("got %T %s, want the UInt", big, big)
	}
	// A small one is a UInt too: the type does not depend on the value.
	small := rt.CallGo("small", func() uint64 { return 7 })
	if u, ok := small.(*rt.UInt); !ok || u.Val != 7 {
		t.Errorf("got %T %s, want the UInt 7", small, small)
	}
	for name, v := range map[string]rt.Value{
		"uint":    rt.CallGo("u", func() uint { return 7 }),
		"uintptr": rt.CallGo("p", func() uintptr { return 7 }),
	} {
		if _, ok := v.(*rt.UInt); !ok {
			t.Errorf("%s: got %T, want a UInt", name, v)
		}
	}
	// The narrower unsigned kinds always fit an Int and stay one.
	for name, v := range map[string]rt.Value{
		"uint8":  rt.CallGo("a", func() uint8 { return 7 }),
		"uint16": rt.CallGo("b", func() uint16 { return 7 }),
		"uint32": rt.CallGo("c", func() uint32 { return 7 }),
	} {
		if _, ok := v.(*rt.Int); !ok {
			t.Errorf("%s: got %T, want an Int", name, v)
		}
	}
	// A list of them is a list of UInts.
	list := rt.CallGo("l", func() []uint64 { return []uint64{1, math.MaxUint64} })
	if l, ok := list.(*rt.List); !ok || len(l.Items) != 2 || l.Items[1].(*rt.UInt).Val != math.MaxUint64 {
		t.Errorf("got %v", list)
	}
}

// A parameter that is a uint, uint64 or uintptr takes a UInt and nothing else:
// an Int does not go in, as it does not between the two in a program.
func TestAWideUnsignedParameterTakesOnlyAUInt(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]any{
		"uint64":  func(u uint64) string { return fmt.Sprint(u) },
		"uint":    func(u uint) string { return fmt.Sprint(u) },
		"uintptr": func(u uintptr) string { return fmt.Sprint(u) },
	} {
		if got := rt.CallGo(name, fn, rt.NewUInt(5)); got.String() != "5" {
			t.Errorf("%s: got %q", name, got.String())
		}
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("%s: an Int went into a UInt parameter", name)
				}
			}()
			rt.CallGo(name, fn, rt.NewInt(5))
		}()
	}
	// The narrower kinds take an Int, as they did, and not a UInt.
	if got := rt.CallGo("u32", func(u uint32) string { return fmt.Sprint(u) }, rt.NewInt(5)); got.String() != "5" {
		t.Errorf("uint32: got %q", got.String())
	}
}

func TestUintptrAndArraysCanBePassed(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("ptr", func(p uintptr) uintptr { return p + 1 }, rt.NewUInt(4))
	if got.String() != "5" {
		t.Errorf("uintptr: got %q", got.String())
	}
	list := rt.NewList(rt.NewInt(127), rt.NewInt(0), rt.NewInt(0), rt.NewInt(1))
	got = rt.CallGo("addr", func(a [4]byte) string { return fmt.Sprint(a[0], a[3]) }, list)
	if got.String() != "127 1" {
		t.Errorf("array: got %q", got.String())
	}
	got = defectOf(t, func() rt.Value {
		return rt.CallGo("addr", func(a [4]byte) string { return "" }, rt.NewList(rt.NewInt(1)))
	})
	if _, failed := got.(*rt.Failure); !failed {
		t.Errorf("a list of the wrong length should be a defect, got %s", got)
	}
}

// What was read out of Go is handed to a call taking anything as the Go value
// it was, not as the Dict it read as.
func TestWhatWasReadGoesIntoAnyAsItself(t *testing.T) {
	t.Parallel()
	u, _ := url.Parse("https://example.com/a")
	made := rt.CallGo("parse", func() *url.URL { return u })
	got := rt.CallGo("type", func(v any) string { return fmt.Sprintf("%T", v) }, made)
	if got.String() != "*url.URL" {
		t.Errorf("got %q, want *url.URL", got.String())
	}

	// And it reaches inside a list of such things.
	list := rt.NewList(made)
	got = rt.CallGo("type", func(v any) string { return fmt.Sprintf("%T", v) }, list)
	if got.String() != "[]interface {}" {
		t.Errorf("got %q", got.String())
	}
	got = rt.CallGo("first", func(v any) string { return fmt.Sprintf("%T", v.([]any)[0]) }, list)
	if got.String() != "*url.URL" {
		t.Errorf("element: got %q, want *url.URL", got.String())
	}
}

// meter has a method that wants its address, and fields worth reading.
type meter struct{ N int }

func (m *meter) Add(n int) int { m.N += n; return m.N }
func (m *meter) Label() string { return fmt.Sprint("n=", m.N) }

func TestAPointerMethodCanBeCalledOnARecordHeldByValue(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("make", func() meter { return meter{N: 2} })
	if got := rt.CallMember(made, "label"); got.String() != "n=2" {
		t.Errorf("label: got %q", got.String())
	}
	if got := rt.CallMember(made, "add", rt.NewInt(3)); got.String() != "5" {
		t.Errorf("add: got %q", got.String())
	}
	// A member read rather than called is found the same way.
	if f := rt.GetMember(made, "label"); f.Type() == "Failure" {
		t.Errorf("reading the member failed: %s", f)
	}
}

// vault is all state, no fields: a decimal, an address.
type vault struct{ n int }

func (v vault) String() string { return fmt.Sprint("vault#", v.n) }
func (v vault) Size() int      { return v.n }

func TestARecordWithNothingToReadIsHeldWhole(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("make", func() vault { return vault{n: 3} })
	if _, ok := made.(*rt.Opaque); !ok {
		t.Fatalf("got %T %s, want it held", made, made)
	}
	// Its own String was not judged, so it is not run.
	if !strings.HasPrefix(made.String(), "<rt_test.vault #") || strings.Contains(made.String(), "vault#3") {
		t.Errorf("shows as %q, want its type and a digest", made.String())
	}
	if got := rt.CallMember(made, "size"); got.String() != "3" {
		t.Errorf("size: got %q", got.String())
	}
	back := rt.CallGo("again", func(v vault) int { return v.n }, made)
	if back.String() != "3" {
		t.Errorf("round trip gave %q", back.String())
	}
}

type spelled struct{ Host string }

func (s *spelled) RequestURI() string { return "/" + s.Host }

func TestAMethodSpelledWithOtherCapitalsIsFound(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("make", func() *spelled { return &spelled{Host: "h"} })
	if got := rt.CallMember(made, "request_uri"); got.String() != "/h" {
		t.Errorf("got %q", got.String())
	}
}

func TestAPointerToANumberIsReadAndKeptAndReadAgain(t *testing.T) {
	t.Parallel()
	name := "default"
	made := rt.CallGo("string", func() *string { return &name })
	if !strings.HasPrefix(made.String(), "<*string #") {
		t.Fatalf("got %q", made.String())
	}
	name = "tama"
	// Handed back, it is the very pointer, and a call sees what is there now.
	got := rt.CallGo("read", func(p *string) string { return *p }, made)
	if got.String() != "tama" {
		t.Errorf("handed on: got %q", got.String())
	}
	if deref := rt.CallMember(made, "deref"); deref.String() != "tama" {
		t.Errorf("deref: got %q", deref.String())
	}
	// And into a call taking anything it is the pointer, which Go reads through
	// where it writes a value out (json.Marshal).
	got = rt.CallGo("show", func(v any) string { b, _ := json.Marshal(v); return string(b) }, made)
	if got.String() != `"tama"` {
		t.Errorf("into any: got %q", got.String())
	}
}

// holder keeps the context it was made with, the way a command or a request
// does, and is used after the call that made it has returned.
type holder struct{ ctx context.Context }

func (h *holder) Err() error { return h.ctx.Err() }

func TestAContextOutlivesTheCallThatMadeIt(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("hold", func(ctx context.Context) *holder { return &holder{ctx: ctx} })
	if got := rt.CallMember(made, "err"); got.Type() == "Failure" {
		t.Errorf("the context had ended: %s", got)
	}
}

type certish struct {
	URIs       []string
	RootCAs    []string
	PolicyARNs []string
	UserId     string //nolint:staticcheck // the Go spelling is what the name mapping is tested on
	HTTPServer string
	ID         string
}

func TestPluralsAfterCapitalsStayWithTheirWord(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("cert", func() certish {
		return certish{URIs: []string{"a"}, RootCAs: []string{"b"}, PolicyARNs: []string{"c"}, UserId: "u", HTTPServer: "s", ID: "i"}
	})
	m := made.(*rt.Map)
	for _, want := range []string{"uris", "root_cas", "policy_arns", "user_id", "http_server", "id"} {
		if _, ok := m.Get(want); !ok {
			t.Errorf("no %q in %s", want, m)
		}
	}
	// A Dict written for it takes the new name, and the old one too.
	for _, key := range []string{"uris", "ur_is"} {
		in := rt.NewMap(map[string]rt.Value{key: rt.NewList(rt.NewString("z"))})
		got := rt.CallGo("take", func(c certish) string { return strings.Join(c.URIs, ",") }, in)
		if got.String() != "z" {
			t.Errorf("%s: got %q", key, got)
		}
	}
}

// reply is a record with fields and a method, as an *http.Response is.
type reply struct {
	StatusCode int
	Status     string
}

func (r *reply) Ok() bool { return r.StatusCode == 200 }

// A field of a record read from Go is reached with a dot, by the name a program
// writes or by Go's spelling, as well as by key; a method still is a method.
func TestAFieldOfAGoRecordIsReachedWithADot(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("get", func() *reply { return &reply{StatusCode: 200, Status: "200 OK"} })
	for _, name := range []string{"status_code", "StatusCode"} {
		if got := rt.GetMember(made, name); got.String() != "200" {
			t.Errorf("%s: got %s", name, got)
		}
	}
	if got := rt.GetMember(made, "status"); got.String() != "200 OK" {
		t.Errorf("status: got %s", got)
	}
	if got := rt.CallMember(made, "ok"); got.String() != "true" {
		t.Errorf("ok(): got %s", got)
	}
	if _, failed := rt.AsFailure(defectOf(t, func() rt.Value { return rt.GetMember(made, "nope") })); !failed {
		t.Error("a name that is neither a field nor a method should be a defect")
	}
}

// bag is a named map with a method, as url.Values is.
type bag map[string][]string

func (b bag) Get(key string) string {
	if v := b[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// A map from Go that has methods holds keys the program chose, and a key named
// like a method does not hide it: only a struct's fields are read with a dot.
func TestAMapKeyDoesNotHideAMethod(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("query", func() bag { return bag{"get": {"x"}, "a": {"1"}} })
	if _, isFunc := rt.GetMember(made, "get").(*rt.Func); !isFunc {
		t.Errorf("q.get gave %s, want the method", rt.GetMember(made, "get"))
	}
	if got := rt.CallMember(made, "get", rt.NewString("a")); got.String() != "1" {
		t.Errorf("q.get(\"a\") gave %s, want 1", got)
	}
}

// verdict has a field OK and a method Ok, which Go allows: they differ in case.
type verdict struct {
	OK     bool
	Reason string
}

func (v verdict) Ok() string { return "method" }

// A method the name spells exactly is the method, though the field OK is held
// under ok too; the field is still read by key, and the other fields with a dot.
func TestAMethodIsNotHiddenByAFieldThatDiffersInCase(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("check", func() verdict { return verdict{OK: true, Reason: "fine"} })
	if _, isFunc := rt.GetMember(made, "ok").(*rt.Func); !isFunc {
		t.Errorf("v.ok gave %s, want the method", rt.GetMember(made, "ok"))
	}
	if got := rt.CallMember(made, "ok"); got.String() != "method" {
		t.Errorf("v.ok() gave %s", got)
	}
	if got := dictAt(made.(*rt.Map), "ok"); got.String() != "true" {
		t.Errorf("v[\"ok\"] gave %s, want the field", got)
	}
	if got := rt.GetMember(made, "reason"); got.String() != "fine" {
		t.Errorf("v.reason gave %s, want the field", got)
	}
}

// A tuple goes into a call taking anything as a slice of its elements, the way
// a list does.
func TestATupleGoesIntoAnyAsASlice(t *testing.T) {
	t.Parallel()
	pair := rt.NewTuple(rt.NewInt(1), rt.NewString("a"))
	got := rt.CallGo("show", func(v any) string { return fmt.Sprint(v) }, pair)
	if got.String() != "[1 a]" {
		t.Errorf("got %q, want [1 a]", got.String())
	}
}

// json.Marshal reads a tuple as the array it is, as it reads a list.
func TestATupleMarshalsAsAJSONArray(t *testing.T) {
	t.Parallel()
	pair := rt.NewTuple(rt.NewInt(1), rt.NewString("a"))
	got := rt.CallGo("marshal", func(v any) string { b, _ := json.Marshal(v); return string(b) }, pair)
	if got.String() != `[1,"a"]` {
		t.Errorf("got %q, want [1,\"a\"]", got.String())
	}
}

// Tuples inside tuples and inside lists are read the same way, all the way down.
func TestNestedTuplesGoIntoAnyAllTheWayDown(t *testing.T) {
	t.Parallel()
	inner := rt.NewTuple(rt.NewInt(1), rt.NewTuple(rt.NewInt(2), rt.NewString("b")))
	list := rt.NewList(rt.NewInt(3), rt.NewTuple(rt.NewInt(4), rt.NewInt(5)))
	got := rt.CallGo("show", func(v any) string { return fmt.Sprint(v) }, rt.NewTuple(inner, list))
	if got.String() != "[[1 [2 b]] [3 [4 5]]]" {
		t.Errorf("got %q, want [[1 [2 b]] [3 [4 5]]]", got.String())
	}
}

// Nothing in a tuple goes in as nil, as it does in a list.
func TestNothingInATupleGoesIntoAnyAsNil(t *testing.T) {
	t.Parallel()
	pair := rt.NewTuple(rt.NewInt(1), rt.NewUnit())
	got := rt.CallGo("show", func(v any) string { return fmt.Sprint(v) }, pair)
	if got.String() != "[1 <nil>]" {
		t.Errorf("got %q, want [1 <nil>]", got.String())
	}
}

// An element that cannot be read says which one it was, counting from 1.
func TestATupleElementThatCannotBeReadIsNamed(t *testing.T) {
	t.Parallel()
	fn := rt.NewFunc("f", func(args ...rt.Value) rt.Value { return rt.NewUnit() })
	pair := rt.NewTuple(rt.NewInt(1), fn)
	got := defectOf(t, func() rt.Value {
		return rt.CallGo("show", func(v any) string { return fmt.Sprint(v) }, pair)
	})
	f, ok := got.(*rt.Failure)
	if !ok || !strings.Contains(f.Message, "element 2:") {
		t.Errorf("got %s, want a defect containing \"element 2:\"", got)
	}
}

// A tuple goes where Go wants a slice, as a list does.
func TestATupleGoesIntoASliceParam(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("sum", func(xs []int) string { return fmt.Sprint(xs) },
		rt.NewTuple(rt.NewInt(3), rt.NewInt(4)))
	if got.String() != "[3 4]" {
		t.Errorf("got %q, want [3 4]", got.String())
	}
}

// A tuple goes where Go wants an array, and its elements take the element type.
func TestATupleGoesIntoAnArrayParam(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("show", func(a [2]float64) string { return fmt.Sprint(a) },
		rt.NewTuple(rt.NewInt(3), rt.NewFloat(4.5)))
	if got.String() != "[3 4.5]" {
		t.Errorf("got %q, want [3 4.5]", got.String())
	}
}

// A tuple of bytes goes where Go wants a []byte.
func TestATupleOfBytesGoesIntoAByteSlice(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("text", func(b []byte) string { return string(b) },
		rt.NewTuple(rt.NewInt(104), rt.NewInt(105)))
	if got.String() != "hi" {
		t.Errorf("got %q, want hi", got.String())
	}
}

// A tuple of the wrong length for an array is a defect that says both lengths.
func TestATupleOfTheWrongLengthForAnArrayIsADefect(t *testing.T) {
	t.Parallel()
	ok := rt.CallGo("two", func(a [2]int) int { return a[0] + a[1] },
		rt.NewTuple(rt.NewInt(1), rt.NewInt(2)))
	if ok.String() != "3" {
		t.Errorf("[2]int from (1, 2) gave %s, want 3", ok)
	}
	short := defectOf(t, func() rt.Value {
		return rt.CallGo("three", func(a [3]int) int { return 0 },
			rt.NewTuple(rt.NewInt(1), rt.NewInt(2)))
	})
	if f, isDefect := short.(*rt.Failure); !isDefect || !strings.Contains(f.Message, "cannot read a tuple of 2 as a [3]int") {
		t.Errorf("got %s, want the defect for a tuple of 2 as a [3]int", short)
	}
	long := defectOf(t, func() rt.Value {
		return rt.CallGo("two", func(a [2]int) int { return 0 },
			rt.NewTuple(rt.NewInt(1), rt.NewInt(2), rt.NewInt(3)))
	})
	if f, isDefect := long.(*rt.Failure); !isDefect || !strings.Contains(f.Message, "cannot read a tuple of 3 as a [2]int") {
		t.Errorf("got %s, want the defect for a tuple of 3 as a [2]int", long)
	}
}

// An element that does not fit the element type is named by its place, for a
// slice and for an array alike.
func TestATupleElementOfTheWrongTypeIsNamedForSliceAndArray(t *testing.T) {
	t.Parallel()
	bad := rt.NewTuple(rt.NewInt(1), rt.NewString("x"))
	for name, fn := range map[string]func(){
		"slice": func() { rt.CallGo("s", func(xs []int) int { return 0 }, bad) },
		"array": func() { rt.CallGo("a", func(a [2]int) int { return 0 }, bad) },
	} {
		got := defectOf(t, func() rt.Value { fn(); return rt.NewUnit() })
		if f, isDefect := got.(*rt.Failure); !isDefect || !strings.Contains(f.Message, "element 2:") {
			t.Errorf("%s: got %s, want a defect containing \"element 2:\"", name, got)
		}
	}
}

// A struct is not read from a tuple: its fields are named, and a tuple has none.
// This is a regression guard, so it starts Green.
func TestATupleIsNotReadAsAStruct(t *testing.T) {
	t.Parallel()
	type pt struct{ X, Y int }
	called := false
	got := defectOf(t, func() rt.Value {
		return rt.CallGo("pt", func(p pt) int { called = true; return p.X },
			rt.NewTuple(rt.NewInt(1), rt.NewString("x")))
	})
	if _, isDefect := got.(*rt.Failure); !isDefect || called {
		t.Errorf("got %s (called=%v), want a defect and the body not run", got, called)
	}
}

// A map is not read from a tuple either. This is a regression guard, so it
// starts Green.
func TestATupleIsNotReadAsAMap(t *testing.T) {
	t.Parallel()
	called := false
	got := defectOf(t, func() rt.Value {
		return rt.CallGo("m", func(m map[string]int) int { called = true; return 0 },
			rt.NewTuple(rt.NewInt(1), rt.NewInt(2)))
	})
	if _, isDefect := got.(*rt.Failure); !isDefect || called {
		t.Errorf("got %s (called=%v), want a defect and the body not run", got, called)
	}
}

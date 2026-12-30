package rttesting

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A value written as a token reads back as the same value, of every type a
// call is given: the bytes of a string that is not UTF-8, a float's bits, a
// tuple inside a list.
func TestATokenReadsBackAsTheValue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		typeName string
		v        rt.Value
		tok      string
	}{
		{"int", rt.NewInt(math.MinInt64), "-9223372036854775808"},
		{"uint", rt.NewUInt(math.MaxUint64), "18446744073709551615"},
		{"bool", rt.NewBool(true), "true"},
		{"rune", rt.NewRune(-1), "-1"},
		{"list[anyrune]", rt.NewList(rt.NewRune(0xD800), rt.NewRune(math.MaxInt32), rt.NewRune('a')), "[55296,2147483647,97]"},
		{"float", rt.NewFloat(math.Copysign(0, -1)), "~9223372036854775808"},
		{"string", rt.NewString("a,\t\xff]\"字"), `"a,\t\xff]\"字"`},
		{"list[(int, string)]", rt.NewList(rt.NewTuple(rt.NewInt(1), rt.NewString("")), rt.NewTuple(rt.NewInt(-2), rt.NewString("(,)"))), `[(1,""),(-2,"(,)")]`},
		{"list[list[bool]]", rt.NewList(rt.NewList(), rt.NewList(rt.NewBool(false))), "[[],[false]]"},
		{"dict[int]", rt.NewMap(map[string]rt.Value{"é": rt.NewInt(2), "": rt.NewInt(1), "a,}": rt.NewInt(-3)}), `%{"":1,"a,}":-3,"é":2}`},
		{"dict[dict[string]]", rt.NewMap(map[string]rt.Value{"k": rt.NewMap(map[string]rt.Value{})}), `%{"k":%{}}`},
	} {
		tok := EncodeValue(c.v)
		if tok != c.tok {
			t.Errorf("%s: written %s, want %s", c.typeName, tok, c.tok)
		}
		back, err := DecodeValue(c.typeName, tok)
		if err != nil || EncodeValue(back) != tok {
			t.Errorf("%s: %s read back as %v (%v)", c.typeName, tok, back, err)
		}
	}
	for _, c := range []struct{ typeName, tok string }{
		{"int", "1x"}, {"(int, int)", "(1)"}, {"(int, int)", "(1,2,3)"}, {"list[int]", "[1;2]"}, {"float", "1.5"}, {"rune", "2147483648"}, {"dict[int]", "{}"}, {"dict[int]", `%{"a"}`}, {"dict[int]", `%{a:1}`},
	} {
		if v, err := DecodeValue(c.typeName, c.tok); err == nil {
			t.Errorf("%s %q read as %v", c.typeName, c.tok, v)
		}
	}
	if !Decodable("dict[list[int]]") || Decodable("dict[unit]") || !Decodable("list[(int, string)]") {
		t.Error("Decodable says otherwise")
	}
}

// ServeCalls answers a call a line: the value returned, an input the
// function's own requires refuses, a defect by the kind a Lean model names
// it, a Go panic, the requires of a function called, a contract broken, and a
// call it cannot make.
func TestServeCallsAnswersEachCall(t *testing.T) {
	t.Parallel()
	div := CallTarget{Name: "div", Params: []string{"a", "b"}, TypeNames: []string{"int", "int"},
		Fn: func(args ...rt.Value) rt.Value {
			a, b := args[0].(*rt.Int).Val, args[1].(*rt.Int).Val
			if a < 0 {
				rt.Violated(rt.KindRequires, "div", "a >= 0", "f.wsk:1:1", "a", args[0])
			}
			if a == 7 {
				rt.Violated(rt.KindEnsures, "div", "result < 7", "f.wsk:1:1", "result", args[0])
			}
			if a == 9 {
				xs := make([]int, b)
				return rt.NewInt(int64(xs[a]))
			}
			return rt.NewInt(rt.DivInt(a, b))
		}}
	callee := CallTarget{Name: "callsDiv", Params: []string{"a"}, TypeNames: []string{"int"},
		Fn: func(args ...rt.Value) rt.Value {
			return div.Fn(rt.NewInt(-1), args[0])
		}}
	in := strings.Join([]string{"div\t6\t3", "div\t-1\t3", "div\t1\t0", "div\t9\t1", "div\t7\t1", "callsDiv\t1", "div\t1", "nosuch\t1", "div\tx\t1"}, "\n")
	var out strings.Builder
	serveCalls(strings.NewReader(in), &out, []CallTarget{div, callee})
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := []string{"ok\t2", "refused", "defect\tdivByZero\t", "defect\tindex\t", "contract\t", "defect\tcontract\t", "error\t", "error\t", "error\t"}
	if len(lines) != len(want) {
		t.Fatalf("answers:\n%s", out.String())
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], CallMark+"\t"+w) {
			t.Errorf("call %d: %q, want %q", i+1, lines[i], w)
		}
	}
}

// A stop in the clauses of an ensures, or before the requires of the function
// called have held, is one a Lean model says nothing of; one on the requires
// of a function called is a defect of the model's.
func TestServeCallsTellsWhereACallStopped(t *testing.T) {
	// Not parallel: the marks are of the process, which serves one call at a
	// time.
	broken := func() {
		rt.Violated(rt.KindRequires, "g", "n > 0", "f.wsk:1:1")
	}
	target := func(name string, guarded bool, fn func()) CallTarget {
		return CallTarget{Name: name, Guarded: guarded, Fn: func(...rt.Value) rt.Value {
			fn()
			return rt.NewInt(1)
		}}
	}
	targets := []CallTarget{
		target("body", false, broken),
		target("inEnsures", false, func() { EnsuresBegin(); broken() }),
		target("defectInEnsures", false, func() { EnsuresBegin(); rt.DivInt(1, 0) }),
		target("afterEnsures", false, func() { EnsuresBegin(); EnsuresEnd(); broken() }),
		target("inRequires", true, broken),
		target("afterRequires", true, func() { Entered("afterRequires"); broken() }),
		target("anothersEntry", true, func() { Entered("body"); broken() }),
	}
	var in []string
	for _, c := range targets {
		in = append(in, c.Name)
	}
	var out strings.Builder
	serveCalls(strings.NewReader(strings.Join(in, "\n")), &out, targets)
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := []string{"defect\tcontract\t", "contract\t", "contract\t", "defect\tcontract\t", "contract\t", "defect\tcontract\t", "contract\t"}
	if len(lines) != len(want) {
		t.Fatalf("answers:\n%s", out.String())
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], CallMark+"\t"+w) {
			t.Errorf("%s: %q, want %q", targets[i].Name, lines[i], w)
		}
	}
}

// DefectKind names a defect by what its message says, as the Lean model
// names the kinds; a Go panic that says none of those is a panic.
func TestDefectKindNamesTheKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		msg     string
		goPanic bool
		want    string
	}{
		{"error: Division by zero", false, "divByZero"},
		{"runtime error: integer divide by zero", true, "divByZero"},
		{"error: Integer overflow: 1 + 9223372036854775807 does not fit in an Int", false, "overflow"},
		{"error: lib.Clamp argument 1: 99999999999 does not fit in a int32", false, "overflow"},
		{"runtime error: negative shift amount", true, "shift"},
		{"runtime error: invalid memory address or nil pointer dereference", true, "nil"},
		{"runtime error: index out of range [3] with length 1", true, "index"},
		{"error: Index 3 out of range", false, "index"},
		{"error: Index -1 out of range", false, "index"},
		{"error: lib.F came apart: boom", false, "panic"},
		{"boom", true, "panic"},
		{"error: replace needs something to search for", false, "panic"},
		{"error: pad expects a width of at most 1048576, got 1048577", false, "panic"},
		{`error: key "x" not found`, false, "index"},
		{`error: key "integer overflow" not found`, false, "index"},
		{"error: Cannot convert x to Int", false, ""},
	} {
		if got := DefectKind(c.msg, c.goPanic); got != c.want {
			t.Errorf("%q: %q, want %q", c.msg, got, c.want)
		}
	}
}

// A Go function that calls panic is a panic, whatever the value it panics
// with says, as the Lean model writes Go's panic: through the bridge and
// called directly alike. A run-time error of Go is named by what it is.
func TestAGoPanicIsAPanicWhateverItSays(t *testing.T) {
	t.Parallel()
	explicit := func() int { panic("division by zero") }
	runtimeErr := func() int {
		xs := []int{1}
		return xs[len(xs)+2]
	}
	targets := []CallTarget{
		{Name: "bridged", Fn: func(...rt.Value) rt.Value { return rt.CallGo("lib.Explicit", explicit) }},
		{Name: "bridgedRuntime", Fn: func(...rt.Value) rt.Value { return rt.CallGo("lib.Index", runtimeErr) }},
		{Name: "direct", Fn: func(...rt.Value) rt.Value { return rt.NewInt(int64(explicit())) }},
		{Name: "directRuntime", Fn: func(...rt.Value) rt.Value { return rt.NewInt(int64(runtimeErr())) }},
	}
	var out strings.Builder
	serveCalls(strings.NewReader("bridged\nbridgedRuntime\ndirect\ndirectRuntime\n"), &out, targets)
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := []string{"defect\tpanic\t", "defect\tindex\t", "defect\tpanic\t", "defect\tindex\t"}
	if len(lines) != len(want) {
		t.Fatalf("answers:\n%s", out.String())
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], CallMark+"\t"+w) {
			t.Errorf("%s: %q, want %q", targets[i].Name, lines[i], w)
		}
	}
}

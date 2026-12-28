package rt

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// violation runs fn and answers the Violation it panicked with.
func violation(t *testing.T, fn func()) (v *Violation) {
	t.Helper()
	defer func() {
		r := recover()
		var ok bool
		if v, ok = AsViolation(r); !ok {
			t.Fatalf("panicked with %#v, want a *Violation", r)
		}
	}()
	fn()
	t.Fatal("did not panic")
	return nil
}

func TestViolatedWhisker(t *testing.T) {
	t.Parallel()
	v := violation(t, func() {
		Violated(KindRequires, "clamp", "lo <= hi", "main.wsk:20:7", "lo", NewInt(5), "hi", NewInt(2))
	})
	want := "main.wsk:20:7: contract violated: clamp requires lo <= hi\n  lo = 5\n  hi = 2"
	if got := v.Report(); got != want {
		t.Errorf("report:\n%s\nwant:\n%s", got, want)
	}
}

func TestViolatedNamesTheClause(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind string
		fn   string
		cl   string
		pos  string
		kv   []any
		want string
	}{
		{"requires", KindRequires, "clamp", "lo <= hi", "main.wsk:20:7",
			[]any{"lo", NewInt(5), "hi", NewInt(2)},
			"main.wsk:20:7: contract violated: clamp requires lo <= hi\n  lo = 5\n  hi = 2"},
		{"ensures", KindEnsures, "abs", "result >= 0", "math.wsk:3:1",
			[]any{"result", NewInt(-3), "x", NewInt(-3)},
			"math.wsk:3:1: contract violated: abs ensures result >= 0\n  result = -3\n  x = -3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v := violation(t, func() { Violated(tt.kind, tt.fn, tt.cl, tt.pos, tt.kv...) })
			if got := v.Report(); got != tt.want {
				t.Errorf("report:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestViolationValueFields(t *testing.T) {
	t.Parallel()
	v := violation(t, func() {
		Violated(KindRequires, "clamp", "lo <= hi", "main.wsk:1:1", "lo", NewInt(5), "hi", NewInt(2))
	})
	k := v.Value().(*Struct)
	for field, want := range map[string]string{
		"kind": "requires", "function": "clamp", "clause": "lo <= hi", "position": "main.wsk:1:1",
	} {
		if got := k.Fields[field].(*String).Val; got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	values := k.Fields["values"].(*Map)
	if got, _ := values.Get("lo"); got.String() != "5" {
		t.Errorf("values.lo = %v", got)
	}
}

func TestViolationShowsLongValuesCutButKeepsThemWhole(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 200)
	v := violation(t, func() { Violated(KindRequires, "f", "c", "p:1:1", "s", NewString(long)) })
	line := strings.Split(v.Report(), "\n")[1]
	// "  s = " then the quoted string cut at 80 characters and closed, then the
	// ellipsis.
	if want := "  s = " + `"` + strings.Repeat("x", 78) + `"` + "…"; line != want {
		t.Errorf("line = %q, want %q", line, want)
	}
	whole := entry(v.Value().(*Struct).Fields["values"].(*Map), "s").(*String).Val
	if whole != long {
		t.Errorf("the values field was cut to %d characters", len(whole))
	}
}

func TestViolationIsNotAFailure(t *testing.T) {
	t.Parallel()
	v := violation(t, func() { Violated(KindEnsures, "f", "c", "p:1:1") })
	if _, ok := any(v).(Value); ok {
		t.Error("a violation must not be a Value, or something would treat it as an error")
	}
}

func TestViolationPassesTheGoBridge(t *testing.T) {
	t.Parallel()
	// A Go package calling back into the program is the program's defect too.
	_ = violation(t, func() {
		callAndRecover("f", reflect.ValueOf(func() { Violated(KindRequires, "f", "c", "p:1:1") }), nil, nil)
	})
}

// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestTakeSiteReadsTheNotedCallOnce(t *testing.T) {
	atPosition(t, "main.wsk:5:1")
	if got := TakeSite(); got != "main.wsk:5:1" {
		t.Errorf("with nothing noted, the statement: got %q", got)
	}
	_ = Site("main.wsk:5:9", 1)
	if got := TakeSite(); got != "main.wsk:5:9" {
		t.Errorf("the noted call: got %q", got)
	}
	if got := TakeSite(); got != "main.wsk:5:1" {
		t.Errorf("a call is noted once: got %q", got)
	}
	_ = Site("stale", 1)
	Here("main.wsk:6:1")
	if got := TakeSite(); got != "main.wsk:6:1" {
		t.Errorf("a statement that starts clears a call noted before it: got %q", got)
	}
}

// Not parallel: replaces the process-wide exit hook and os.Stderr.
func TestRunMainEndsWithStatus3OnAViolation(t *testing.T) {
	got := withFakeExit(t)
	stderr := captureStderr(t, func() {
		RunMain(func() Value {
			Violated(KindRequires, "clamp", "lo <= hi", "main.wsk:20:7", "lo", NewInt(5), "hi", NewInt(2))
			return NewUnit()
		})
	})
	if *got != 3 {
		t.Errorf("exit status %d, want 3", *got)
	}
	if want := "main.wsk:20:7: contract violated: clamp requires lo <= hi\n  lo = 5\n  hi = 2\n"; stderr != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", stderr, want)
	}
}

// Not parallel: replaces the process-wide exit hook and os.Stderr.
func TestRunMainKeepsStatus1ForAnUnhandledError(t *testing.T) {
	got := withFakeExit(t)
	captureStderr(t, func() {
		RunMain(func() Value { return TryEnd(&Failure{Message: "error: boom"}) })
	})
	if *got != 1 {
		t.Errorf("exit status %d, want 1", *got)
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// A function is named as the program declares it, that of another file without
// the label of the file.
func TestAViolationNamesTheFunctionAsItIsDeclared(t *testing.T) {
	for name, want := range map[string]string{"__Some": "__Some", "money·add": "add"} {
		v := &Violation{Function: name, Clause: "x > 0"}
		if got := v.Msg(); got != "contract violated: "+want+" "+v.KindWord()+" x > 0" {
			t.Errorf("got %q", got)
		}
	}
}

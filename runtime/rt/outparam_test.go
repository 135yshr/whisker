package rt_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// counter is something a call writes into through a method.
type counter struct{ n int }

func (c *counter) Load(dst *int) { *dst = c.n }

func (c *counter) LoadChecked(dst *int) error {
	if c.n < 0 {
		return errors.New("negative")
	}
	*dst = c.n
	return nil
}

func TestOutParamPointer(t *testing.T) {
	t.Parallel()
	write := func(dst *int, n int) { *dst = n }
	writeErr := func(dst *int, n int) error {
		if n < 0 {
			return errors.New("negative")
		}
		*dst = n
		return nil
	}
	writeBoth := func(dst *int, n int) (string, error) {
		*dst = n
		return fmt.Sprint("wrote ", n), nil
	}
	writeOwn := func(dst *int) string { *dst = 4; return "own" }
	twoOuts := func(a *int, b *string) { *a = 1; *b = "two" }

	tests := []struct {
		name string
		fn   any
		args []rt.Value
		want string
	}{
		{"nothing else comes back", write, []rt.Value{rt.Out(), rt.NewInt(7)}, "7"},
		{"only an error is a result of the value", writeErr, []rt.Value{rt.Out(), rt.NewInt(7)}, "Ok(7)"},
		{"the error is the failure", writeErr, []rt.Value{rt.Out(), rt.NewInt(-1)}, "Err(negative)"},
		{"results of its own after the value", writeOwn, []rt.Value{rt.Out()}, "(4, own)"},
		{"results of its own and an error", writeBoth, []rt.Value{rt.Out(), rt.NewInt(3)}, "Ok((3, wrote 3))"},
		{"more than one in argument order", twoOuts, []rt.Value{rt.Out(), rt.Out()}, "(1, two)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := rt.CallGo(tt.name, tt.fn, tt.args...); got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestOutParamAny(t *testing.T) {
	t.Parallel()
	unmarshal := func(text string) rt.Value {
		return rt.CallGo("json.unmarshal", json.Unmarshal, rt.NewString(text), rt.Out())
	}
	// A JSON object is a Dict, an array a List, and numbers are floats.
	obj := okValue(t, unmarshal(`{"name": "Tama", "age": 3, "tags": ["a", "b"], "owner": {"id": 1.5}, "x": null, "ok": true}`))
	m, isMap := obj.(*rt.Map)
	if !isMap {
		t.Fatalf("got %T, want a Dict", obj)
	}
	if got := dictAt(m, "name").String(); got != "Tama" {
		t.Errorf("name: %s", got)
	}
	if f, isFloat := dictAt(m, "age").(*rt.Float); !isFloat || f.Val != 3 {
		t.Errorf("age: %v", dictAt(m, "age"))
	}
	if l, isList := dictAt(m, "tags").(*rt.List); !isList || len(l.Items) != 2 || l.Items[1].String() != "b" {
		t.Errorf("tags: %v", dictAt(m, "tags"))
	}
	if o, isMap := dictAt(m, "owner").(*rt.Map); !isMap || dictAt(o, "id").String() != "1.5" {
		t.Errorf("owner: %v", dictAt(m, "owner"))
	}
	if _, isUnit := dictAt(m, "x").(*rt.UnitValue); !isUnit {
		t.Errorf("x: %v", dictAt(m, "x"))
	}
	if b, isBool := dictAt(m, "ok").(*rt.Bool); !isBool || !b.Val {
		t.Errorf("ok: %v", dictAt(m, "ok"))
	}

	arr := okValue(t, unmarshal(`[1, "two", [3]]`))
	if l, isList := arr.(*rt.List); !isList || len(l.Items) != 3 {
		t.Errorf("array: %v", arr)
	}
	for text, want := range map[string]string{`"hi"`: "hi", `2.5`: "2.5", `true`: "true", `null`: "()"} {
		if got := okValue(t, unmarshal(text)); got.String() != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}

	// Go's own message is the Err.
	bad := unmarshal(`{"name": `)
	if !rt.IsErr(bad) || !strings.Contains(bad.String(), "unexpected end of JSON input") {
		t.Errorf("got %s", bad)
	}
}

func TestOutParamOnAMember(t *testing.T) {
	t.Parallel()
	c := rt.NewOpaque("counter", &counter{n: 5})
	if got := rt.CallMember(c, "load", rt.Out()); got.String() != "5" {
		t.Errorf("load: got %s", got)
	}
	if got := rt.CallMember(c, "load_checked", rt.Out()); got.String() != "Ok(5)" {
		t.Errorf("load_checked: got %s", got)
	}
	bad := rt.NewOpaque("counter", &counter{n: -1})
	if got := rt.CallMember(bad, "load_checked", rt.Out()); got.String() != "Err(negative)" {
		t.Errorf("load_checked: got %s", got)
	}
}

func TestOutParamNeedsAPointerOrAny(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		fn   any
		want string
	}{
		{func(n int) {}, "_ marks where a Go function writes its result, so the parameter has to be a pointer or any; this one is int"},
		{func(r fmt.Stringer) {}, "this one is fmt.Stringer"},
	} {
		func() {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatalf("want a defect containing %q", tt.want)
				}
				if got := fmt.Sprint(r); !strings.Contains(got, tt.want) {
					t.Errorf("got %q, want it to contain %q", got, tt.want)
				}
			}()
			rt.CallGo("f", tt.fn, rt.Out())
		}()
	}
}

// okValue is what an Ok holds.
func okValue(t *testing.T, v rt.Value) rt.Value {
	t.Helper()
	if rt.IsErr(v) {
		t.Fatalf("got %s, want an Ok", v)
	}
	return rt.TryValue(v)
}

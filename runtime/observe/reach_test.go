package observe

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type buffers struct{ B []byte }

// What a call leaves of what it was given is told where it returns an error,
// and where what it was given holds it inside.
func TestWhatACallLeavesIsToldWhereverItIs(t *testing.T) {
	with := func(c byte) map[string]Target {
		held := []Operand{{Maker: func(s string) buffers { return buffers{B: []byte(s)} }, N: 1}}
		return map[string]Target{
			"fails":   {Fn: func(b []byte) (int, error) { b[0] = c; return 7, errors.New("same") }, Operands: []Operand{{}}},
			"refuses": {Fn: func(b []byte) error { b[0] = c; return errors.New("same") }, Operands: []Operand{{}}},
			"struct":  {Fn: func(a buffers) int { a.B[0] = c; return 7 }, Operands: held},
			"array": {Fn: func(a [2]buffers) int { a[1].B[0] = c; return 7 }, Operands: []Operand{{Maker: func(s string) [2]buffers {
				return [2]buffers{{}, {B: []byte(s)}}
			}, N: 1}}},
		}
	}
	for name := range with('a') {
		a, b := observed(t, with('a'), nil, name, `"xyz"`), observed(t, with('b'), nil, name, `"xyz"`)
		if written(t, a) == written(t, b) || len(a.After) != 1 || !strings.Contains(written(t, a), "ayz") {
			t.Errorf("%s: %s and %s", name, written(t, a), written(t, b))
		}
		if name == "fails" && (len(a.Values) != 1 || a.Values[0].Value != "7") {
			t.Errorf("what it gives beside the error: %+v", a.Values)
		}
	}
	for _, v := range []any{struct{ b []byte }{[]byte("x")}, [2]int{}, buffers{}, strings.NewReplacer, "x"} {
		if mayChange(reflect.ValueOf(v)) {
			t.Errorf("%T: a change of it would be told", v)
		}
	}
}

type keyed struct {
	Name string
	M    map[*keyed]int
}

// A map whose keys lead back to it ends, and so does one whose keys hold maps of
// keys that hold maps.
func TestMapKeysThatLeadOnAreRead(t *testing.T) {
	read := func(v any) string {
		e := &encoder{path: map[uintptr]bool{}}
		return written(t, Obs{Values: []Node{e.encode(reflect.ValueOf(v))}})
	}
	p := &keyed{Name: "p"}
	p.M = map[*keyed]int{p: 1}
	if got := read(p); !strings.Contains(got, `\"p\"`) {
		t.Error(got)
	}
	deep := &keyed{}
	for i := range 200 {
		deep = &keyed{Name: strconv.Itoa(i), M: map[*keyed]int{deep: 1}}
	}
	if got := read(deep); !strings.Contains(got, `\"199\"`) {
		t.Error(got)
	}
	// Two keys that are written alike give no order to tell them in.
	twins := func() string {
		return read(map[*keyed]int{{Name: "a"}: 1, {Name: "a"}: 2, {Name: "a"}: 3, {Name: "a"}: 4})
	}
	// Where they lead to the same, whether each is to be asked what it says or not.
	same := map[*keyed]secret{{Name: "a"}: {1}, {Name: "a"}: {1}}
	for _, say := range []bool{false, true} {
		e := &encoder{path: map[uintptr]bool{}, say: say, said: map[string]bool{"github.com/135yshr/whisker/runtime/observe.secret": true}}
		if n := e.encode(reflect.ValueOf(same)); n.Kind != Map {
			t.Errorf("asked %v: %+v", say, n)
		}
	}
	first := twins()
	for range 20 {
		if got := twins(); got != first {
			t.Fatalf("%s and %s", first, got)
		}
	}
}

type failure[T any] struct{ why T }

var errDeep = errors.New("deep")

func (f failure[T]) Error() string { return "failure" }
func (f failure[T]) Unwrap() error { return errDeep }

// An error of a generic type is known by the name of its declaration. What it
// wraps is asked only where its type arguments have no method, since those that
// were judged have none.
func TestAnErrorOfAGenericTypeIsKnown(t *testing.T) {
	const name = "github.com/135yshr/whisker/runtime/observe.failure"
	own := Own{Module: "github.com/135yshr/whisker", Errors: Errors{
		Sentinels: []Sentinel{{"errDeep", errDeep}},
		Types:     map[string]string{name: "observe.failure"},
		Opened:    []string{name},
	}}
	for _, c := range []struct {
		err  error
		want []string
	}{
		{failure[int]{1}, []string{"errDeep", "observe.failure"}},
		{failure[map[string][]int]{}, []string{"observe.failure"}},
		{failure[secret]{}, []string{"observe.failure"}},
	} {
		if got := which(c.err, own); !slices.Equal(got, c.want) {
			t.Errorf("%T: %q, want %q", c.err, got, c.want)
		}
	}
}

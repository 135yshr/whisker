package observe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

type secret struct{ n int }

func (s secret) String() string { return "secret " + strconv.Itoa(s.n) }

type record struct {
	Name  string
	Items []int
	Err   error
	Next  *record
	Do    func()
	kept  int
}

type counter struct{ N int }

func (c *counter) Add(n int) { c.N += n }

// parsed reads the one answer in out.
func parsed(t *testing.T, out string) Obs {
	t.Helper()
	r := NewWritten(strings.NewReader(out), mark)
	if before, says, err := r.Next(); err != nil || before != "" || len(says) > 0 {
		t.Fatalf("the start: %q, %q, %v", before, says, err)
	}
	wrote, says, err := r.Next()
	if err != nil {
		t.Fatalf("no answer in %q: %v", out, err)
	}
	var o Obs
	if err := json.Unmarshal(says, &o); err != nil {
		t.Fatal(err)
	}
	o.Out = wrote
	return o
}

// mark is what the lines of Serve start with here.
const mark = "mark:"

// observed answers what a call of the target name did.
func observed(t *testing.T, targets map[string]Target, said []string, name string, tokens ...string) Obs {
	t.Helper()
	var out bytes.Buffer
	if !serve(strings.NewReader(mark+"\n"+strings.Join(append([]string{name}, tokens...), "\t")+"\n"), &out, io.Discard, said, Own{}, targets) {
		t.Fatal("the answer is not written")
	}
	return parsed(t, out.String())
}

func written(t *testing.T, o Obs) string {
	t.Helper()
	o.Steps = 0
	text, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// Not parallel: the steps of a call are counted by the process.
func TestWhatACallDidIsWritten(t *testing.T) {
	newCounter := func(n int) *counter { return &counter{n} }
	targets := map[string]Target{
		"nan":   {Fn: math.NaN},
		"zero":  {Fn: func() float64 { return math.Copysign(0, -1) }},
		"text":  {Fn: func(b []byte) string { return string(b) }, Operands: []Operand{{}}},
		"fail":  {Fn: func(int8) (int, error) { return 0, errors.New("no") }, Operands: []Operand{{}}},
		"panic": {Fn: func() int { panic("boom") }},
		"unmade": {Fn: func(*counter) {}, Operands: []Operand{{Maker: func(string) (*counter, error) {
			return nil, errors.New("x")
		}, N: 1}}},
		"add": {Fn: (*counter).Add, Operands: []Operand{{Maker: newCounter, N: 1}, {}}},
		"record": {Fn: func() record {
			return record{Name: "a", Err: errors.New("hidden"), Next: &record{}, kept: 1}
		}},
		"map":    {Fn: func() map[string]int { return map[string]int{"b": 2, "a": 1} }},
		"secret": {Fn: func() secret { return secret{3} }},
		"loop":   {Fn: func() *record { r := &record{}; r.Next = r; return r }},
		"long":   {Fn: func() string { return strings.Repeat("a", 1<<20) }},
	}
	for name, tt := range map[string]struct {
		tokens []string
		want   string
	}{
		"nan":    {nil, `{"k":"ok","v":[{"v":"NaN"}]}`},
		"zero":   {nil, `{"k":"ok","v":[{"v":"0","m":true}]}`},
		"text":   {[]string{`"a\xff"`}, `{"k":"ok","v":[{"v":"\"a\\xff\""}],"w":[{"v":"\"a\\xff\""}]}`},
		"fail":   {[]string{`3`}, `{"k":"error","v":[{"v":"0"}],"t":"no"}`},
		"panic":  {nil, `{"k":"panic","t":"boom"}`},
		"unmade": {[]string{`""`}, `{"k":"unmade","t":"error"}`},
		"add":    {[]string{`1`, `2`}, ""},
		"map":    {nil, `{"k":"ok","v":[{"k":"map","c":[{"k":"list","c":[{"v":"\"a\""},{"v":"1"}]},{"k":"list","c":[{"v":"\"b\""},{"v":"2"}]}]}]}`},
	} {
		o := observed(t, targets, nil, name, tt.tokens...)
		if tt.want == "" {
			// A function with nothing to give is seen by what it was given.
			if o.Kind != OK || o.Values[0].Kind != Struct || o.Values[0].Parts[0].Value != "3" {
				t.Errorf("%s: %s", name, written(t, o))
			}
			continue
		}
		if got := written(t, o); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}

	r := observed(t, targets, nil, "record").Values[0]
	if strings.Join(r.Names, " ") != "Name Items Err Next Do" || r.Parts[2].Kind != Error || r.Parts[4].Kind != Nil {
		t.Errorf("record: %+v", r)
	}
	said := observed(t, targets, []string{"github.com/135yshr/whisker/runtime/observe.secret"}, Say+"secret").Values[0]
	unsaid := observed(t, targets, nil, "secret").Values[0]
	if said.Kind != Held || said.Said == nil || *said.Said != "secret 3" || unsaid.Said != nil || unsaid.Value == "" || unsaid.Value != said.Value {
		t.Errorf("held: %+v and %+v", said, unsaid)
	}
	if o := observed(t, targets, nil, "loop"); o.Kind != OK {
		t.Errorf("loop: %s", written(t, o))
	}
	if o := observed(t, targets, nil, "long"); o.Values[0].Kind != Big {
		t.Errorf("long: %s", o.Kind)
	}
}

type code int

func (c code) Error() string { return "code" }

type mixed struct {
	Name string
	hid  int
}

// Only error itself is the error of a call, what is given beside one is
// written, and so is what is not counted as a difference.
//
// Not parallel: the steps of a call are counted by the process.
func TestWhatIsNotAnErrorAndWhatIsNotCompared(t *testing.T) {
	targets := map[string]Target{
		"code":    {Fn: func() code { return 3 }},
		"boxed":   {Fn: func() any { return code(3) }},
		"partial": {Fn: func() (int, error) { return 7, errors.New("no") }},
		"nil":     {Fn: func() []int { return nil }},
		"empty":   {Fn: func() []int { return []int{} }},
		"negzero": {Fn: func() float64 { return math.Copysign(0, -1) }},
		"mixed":   {Fn: func() mixed { return mixed{"a", 1} }},
		"secret":  {Fn: func() secret { return secret{3} }},
	}
	for name, want := range map[string]string{
		"code":    `{"k":"ok","v":[{"v":"3"}]}`,
		"boxed":   `{"k":"ok","v":[{"y":"observe.code","v":"3"}]}`,
		"partial": `{"k":"error","v":[{"v":"7"}],"t":"no"}`,
		"nil":     `{"k":"ok","v":[{"k":"list","e":true}]}`,
		"empty":   `{"k":"ok","v":[{"k":"list"}]}`,
		"negzero": `{"k":"ok","v":[{"v":"0","m":true}]}`,
	} {
		if got := written(t, observed(t, targets, nil, name)); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if n := observed(t, targets, nil, "mixed").Values[0]; n.Hidden == "" || len(n.Parts) != 1 {
		t.Errorf("mixed: %+v", n)
	}
	said := []string{"github.com/135yshr/whisker/runtime/observe.secret"}
	if n := observed(t, targets, said, "secret").Values[0]; n.Said != nil || !n.Sayable {
		t.Errorf("not asked: %+v", n)
	}
	if n := observed(t, targets, said, Say+"secret").Values[0]; n.Said == nil || *n.Said != "secret 3" {
		t.Errorf("asked: %+v", n)
	}
}

// Not parallel: the steps of a call are counted by the process.
func TestTheAddressOfAVariableIsLeftOutWhereItIsAsked(t *testing.T) {
	place := fmt.Sprintf("%p", &contextType)
	targets := map[string]Target{
		"place": {Fn: func() string { return "at " + place + ", 0xdeadbeefdeadbeef, 0x12" }},
		"fails": {Fn: func() error { return errors.New("at " + place) }},
		"plain": {Fn: func() string { return "0xdeadbeefdeadbeef" }},
	}
	got := observed(t, targets, nil, Unplaced+"place")
	if got.Values[0].Value != `"at 0x…, 0xdeadbeefdeadbeef, 0x12"` || !got.Placed {
		t.Errorf("%+v", got)
	}
	for s, want := range map[string]string{
		"goroutine 1 [running]:\nmain.main()":           "goroutine …",
		"a goroutine 1 of 2":                            "a goroutine 1 of 2",
		"at /tmp/x/_counted/in/f.go:12: no":             "at in/f.go:…: no",
		`{"file":"/tmp/x/_counted/f.go","line":3}`:      `{"file":"f.go","line":3}`,
		"/a/_counted/f.go:1 and (/a/_counted/g.go:2:3)": "f.go:… and (g.go:…:3)",
		"src/f.go:12": "src/f.go:12",
	} {
		if got, _ := unplaced(s); got != want {
			t.Errorf("%q: got %q", s, got)
		}
	}
	if got := observed(t, targets, nil, "place"); !strings.Contains(got.Values[0].Value, place) || got.Placed {
		t.Errorf("%+v", got)
	}
	if got := observed(t, targets, nil, Unplaced+"fails"); got.Text != "at 0x…" || !got.Placed {
		t.Errorf("%+v", got)
	}
	if got := observed(t, targets, nil, Unplaced+"plain"); got.Values[0].Value != `"0xdeadbeefdeadbeef"` || got.Placed {
		t.Errorf("%+v", got)
	}
}

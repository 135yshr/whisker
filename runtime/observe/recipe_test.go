package observe

import (
	"bytes"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

type shown struct {
	Name string
	N    *int
	Tags map[string][]byte
}

type box struct{ v []string }

func (b box) String() string { return strings.Join(b.v, " ") }

func TestARecipeMakesAValueOfItsType(t *testing.T) {
	t.Parallel()
	makers := map[string]any{"NewBox": func(v ...string) (*box, error) { return &box{v}, nil },
		"NewOf": func(a, b string) box { return box{[]string{a, b}} }}
	one := 1
	for name, tt := range map[string]struct {
		token string
		want  any
	}{
		"a struct":                 {`("s",["Name","a"],["N",1],["Tags",[["k","v"]]],["Gone",2])`, shown{"a", &one, map[string][]byte{"k": []byte("v")}}},
		"a nil":                    {`("nil")`, (*shown)(nil)},
		"a list":                   {`[1,2]`, [2]int8{1, 2}},
		"anything":                 {`("any","list",[("any","int",3),("nil")])`, any([]any{3, nil})},
		"a time":                   {`("time",5,0)`, time.Unix(5, 0).UTC()},
		"a URL":                    {`("url","/a")`, &url.URL{Path: "/a"}},
		"what a maker gives":       {`("m","NewOf","a","b")`, &box{[]string{"a", "b"}}},
		"a maker of a value taken": {`("m","NewBox")`, box{[]string{}}},
	} {
		want := reflect.TypeOf(tt.want)
		if name == "anything" {
			want = reflect.TypeFor[any]()
		}
		v, why := build(tt.token, want, makers)
		if why != nil || !reflect.DeepEqual(v.Interface(), tt.want) {
			t.Errorf("%s: %#v (%+v), want %#v", name, v, why, tt.want)
		}
	}
	for name, tt := range map[string]struct {
		t    reflect.Type
		want string
	}{
		"a reader":   {reflect.TypeFor[io.Reader](), "xy"},
		"a stringer": {reflect.TypeFor[interface{ String() string }](), "xy"},
	} {
		word := map[string]string{"a reader": "reader", "a stringer": "stringer"}[name]
		v, why := build(`("`+word+`","xy")`, tt.t, nil)
		if why != nil {
			t.Fatalf("%s: %+v", name, why)
		}
		var got string
		switch x := v.Interface().(type) {
		case io.Reader:
			var b bytes.Buffer
			_, _ = b.ReadFrom(x)
			got = b.String()
		case interface{ String() string }:
			got = x.String()
		}
		if got != tt.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAMadeFunctionGivesTheSameForTheSame(t *testing.T) {
	t.Parallel()
	of := func() func(string, int) int {
		v, why := build(`("fn",7)`, reflect.TypeFor[func(string, int) int](), nil)
		if why != nil {
			t.Fatalf("%+v", why)
		}
		return v.Interface().(func(string, int) int)
	}
	f, g := of(), of()
	differs := false
	for i := range 20 {
		if f("a", i) != g("a", i) {
			t.Errorf("on %d: %d and %d", i, f("a", i), g("a", i))
		}
		differs = differs || f("a", i) != f("a", 0)
	}
	if !differs {
		t.Error("it gives one answer whatever it is given")
	}
}

// Not parallel, as TestWhatACallDidIsWritten.
func TestWhatIsLeftInWhatIsGivenIsSeen(t *testing.T) {
	targets := map[string]Target{"fill": {Fn: func(p *shown) int { p.Name += "!"; return 0 }, Operands: []Operand{{Recipe: true}}}}
	o := observed(t, targets, nil, "fill", `("s",["Name","a"])`)
	if len(o.After) != 1 || !strings.Contains(written(t, o), `a!`) {
		t.Errorf("%s", written(t, o))
	}
}

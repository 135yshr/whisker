package rt_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A pointer to a plain number or text is held as the pointer, not read: it is
// not a number, and a nil one is ().
func TestANilPointerToANumberIsUnit(t *testing.T) {
	t.Parallel()
	var none *int
	got := rt.CallGo("none", func() *int { return none })
	if _, isUnit := got.(*rt.UnitValue); !isUnit {
		t.Fatalf("got %s %q", got.Type(), got.String())
	}
	msg := defectOf(t, func() rt.Value { return rt.CallMember(got, "deref") }).String()
	if !strings.Contains(msg, "deref") {
		t.Errorf("deref of nil should be a defect naming deref, got %q", msg)
	}
}

func TestAPointerToANumberIsHeldAndNotEqualToUnit(t *testing.T) {
	t.Parallel()
	n := 3
	made := rt.CallGo("count", func() *int { return &n })
	if _, held := rt.AsOpaque(made); !held {
		t.Fatalf("not held: got %s %q", made.Type(), made.String())
	}
	if eq := rt.Equal(made, rt.NewUnit()); rt.Cond(eq) {
		t.Error("a pointer that is there equals ()")
	}
}

func TestDerefReadsThePointeeAgainEachTime(t *testing.T) {
	t.Parallel()
	n := 3
	made := rt.CallGo("count", func() *int { return &n })
	if got := rt.CallMember(made, "deref"); got.Type() != "Int" || got.String() != "3" {
		t.Fatalf("first: got %s %q", got.Type(), got.String())
	}
	n = 9
	if got := rt.CallMember(made, "deref"); got.String() != "9" {
		t.Errorf("after the pointee changed: got %q", got.String())
	}
}

func TestDerefOfAPointerToEachPlainKind(t *testing.T) {
	t.Parallel()
	u, f, s, b := uint64(5), 1.5, "tama", true
	rows := []struct {
		name, typ, want string
		fn              any
	}{
		{"uint", "UInt", "5", func() *uint64 { return &u }},
		{"float", "Float", "1.5", func() *float64 { return &f }},
		{"string", "String", "tama", func() *string { return &s }},
		{"bool", "Bool", "true", func() *bool { return &b }},
	}
	for _, r := range rows {
		made := rt.CallGo(r.name, r.fn)
		got := rt.CallMember(made, "deref")
		if got.Type() != r.typ || got.String() != r.want {
			t.Errorf("%s: got %s %q", r.name, got.Type(), got.String())
		}
	}
}

func TestAPointerToANumberShowsWhetherItPointsAtTheSame(t *testing.T) {
	t.Parallel()
	n := 3
	made := rt.CallGo("count", func() *int { return &n })
	was := made.String()
	if !strings.HasPrefix(was, "<*int #") || made.String() != was {
		t.Errorf("String: got %q", was)
	}
	if n = 4; made.String() == was {
		t.Errorf("String: got %q for 3 and 4", was)
	}
}

func TestAPointerToANumberGoesIntoJSONAsItsValue(t *testing.T) {
	t.Parallel()
	n := 3
	made := rt.CallGo("count", func() *int { return &n })
	got := rt.CallGo("marshal", func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	}, made)
	if s := got.String(); !strings.Contains(s, "3") || strings.Contains(s, "<") {
		t.Errorf("got %q", s)
	}
}

// What a call is asked to take as a pointer is a pointer, a (), or the value
// itself, which is given a pointer of its own.
func TestAPointerParameterTakesAPointerNilOrTheValue(t *testing.T) {
	t.Parallel()
	read := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	n := 7
	held := rt.CallGo("count", func() *int { return &n })
	for name, arg := range map[string]rt.Value{
		"pointer": held, "unit": rt.NewUnit(), "value": rt.NewInt(7),
	} {
		want := "7"
		if name == "unit" {
			want = "-1"
		}
		if got := rt.CallGo("read", read, arg); got.String() != want {
			t.Errorf("%s: got %q, want %q", name, got.String(), want)
		}
	}
}

type optional struct {
	Name *string
	Age  *int64
}

// A field that is a pointer is () when nil and a pointer when it is there,
// the same as a result.
func TestAPointerFieldIsUnitWhenNilAndAPointerWhenThere(t *testing.T) {
	t.Parallel()
	name := "tama"
	made := rt.CallGo("make", func() optional { return optional{Name: &name} })
	got := rt.GetMember(made, "name")
	if !strings.HasPrefix(got.String(), "<*string #") {
		t.Errorf("name: got %s %q", got.Type(), got.String())
	}
	if deref := rt.CallMember(got, "deref"); deref.String() != "tama" {
		t.Errorf("deref: got %q", deref.String())
	}
	age := rt.GetMember(made, "age")
	if _, isUnit := age.(*rt.UnitValue); !isUnit {
		t.Errorf("age: got %s %q", age.Type(), age.String())
	}
}

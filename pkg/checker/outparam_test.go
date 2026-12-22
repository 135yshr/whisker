package checker_test

import (
	"strings"
	"testing"
)

// _ marks where a Go function writes its result, so it goes in a call to Go
// and nowhere else.
func TestOutParamIsOnlyForGoCalls(t *testing.T) {
	t.Parallel()
	const refused = "_ marks a Go out-parameter, so it only goes in a call to a Go function"
	pre := "import go \"encoding/json\"\nfn f(a Int, b Int) Int { a }\n"
	tests := []struct {
		name, src, want string // want is empty when the program is accepted
	}{
		{"a Go package function", "effect fn g(t String) { v := json.unmarshal(t, _)\n print(v) }", ""},
		{"a member of a value", "effect fn g(c String) { v := c.read(_)\n print(v) }", ""},
		{"a Whisker function", "v := f(1, _)", refused},
		{"a builtin", "print(_)", refused},
		{"a bare name", "v := _", refused},
		{"inside an expression", "v := f(1, 2) + _", refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := check(t, pre+tt.src)
			if tt.want == "" {
				if len(errs) > 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			for _, e := range errs {
				if strings.Contains(e.Message, tt.want) {
					return
				}
			}
			t.Errorf("want an error containing %q, got %v", tt.want, errs)
		})
	}
}

// _ marks a Go out-parameter, so it never goes to a function field of a record
// the program declares: that field is a Whisker function, not a Go one.
func TestOutParamIsRefusedForARecordsFunctionField(t *testing.T) {
	t.Parallel()
	const refused = "_ marks a Go out-parameter, so it only goes in a call to a Go function"
	tests := []struct {
		name string
		src  string
	}{
		{"record field", "type Handler struct { run fn(Int) Int }\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  h := Handler(twice)\n  v := h.run(_)\n  v\n}\n"},
		{"sum variant", "type Job struct {\n  Quick(run fn(Int) Int)\n  Slow(run fn(Int) Int, delay Int)\n}\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  j := Quick(twice)\n  v := j.run(_)\n  v\n}\n"},
		{"non-function field", "type Cat struct { name String }\neffect fn use() String {\n  c := Cat(\"tama\")\n  v := c.name(_)\n  v\n}\n"},
		{"nested receiver", "type Handler struct { run fn(Int) Int }\ntype Wrap struct { h Handler }\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  w := Wrap(Handler(twice))\n  v := w.h.run(_)\n  v\n}\n"},
		{"piped call", "type Handler struct { run fn(Int) Int }\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  h := Handler(twice)\n  v := 5 |> h.run(_)\n  v\n}\n"},
		{"generic record", "type Box[T] struct { run fn(T) T }\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  v := Box(twice).run(_)\n  v\n}\n"},
		{"alias receiver", "type Handler struct { run fn(Int) Int }\ntype H = Handler\nfn twice(x Int) Int { x * 2 }\neffect fn use(h H) Int {\n  v := h.run(_)\n  v\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := effectErrs(t, tt.src)
			if !strings.Contains(got, refused) {
				t.Errorf("want an error containing %q, got:\n%s", refused, got)
			}
		})
	}
}

// A receiver whose type is not known (a type variable, an untyped parameter, a
// Go value) is not a record the program declares, so _ is not refused for it
// here. Its run-time check, which is what catches a record, is still there.
func TestOutParamIsAcceptedForAnUnknownReceiver(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"type variable", "effect fn f[T](c T) Int {\n  v := c.run(_)\n  v\n}\n"},
		// A value Go answers has a type nothing in the program declares.
		{"Go value member", "import go \"encoding/json\"\neffect fn f(text String) Result[Int, String] {\n  cat := json.unmarshal(text, _)?\n  Ok(cat.read(_))\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := effectErrs(t, tt.src); got != "" {
				t.Errorf("want no errors, got:\n%s", got)
			}
		})
	}
}

// The refusal of a record's function field says which field and which record
// it is, and the call gets exactly one error for it.
func TestOutParamRefusalForAFieldNamesItAndGivesOneError(t *testing.T) {
	t.Parallel()
	const want = "_ marks a Go out-parameter, so it only goes in a call to a Go function: run is a field of Handler, not a Go function"
	tests := []struct {
		name string
		src  string
	}{
		{"whisker", "type Handler struct { run fn(Int) Int }\nfn twice(x Int) Int { x * 2 }\neffect fn use() Int {\n  h := Handler(twice)\n  v := h.run(_)\n  v\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := effectErrs(t, tt.src)
			lines := strings.Split(strings.TrimSpace(got), "\n")
			if len(lines) != 1 {
				t.Fatalf("want exactly one error, got %d:\n%s", len(lines), got)
			}
			if !strings.Contains(got, want) {
				t.Errorf("want an error containing %q, got:\n%s", want, got)
			}
		})
	}
}

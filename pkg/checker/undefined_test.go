package checker_test

import (
	"strings"
	"testing"
)

// checkErrors runs the checker over source and returns its errors as one string.
func checkErrors(t *testing.T, src string) string {
	t.Helper()
	_, errs := check(t, src)
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Error())
	}
	return strings.Join(msgs, "\n")
}

// A name the program never bound used to reach the Go compiler untouched, so a
// misspelled builtin surfaced as `undefined: values` — generated Go leaking
// through, with no Whisker source position and no mention of the Whisker name.
func TestUndefinedNamesAreReported(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"unknown variable", `print(nosuchvar)`, "undefined variable nosuchvar"},
		{"unknown function", `print(values({"a": 1}))`, "undefined variable values"},
		{"a Go builtin is not a Whisker one", `print(min(1, 2))`, "undefined variable min"},
		{"misspelled builtin", `print(lenn("ab"))`, "undefined variable lenn"},
		{"unknown name inside a function", `fn f(n Int) Int { n + missing }
print(f(1))`, "undefined variable missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := checkErrors(t, tt.src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want it to contain %q", got, tt.want)
			}
		})
	}
}

// The check must not fire on anything a program may legitimately name.
func TestKnownNamesAreAccepted(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"builtin", `print(len(["a"]))`},
		{"fuzz seed builtin", `fn fuzzAdd(a Int) {
  seed(1)
  assertEq(a, a)
}`},
		{"top-level binding", `limit := 5
print(limit)`},
		{"top-level binding from a function", `limit := 5
fn under(n Int) Bool { n < limit }
print(under(1))`},
		{"user function", `fn f(n Int) Int { n }
print(f(1))`},
		{"nested function", `fn outer(x Int) Int {
  fn inner(y Int) Int { x + y }
  inner(10)
}
print(outer(5))`},
		{"recursive nested function", `fn outer(x Int) Int {
  fn down(y Int) Int {
    if y <= 0 { 0 } else { down(y - 1) }
  }
  down(x)
}
print(outer(3))`},
		{"lambda parameter", `double := fn(n Int) { n * 2 }
print(double(5))`},
		{"each parameter", `each(["a"], fn(w) { print(w) })`},
		{"imported package", `import "clock"
print(clock.now() > 0)`},
		// A function may be written above a binding it reads and still be called
		// after that binding runs — the compiler hoists top-level bindings to
		// package scope, and the interpreter runs the declarations first.
		{"a global bound after the function that reads it", `fn f() Int { truncate(x) }
x := 1
print(f())`},
		// Functions written side by side can call each other in either order.
		{"a nested function calling a later sibling", `fn outer(n Int) Int {
  fn first(y Int) Int { second(y) + 1 }
  fn second(y Int) Int { y * 2 }
  first(n)
}
print(outer(3))`},
		{"aliased package", `import t "clock"
print(t.now() > 0)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := checkErrors(t, tt.src); strings.Contains(got, "undefined variable") {
				t.Errorf("unexpected undefined-name error: %s", got)
			}
		})
	}
}

// A dict is keyed by string literals. Anything else was accepted and then
// dropped while generating code, so `{1: "a"}` built an empty dict rather
// than saying it could not be built.
func TestDictKeysMustBeStringLiterals(t *testing.T) {
	t.Parallel()
	rejected := []struct {
		name string
		src  string
	}{
		{"int key", `m := {1: "a"}`},
		{"bool key", `m := {true: "a"}`},
		{"variable key", `k := "a"
m := {k: 1}`},
		{"expression key", `m := {"a" + "b": 1}`},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := checkErrors(t, tt.src)
			if !strings.Contains(got, "Dict keys must be string literals") {
				t.Errorf("got %q, want it to reject the key", got)
			}
		})
	}

	t.Run("string literal keys are accepted", func(t *testing.T) {
		if got := checkErrors(t, `m := {"a": 1, "b": 2}`); got != "" {
			t.Errorf("unexpected errors: %s", got)
		}
	})
}

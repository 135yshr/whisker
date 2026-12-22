package env_test

import (
	"os"
	"testing"

	"github.com/135yshr/whisker/runtime/env"
	"github.com/135yshr/whisker/runtime/rt"
)

// unset guarantees the variable is absent, and restores whatever the runner had
// once the test finishes.
func unset(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestGet(t *testing.T) {
	t.Setenv("WHISKER_TOKEN", "s3cret")

	got := env.Get(rt.NewString("WHISKER_TOKEN"))
	if got.String() != "s3cret" {
		t.Errorf("got %q, want %q", got.String(), "s3cret")
	}
}

// An unset variable reads as (), so a caller can tell it apart from one set
// to the empty string.
// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestGetUnsetIsUnit(t *testing.T) {
	unset(t, "WHISKER_DEFINITELY_UNSET")

	got := env.Get(rt.NewString("WHISKER_DEFINITELY_UNSET"))
	if _, ok := got.(*rt.Failure); ok {
		t.Fatalf("expected (), got a Failure: %s", got.String())
	}
	if got.String() != "()" {
		t.Errorf("got %q, want %q", got.String(), "()")
	}
}

// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestGetEmptyIsNotUnset(t *testing.T) {
	t.Setenv("WHISKER_EMPTY", "")

	if got := env.Get(rt.NewString("WHISKER_EMPTY")); got.String() != "" {
		t.Errorf("got %q, want an empty string", got.String())
	}
	if got := env.Get(rt.NewString("WHISKER_EMPTY"), rt.NewString("fallback")); got.String() != "" {
		t.Errorf("a set-but-empty variable must not use the fallback, got %q", got.String())
	}
}

// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestGetFallback(t *testing.T) {
	unset(t, "WHISKER_DEFINITELY_UNSET")

	got := env.Get(rt.NewString("WHISKER_DEFINITELY_UNSET"), rt.NewString("fallback"))
	if got.String() != "fallback" {
		t.Errorf("got %q, want %q", got.String(), "fallback")
	}
}

func TestGetRejectsBadArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []rt.Value
	}{
		{"no arguments", nil},
		{"too many arguments", []rt.Value{
			rt.NewString("A"), rt.NewString("b"), rt.NewString("c"),
		}},
		{"non-string name", []rt.Value{rt.NewInt(1)}},
		{"empty name", []rt.Value{rt.NewString("")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expectDefect(t, func() { env.Get(tt.args...) })
		})
	}
}

// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestIsSet(t *testing.T) {
	t.Setenv("WHISKER_EMPTY", "")

	if got := env.IsSet(rt.NewString("WHISKER_EMPTY")); got.String() != "true" {
		t.Errorf("a set-but-empty variable is still set, got %q", got.String())
	}
	unset(t, "WHISKER_DEFINITELY_UNSET")
	if got := env.IsSet(rt.NewString("WHISKER_DEFINITELY_UNSET")); got.String() != "false" {
		t.Errorf("got %q, want false", got.String())
	}
}

// Not parallel: the package reads the process environment, which this test sets; that is what it exists to test, so no lookup is injected.
func TestNamesListsNamesOnly(t *testing.T) {
	t.Setenv("WHISKER_TOKEN", "s3cret")

	got := env.Names()
	l, ok := got.(*rt.List)
	if !ok {
		t.Fatalf("expected a List, got %T", got)
	}
	var found bool
	for v := range l.Iter() {
		if v.String() == "WHISKER_TOKEN" {
			found = true
		}
		// Listing values would make it far too easy to print a secret.
		if v.String() == "s3cret" {
			t.Fatal("names must not expose values")
		}
	}
	if !found {
		t.Error("expected WHISKER_TOKEN to be listed")
	}
}

func TestNamesIsSorted(t *testing.T) {
	t.Parallel()
	l, ok := env.Names().(*rt.List)
	if !ok {
		t.Fatal("expected a List")
	}
	prev := ""
	for v := range l.Iter() {
		if v.String() < prev {
			t.Fatalf("names are not sorted: %q came after %q", v.String(), prev)
		}
		prev = v.String()
	}
}

// A wrong argument count is a defect. These are called from
// generated Go, where a fixed arity would instead be a compile error.
func TestArityErrorsAreDefects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		got  func() rt.Value
	}{
		{"isSet with no arguments", func() rt.Value { return env.IsSet() }},
		{"isSet with two arguments", func() rt.Value { return env.IsSet(rt.NewString("A"), rt.NewString("B")) }},
		{"names with an argument", func() rt.Value { return env.Names(rt.NewString("A")) }},
		{"args with an argument", func() rt.Value { return env.Args(rt.NewString("A")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expectDefect(t, func() { tt.got() })
		})
	}
}

// The program's own name is left out: a program wants what it was asked to do,
// and the path it happens to be installed at is not part of that.
// Not parallel: replaces os.Args, which is process-wide.
func TestArgsLeavesOutTheProgramName(t *testing.T) {
	withArgs(t, "/usr/local/bin/probe", "--target", "https://example.test")

	got := env.Args()
	l, ok := got.(*rt.List)
	if !ok {
		t.Fatalf("expected a List, got %s", got.String())
	}
	if l.String() != "[--target, https://example.test]" {
		t.Errorf("got %s, want [--target, https://example.test]", l.String())
	}
}

// A program started with no arguments gets an empty List, so len answers
// without a special case for "none".
// Not parallel: replaces os.Args, which is process-wide.
func TestArgsWithNoArgumentsIsEmpty(t *testing.T) {
	withArgs(t, "/usr/local/bin/probe")

	if got := env.Args(); got.String() != "[]" {
		t.Errorf("got %s, want []", got.String())
	}
}

// withArgs replaces the command line for one test.
func withArgs(t *testing.T, args ...string) {
	t.Helper()
	original := os.Args
	os.Args = args
	t.Cleanup(func() { os.Args = original })
}

// expectDefect fails the test unless fn ends in a defect: a call made wrongly
// is the program's mistake, which nothing can catch.
func expectDefect(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if v, ok := rt.AsViolation(r); !ok || v.Kind != rt.KindDefect {
			t.Fatalf("recovered %#v, want a defect", r)
		}
	}()
	fn()
	t.Fatal("did not end in a defect")
}

package checker_test

import (
	"strings"
	"testing"
)

// The forms of ? by what the function around it returns (pkg/desugar).
func TestTheFormsOfQuestionMark(t *testing.T) {
	t.Parallel()
	pre := "type Oops struct { Bad(why String), Gone }\n" +
		"fn half(n Int) Result[Int, String] { if n % 2 == 0 { Ok(n / 2) } else { Err(\"odd\") } }\n" +
		"fn maybe(n Int) Option[Int] { if n > 0 { Some(n) } else { None } }\n"
	tests := []struct {
		name, src, want string // want is empty when the program is accepted
	}{
		{"result as it is", "fn f(n Int) Result[Int, String] { h := half(n)?\n Ok(h) }", ""},
		{"result mapped by a constructor", "fn f(n Int) Result[Int, Oops] { h := half(n) ? Bad\n Ok(h) }", ""},
		{"result mapped by a lambda", "fn f(n Int) Result[Int, Oops] { h := half(n) ? fn(e) { Bad(e) }\n Ok(h) }", ""},
		{"option into a result", "fn f(n Int) Result[Int, Oops] { h := maybe(n) ? fn() { Gone }\n Ok(h) }", ""},
		{"option into a result by a variant", "fn f(n Int) Result[Int, Oops] { h := maybe(n) ? Gone\n Ok(h) }", ""},
		{"option in an option", "fn f(n Int) Option[Int] { h := maybe(n)?\n Some(h) }", ""},
		{"option without a way to make an error", "fn f(n Int) Result[Int, Oops] { h := maybe(n)?\n Ok(h) }", "has no error to pass on: write maybe(n) ? f to give one"},
		{"option mapped in an option", "fn f(n Int) Option[Int] { h := maybe(n) ? fn() { 1 }\n Some(h) }", "write maybe(n)? to give back None"},
		{"result in an option", "fn f(n Int) Option[Int] { h := half(n)?\n Some(h) }", "has no error to hold it"},
		{"error types that differ", "fn f(n Int) Result[Int, Int] { h := half(n)?\n Ok(h) }", "has to be assignable to the error type"},
		{"a lambda that takes an argument for an option", "fn f(n Int) Result[Int, String] { h := maybe(n) ? fn(a) { \"x\" }\n Ok(h) }", "f takes no arguments"},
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
				if strings.Contains(strings.ToLower(e.Message), strings.ToLower(tt.want)) {
					return
				}
			}
			t.Fatalf("got %v, want a message with %q", errs, tt.want)
		})
	}
}

// The f of an exit-form ? (at the top level) is checked as it is inside a
// function: a Result hands it its error, an Option hands it nothing.
func TestTheMapperOfAnExitTryIsChecked(t *testing.T) {
	t.Parallel()
	wskPre := "fn half(n Int) Result[Int, String] { if n % 2 == 0 { Ok(n / 2) } else { Err(\"odd\") } }\n" +
		"fn maybe(n Int) Option[Int] { if n > 0 { Some(n) } else { None } }\n" +
		"fn two(a String, b String) String { a + b }\nfn num(n Int) Int { n }\nfn one(e String) String { e }\nfn none() String { \"x\" }\n"
	tests := []struct{ name, pre, src, want string }{
		{"valid", wskPre, "x := half(3) ? one\n", ""},
		{"valid option", wskPre, "x := maybe(3) ? none\n", ""},
		{"wrong arity", wskPre, "x := half(3) ? two\n", "takes more arguments"},
		{"wrong type", wskPre, "x := half(3) ? num\n", "Int"},
		{"option mapper with an argument", wskPre, "x := maybe(3) ? one\n", "takes more arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := wskErrs(t, tt.pre+tt.src)
			if tt.want == "" {
				if got != "" {
					t.Fatalf("unexpected errors: %s", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("got %q, want a message with %q", got, tt.want)
			}
		})
	}
}

package interpreter

import (
	"strings"
	"testing"
)

// An error of a type the program defined is a plain value in Err, and match
// takes it apart by its constructor.
func TestAStructuredErrorIsTakenApartByConstructorPatterns(t *testing.T) {
	t.Parallel()
	prelude := `type ParseError struct {
  Empty
  BadDigit(ch String)
}
fn bad(e ParseError) Result[Int, ParseError] { Err(e) }
fn why(e ParseError) String {
  match e { BadDigit(c) => c, Empty => "empty" }
}
fn show(r Result[Int, ParseError]) String {
  match r { Ok(n) => toString(n), Err(e) => why(e) }
}
`
	for body, want := range map[string]string{
		`print(show(bad(BadDigit("x"))))`: "x",
		`print(show(bad(Empty)))`:         "empty",
		`print(show(Ok(3)))`:              "3",
	} {
		if got := strings.TrimSpace(run(t, prelude+body)); got != want {
			t.Errorf("%q printed %q, want %q", body, got, want)
		}
	}
}

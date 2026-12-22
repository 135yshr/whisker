package checker_test

import (
	"strings"
	"testing"
)

func TestTheSameRequirementIDTwiceIsAnError(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f(x Int) Int
  ensures "PASSWORD-2": result > 0
{
  x
}

fn g(x Int) Int
  requires "PASSWORD-2": x > 0
{
  x
}
`)
	if !strings.Contains(got, `requirement ID "PASSWORD-2"`) ||
		!strings.Contains(got, "the ensures clause of f at line 2") ||
		!strings.Contains(got, "the requires clause of g at line 8") {
		t.Errorf("errors:\n%s", got)
	}
}

func TestTwoRequirementIDsThatBecomeOneNameAreAnError(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f(x Int) Int
  ensures "PASSWORD-2": result > 0
  ensures "PASSWORD_2": result > -1
{
  x
}
`)
	if !strings.Contains(got, `"PASSWORD-2"`) || !strings.Contains(got, `"PASSWORD_2"`) ||
		!strings.Contains(got, "PASSWORD_2 in Lean") {
		t.Errorf("errors:\n%s", got)
	}
}

func TestDistinctRequirementIDsAreAccepted(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f(x Int) Int
  requires "PASSWORD-1": x > 0
  ensures "PASSWORD-2": result > 0
  ensures result > -1
{
  x
}
`)
	if got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

// A function inside another is held to the same rule.
func TestARequirementIDInANestedFunctionCounts(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f(x Int) Int
  ensures "A-1": result > 0
{
  fn g(y Int) Int
    ensures "A-1": result > 0
  {
    y
  }
  g(x)
}
`)
	if !strings.Contains(got, `requirement ID "A-1"`) {
		t.Errorf("errors:\n%s", got)
	}
}

// An ID with no character a Lean name takes is named req__, so two such IDs
// become one name, and are refused as any two are.
func TestTwoIDsOfNoNameCharacterAreAnError(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f(x Int) Int
  ensures "-": result > 0
  ensures "要": result > -1
{
  x
}
`)
	if !strings.Contains(got, `"-"`) || !strings.Contains(got, `"要"`) || !strings.Contains(got, "req__ in Lean") {
		t.Errorf("errors:\n%s", got)
	}
}

// A function declared inside a lambda in a contract clause is held to the
// same rule as one declared in a body.
func TestARequirementIDInAFunctionInAClauseCounts(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `fn f() Bool
  requires (fn() {
    fn g() Bool
      ensures "DUP": result
    { true }
    g()
  })()
  ensures "DUP": result
{ true }
`)
	if !strings.Contains(got, `requirement ID "DUP"`) {
		t.Errorf("errors:\n%s", got)
	}
}

// An ID that starts as the markers of a proof file do is refused, whatever its
// case and the spaces before it, so that no output can write a marker of it.
func TestARequirementIDThatStartsAsAMarkerIsAnError(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"whisker: end", "whisker:", "  Whisker: proof x", "WHISKER:lemmas", `\twhisker: end`} {
		got := contractErrs(t, "fn f(x Int) Int\n  requires \""+id+"\": x > 0\n{\n  x\n}\n")
		if !strings.Contains(got, `starts with "whisker:"`) {
			t.Errorf("ID %q: errors:\n%s", id, got)
		}
	}
	for _, id := range []string{"whisker", "whisker-1: a", "the whisker: one"} {
		got := contractErrs(t, "fn f(x Int) Int\n  ensures \""+id+"\": result == x\n{\n  x\n}\n")
		if got != "" {
			t.Errorf("ID %q: errors:\n%s", id, got)
		}
	}
}

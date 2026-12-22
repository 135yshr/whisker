package linter

import "testing"

// The result forms (`?`, Ok, Err, match on a Result) raise no shadowing
// diagnostic, and a binding named err shadows nothing: err is not a builtin.
func TestTheResultFormsRaiseNoFalsePositives(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn parse(s String) Result[Int, String] {
  if s == "" { Err("empty") } else { Ok(1) }
}
fn twice(s String) Result[Int, String] {
  n := parse(s)?
  Ok(n * 2)
}
fn safe(s String) Int { unwrapOr(parse(s), 0) }
fn handled(s String) Int { match parse(s) { Ok(n) => n, Err(err) => 0 } }
print(safe("1"), handled("2"))
`)
	if got := only(diags, "shadows-builtin"); len(got) > 0 {
		t.Errorf("unexpected diagnostics %v", got)
	}
}

// A name the language dropped is free to be bound: a binding called `try`
// shadows nothing.
func TestADroppedBuiltinNameShadowsNothing(t *testing.T) {
	t.Parallel()
	if got := only(lint(t, "try := 1\nprint(try)\n"), "shadows-builtin"); len(got) > 0 {
		t.Errorf("try: %v", got)
	}
}

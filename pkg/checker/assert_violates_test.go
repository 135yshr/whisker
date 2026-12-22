package checker_test

import "testing"

// assertViolates turns a defect inside the block into
// its own assertion failure; a Result inside it is an ordinary value.
func TestAssertViolatesTakesAResultInsideItsBlock(t *testing.T) {
	t.Parallel()
	src := "fn safe(s String) Result[String, String] {\n  if s == \"\" { Err(\"empty\") } else { Ok(s) }\n}\n" +
		"effect fn helper() String {\n  assertViolates(fn() { unwrapOr(safe(\"\"), \"x\") })\n  \"ok\"\n}\n"
	if got := checkErrors(t, src); got != "" {
		t.Errorf("unexpected errors:\n%s", got)
	}
}

package linter

import "testing"

func TestEmptyBlockRule_EmptyIfIsSaidInWhiskersWords(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn f(n Int) Int {
  if n > 1 {
  }
  n
}`)
	found := findByRule(diags, "empty-block")
	if len(found) != 1 || found[0].Message != "if block has an empty body" {
		t.Fatalf("got %v, want one warning that the if block has an empty body", found)
	}
}

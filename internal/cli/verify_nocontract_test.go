package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A callee with no contract at all is verified too, before a caller relies on
// it: here it divides by what may be zero, so the caller is not proved. With
// -no-try, as what is checked is what the proof says; a run would find the
// zero.
func TestACallerOfACalleeWithNoContractIsNotProvedWhenTheCalleeFails(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `fn helper(x Int) Int {
  10 / x
}
fn f(x Int) Int
  ensures result == 0
{
  y := helper(x)
  0
}
`, "-no-try")
	if strings.Contains(out, "proved: f") || !strings.Contains(out, "unknown: f") || code == 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

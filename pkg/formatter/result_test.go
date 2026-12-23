package formatter

import (
	"testing"
)

// A ? sits against what it follows, and the next thing keeps its space (#254).
func TestFormatWritesQuestionAgainstItsOperand(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		in, want string
	}{
		"whisker spaced": {"fn g() Result[Int, Error] {\n  n := parse(s) ?\n  return n ? * 2\n}\n", "fn g() Result[Int, Error] {\n  n := parse(s)?\n  return n? * 2\n}\n"},
		"whisker bare":   {"check( 5 )?\n", "check(5)?\n"},
		"whisker minus":  {"a := f()? - 1\n", "a := f()? - 1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got := plain(tc.in, "t")
			if got != tc.want {
				t.Errorf("formatted\n%q\nwant\n%q", got, tc.want)
			}
			if again := plain(got, "t"); again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

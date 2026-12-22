package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const evenOdd = `fn isEven(n Int) Bool
  requires n >= 0
%s
{
  if n == 0 { true } else { isOdd(%s) }
}
fn isOdd(n Int) Bool
  requires n >= 0
%s
{
  if n == 0 { false } else { isEven(n - 1) }
}
`

func mutual(evenEnsures, evenArg, oddEnsures string) string {
	s := strings.Replace(evenOdd, "%s", evenEnsures, 1)
	s = strings.Replace(s, "%s", evenArg, 1)
	return strings.Replace(s, "%s", oddEnsures, 1)
}

// Functions that call each other are proved together by induction on an
// integer that decreases in every call.
func TestMutuallyRecursiveFunctionsAreProvedTogether(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, src := range map[string]string{
		"no ensures":   mutual("", "n - 1", ""),
		"with ensures": mutual("  ensures result == (n % 2 == 0)", "n - 1", "  ensures result == (n % 2 == 1)"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, code := verifyFile(t, dialect.Whisker, src)
			if !strings.Contains(out, "proved: isEven") || !strings.Contains(out, "proved: isOdd") || code != 0 {
				t.Errorf("code %d:\n%s", code, out)
			}
		})
	}
}

// A group is proved only when every member is: one that fails leaves the others
// unknown, resting on it, and nothing is proved. With -no-try, as what is
// checked is what the proof says of the group.
func TestAFailingMemberLeavesTheGroupUnproved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, mutual("  ensures result == (n % 2 == 0)", "n - 1", "  ensures result == (n % 2 == 0)"), "-no-try")
	if strings.Contains(out, "proved: ") || code == 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
	if !strings.Contains(out, "relies on the contract of") {
		t.Errorf("a member that held up should say what it rests on:\n%s", out)
	}
}

// A call that does not decrease the measure is never proved.
func TestMutualRecursionThatDoesNotDecreaseIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, mutual("", "n + 1", ""))
	if strings.Contains(out, "proved: ") || code == 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// Mutual recursion on the rest of a list is proved too.
func TestMutualRecursionOnTheRestOfAList(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `fn evens(xs List[Int]) Bool
  ensures result == true
{
  match xs {
    [] => true,
    [_, ..tail] => odds(tail)
  }
}
fn odds(xs List[Int]) Bool
  ensures result == true
{
  match xs {
    [] => true,
    [_, ..tail] => evens(tail)
  }
}
`)
	if !strings.Contains(out, "proved: evens") || !strings.Contains(out, "proved: odds") || code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

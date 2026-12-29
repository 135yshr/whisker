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

// A member whose proof is taken back for what it rests on outside the group
// takes the proofs of the other members with it, whichever of them comes first
// in the file.
func TestAGroupRestingOnWhatIsNotProvedIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	group := func(inPong string) string {
		return `fn ping(n Int) Bool
  requires n >= 0
  ensures result == true
{
  if n == 0 { true } else { pong(n - 1) }
}
fn pong(n Int) Bool
  requires n >= 0
  ensures result == true
{
  if n == 0 { ` + inPong + ` } else { pang(n - 1) }
}
fn pang(n Int) Bool
  requires n >= 0
  ensures result == true
{
  if n == 0 { true } else { ping(n - 1) }
}
`
	}
	for name, src := range map[string]string{
		"a callee":              group("helper(n) == 0") + "fn helper(x Int) Int\n  ensures result == 0\n{ 1 }\n",
		"the clauses of a type": group("Up(1).a == 1") + "type Up struct { a Int }\n  requires a + 1 > a\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, code := verifyFile(t, dialect.Whisker, src, "-strict", "-no-try")
			if code == 0 || strings.Contains(out, "proved: p") {
				t.Errorf("code %d:\n%s", code, out)
			}
			for _, want := range []string{
				"unknown: ping (it relies on the contract of pong, which is not proved)",
				"unknown: pong (it relies on ",
				"unknown: pang (it relies on the contract of pong, which is not proved)",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in:\n%s", want, out)
				}
			}
		})
	}
}

// A member that is skipped for what it calls leaves none of the group proved:
// the others are skipped if it promises nothing, and unknown if it does.
func TestAGroupWithASkippedMemberIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	group := func(ensures string) string {
		return `fn starts(s String) Bool { toString([len(s)]) == s }
fn ping(n Int) Bool
  requires n >= 0
{
  if n == 0 { true } else { pong(n - 1) }
}
fn pong(n Int) Bool
  requires n >= 0
` + ensures + `{
  if n == 0 { starts("x") || true } else { ping(n - 1) }
}
`
	}
	for name, tc := range map[string]struct{ ensures, want string }{
		"promises nothing": {"", "skipped: ping (it relies on pong, which is skipped)"},
		"promises":         {"  ensures result == true\n", "unknown: ping (it relies on the contract of pong, which is not proved)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, group(tc.ensures), "-strict", "-no-try")
			if strings.Contains(out, "proved: ping") || !strings.Contains(out, tc.want) {
				t.Errorf("no %q in:\n%s", tc.want, out)
			}
		})
	}
}

// A group is proved on another parameter than the first that could be its
// measure, and not where none falls at every call round it.
func TestAGroupIsProvedOnAnotherMeasure(t *testing.T) {
	t.Parallel()
	needZ3(t)
	src := `fn ga(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result >= 0
{
  if b == 0 { a } else { gb(b, a % b) }
}
fn gb(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result >= 0
{
  if b == 0 { a } else { ga(b, a % b) }
}
`
	out, code := verifyFile(t, dialect.Whisker, src)
	if !strings.Contains(out, "proved: ga") || !strings.Contains(out, "proved: gb") || code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
	for name, wrong := range map[string]string{
		"in turns":        strings.ReplaceAll(src, "a % b", "a"),
		"a false promise": strings.Replace(src, "result >= 0", "result <= 5", 1),
	} {
		out, code = verifyFile(t, dialect.Whisker, wrong, "-no-try")
		if strings.Contains(out, "proved: ") || code == 0 {
			t.Errorf("%s: code %d:\n%s", name, code, out)
		}
	}
}

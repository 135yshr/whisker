package interpreter

import (
	"strings"
	"testing"
)

func TestListPatternsMatchByLengthAndElements(t *testing.T) {
	t.Parallel()
	prelude := `fn shape(xs List[Int]) String {
  match xs {
    [] => "empty",
    [0] => "zero",
    [x] => "one",
    [1, y] => "one then " + toString(y),
    [a, b, ..r] => "many " + toString(len(r))
  }
}
`
	for body, want := range map[string]string{
		`print(shape([]))`:           "empty",
		`print(shape([0]))`:          "zero",
		`print(shape([7]))`:          "one",
		`print(shape([1, 5]))`:       "one then 5",
		`print(shape([2, 5]))`:       "many 0",
		`print(shape([1, 2, 3, 4]))`: "many 2",
	} {
		if got := strings.TrimSpace(run(t, prelude+body)); got != want {
			t.Errorf("%q printed %q, want %q", body, got, want)
		}
	}
}

func TestListPatternRestIsAList(t *testing.T) {
	t.Parallel()
	got := run(t, `fn tailOf(xs List[Int]) List[Int] {
  match xs { [_, ..r] => r, _ => [] }
}
print(tailOf([1, 2, 3]))
print(tailOf([1]))
print(tailOf([]))
`)
	if got != "[2, 3]\n[]\n[]\n" {
		t.Errorf("printed %q", got)
	}
}

func TestListPatternsNest(t *testing.T) {
	t.Parallel()
	got := run(t, `type Option struct { Some(value), None }
fn f(xs List[Option]) String {
  match xs {
    [Some(a), Some(b)] => "two " + toString(a + b),
    [Some(a), ..r] => "some " + toString(a),
    [None, ..r] => "none first",
    [] => "empty"
  }
}
print(f([Some(1), Some(2)]))
print(f([Some(1)]))
print(f([None, Some(1)]))
print(f([]))
fn g(xss List[List[Int]]) Int {
  match xss { [[a, ..r], ..t] => a, [[], ..t] => 0, [] => -1 }
}
print(g([[5, 6], [7]]))
print(g([[], [7]]))
print(g([]))
`)
	if got != "two 3\nsome 1\nnone first\nempty\n5\n0\n-1\n" {
		t.Errorf("printed %q", got)
	}
}

func TestAListPatternOnAnUnknownValueIsTestedWhenRun(t *testing.T) {
	t.Parallel()
	got := run(t, `f := fn(v) { match v { [] => "empty", [x, ..r] => "list", _ => "other" } }
print(f([]), f([1]), f(3), f("ab"))
`)
	if got != "empty list other other\n" {
		t.Errorf("printed %q", got)
	}
}

func TestListPatternWithAGuard(t *testing.T) {
	t.Parallel()
	got := run(t, `fn f(xs List[Int]) String {
  match xs { [x, .._] if x > 5 => "big", [_, .._] => "small", [] => "none" }
}
print(f([9]), f([1]), f([]))
`)
	if got != "big small none\n" {
		t.Errorf("printed %q", got)
	}
}

func TestWhiskerListPatterns(t *testing.T) {
	t.Parallel()
	got, err := runErr(t, `fn total(xs List[Int], acc Int) Int {
  match xs {
    [] => acc,
    [x, ..rest] => total(rest, acc + x)
  }
}
print(total([1, 2, 3, 4], 0))
`)
	if err != nil || got != "10\n" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestATailCallInAListPatternArmRunsAsALoop(t *testing.T) {
	t.Parallel()
	got, err := runErr(t, `fn total(xs List[Int], acc Int) Int {
  match xs { [] => acc, [x, ..rest] => total(rest, acc + x) }
}
print(total(range(0, 1000000), 0))
`)
	if err != nil || got != "499999500000\n" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestLiteralPatternOfAnotherKindDoesNotMatch(t *testing.T) {
	t.Parallel()
	prelude := `type Option struct { Some(value), None }

fn describe(found Option) String {
  match found {
    Some(0) => "zero",
    Some(Some(x)) => "nested " + toString(x),
    Some(x) => "got " + toString(x),
    None => "nothing"
  }
}
`
	for body, want := range map[string]string{
		`print(describe(Some(0)))`:       "zero",
		`print(describe(Some(Some(7))))`: "nested 7",
		`print(describe(Some(4)))`:       "got 4",
		`print(describe(None))`:          "nothing",
	} {
		if got := strings.TrimSpace(run(t, prelude+body)); got != want {
			t.Errorf("%q printed %q, want %q", body, got, want)
		}
	}
}

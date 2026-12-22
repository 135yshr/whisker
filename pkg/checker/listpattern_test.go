package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/types"
)

// listMatch wraps arms in a function over a List[Int] and checks it.
func listMatch(t *testing.T, arms string) []*checker.TypeError {
	t.Helper()
	_, errs := check(t, "fn f(xs List[Int]) Int {\n  match xs {\n"+arms+"\n  }\n}\n")
	return errs
}

func TestListPatternsThatCoverEveryList(t *testing.T) {
	t.Parallel()
	for _, arms := range []string{
		"[] => 0, [_, .._] => 1",
		"[] => 0, [x] => 1, [x, y, .._] => 2",
		"[] => 0, [x] => 1, [x, y] => 2, [x, y, z, ..r] => 3",
		"[x, ..r] => 1, [] => 0",
		"_ => 0",
		"[..r] => 0",
		"[] => 0, [_, ..r] => 1, _ => 2",
		"[] => 0, [0, .._] => 1, [x, .._] => 2",
	} {
		if errs := listMatch(t, arms); len(errs) > 0 {
			t.Errorf("%s: unexpected errors %v", arms, errs)
		}
	}
}

func TestListPatternsThatMissAList(t *testing.T) {
	t.Parallel()
	for arms, missing := range map[string]string{
		"[] => 0":                         "[_, .._]",
		"[x, ..r] => 1":                   "[]",
		"[] => 0, [_, _, .._] => 1":       "[_]",
		"[] => 0, [x] => 1":               "[_, _, .._]",
		"[] => 0, [x] => 1, [x, y] => 2":  "[_, _, _, .._]",
		"[] => 0, [0, .._] => 1":          "[_]",
		"[] => 0, [x, ..r] if x > 0 => 1": "[_, .._]",
		"[0] => 0, [x, .._] => 1":         "[]",
	} {
		errs := listMatch(t, arms)
		if len(errs) != 1 || !strings.Contains(errs[0].Message, "does not cover "+missing+";") {
			t.Errorf("%s: want an error naming %s, got %v", arms, missing, errs)
		}
	}
}

func TestNestedListPatternsAreCheckedForCoverage(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `fn f(xs List[List[Int]]) Int {
  match xs { [] => 0, [[], ..r] => 1, [[a, ..b], ..r] => 2 }
}`)
	if len(errs) != 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	_, errs = check(t, `fn f(xs List[List[Int]]) Int {
  match xs { [] => 0, [[], ..r] => 1 }
}`)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "does not cover [[_, .._]]") {
		t.Errorf("want the missing nested shape named, got %v", errs)
	}
}

func TestListPatternBindingTypes(t *testing.T) {
	t.Parallel()
	// The element is an Int and the rest a List[Int].
	_, errs := check(t, `fn f(xs List[Int]) String {
  match xs { [] => "", [x, ..r] => x }
}`)
	if !strings.Contains(errorsText(errs), "expected String but got Int") {
		t.Errorf("want x to be an Int, got %v", errs)
	}
	_, errs = check(t, `fn f(xs List[Int]) Int {
  match xs { [] => 0, [x, ..r] => r }
}`)
	if !strings.Contains(errorsText(errs), "expected Int but got List[Int]") {
		t.Errorf("want r to be a List, got %v", errs)
	}
	info, errs := check(t, `fn f(xs List[Int]) Int {
  match xs { [] => 0, [x, ..r] => x + len(r) }
}`)
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	_ = info
	_ = types.IntType{}
}

func TestAListPatternOnAnUnknownTypeIsAllowed(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `f := fn(xs) { match xs { [] => 0, [x, ..r] => x } }`)
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}

func TestAListPatternOnANonListIsAnError(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `fn f(n Int) Int {
  match n { [a] => 1, _ => 2 }
}`)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "a list pattern can never match a value of type Int") {
		t.Errorf("got %v", errs)
	}
}

func TestAListPatternBindsEachNameOnce(t *testing.T) {
	t.Parallel()
	errs := listMatch(t, "[x, x] => 0, _ => 1")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "x is bound twice") {
		t.Errorf("got %v", errs)
	}
}

// errorsText joins the messages of errs, so a test can look for one anywhere
// in the list without depending on the order the checker reports them in.
func errorsText(errs []*checker.TypeError) string {
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Message)
	}
	return strings.Join(msgs, "\n")
}

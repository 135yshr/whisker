package compiler_test

import (
	"strings"
	"testing"
)

// bothAgree runs a program both ways, holds the two outputs to each other, and
// returns it.
func bothAgree(t *testing.T, src string) string {
	t.Helper()
	compiled, cfail := runCompiled(t, src)
	interpreted, ifail := runInterpreted(t, src)
	if cfail != "" || ifail != "" {
		t.Fatalf("a program failed: compiled %q, interpreted %q", cfail, ifail)
	}
	if compiled != interpreted {
		t.Errorf("backends disagree:\ncompiled:\n%s\ninterpreted:\n%s", compiled, interpreted)
	}
	return compiled
}

const contractProgram = `
// Typed: every type is native, so the check is written in native Go.
fn f(x Int) Int
  requires x > 0
  ensures result >= 0
{
  if x == 5 { 0 - 3 } else { x }
}

// Boxed: a List is not a native type.
fn first(xs List) Int
  requires len(xs) > 0
  requires len(xs) < 3
  ensures result > 0
{
  unwrapOr(head(xs), 0)
}

fn fact(n Int) Int
  requires n >= 0
{
  if n <= 1 { 1 } else { n * fact(n - 1) }
}

fn noContract(x Int) Int {
  x + 1
}

// A broken contract is a defect, so assertViolates is the one thing that can look at it.
print(f(2))
print(assertViolates(fn() { f(0) }).clause)
print(assertViolates(fn() { f(5) }).clause)
print(first([1]))
print(assertViolates(fn() { first([]) }).clause)
print(assertViolates(fn() { first([1, 2, 3]) }).clause)
print(assertViolates(fn() { first([0 - 4]) }).clause)
print(fact(5))
print(assertViolates(fn() { fact(0 - 1) }).clause)
print(noContract(1))
`

const contractWant = `2
x > 0
result >= 0
1
len(xs) > 0
len(xs) < 3
result > 0
120
n >= 0
2
`

func TestContractsAreCheckedAtRunTime(t *testing.T) {
	t.Parallel()
	if got := bothAgree(t, contractProgram); got != contractWant {
		t.Errorf("got:\n%s\nwant:\n%s", got, contractWant)
	}
}

func TestOnlyTheViolatedRequiresIsNamed(t *testing.T) {
	t.Parallel()
	got := bothAgree(t, `
fn f(x Int, y Int) Int
  requires x > 0
  requires y > 0
{
  x + y
}
print(assertViolates(fn() { f(1, 0) }).clause)
`)
	if got != "y > 0\n" {
		t.Errorf("got %q", got)
	}
}

func TestContractOnAFunctionOverARecordAndANestedFunction(t *testing.T) {
	t.Parallel()
	got := bothAgree(t, `
type Counter struct { n Int }

fn take(c Counter, k Int) Int
  requires k <= c.n
  ensures result >= 0
{
  c.n - k
}

fn outer(x Int) Int {
  fn inner(y Int) Int
    requires y > 0
  {
    y * 2
  }
  inner(x)
}

c := Counter(3)
print(take(c, 2))
print(assertViolates(fn() { take(c, 5) }).clause)
print(outer(4))
print(assertViolates(fn() { outer(0) }).function)
`)
	want := "1\nk <= c.n\n8\ninner\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A clause that cannot be worked out is a defect of its own, not a broken
// contract: the program ends, with the reason the clause failed.
func TestAContractThatFailsItselfIsADefect(t *testing.T) {
	t.Parallel()
	src := `
fn f(xs List) Int
  requires 1 / len(xs) > 0
{
  1
}
print(f([]))
`
	for name, run := range map[string]func(*testing.T, string) (string, string){"compiled": runCompiled, "interpreted": runInterpreted} {
		out, failure := run(t, src)
		if out != "" || failure == "" || strings.Contains(failure, "contract violated") {
			t.Errorf("%s: printed %q and failed with %q, want a defect that is not a broken contract", name, out, failure)
		}
	}
}

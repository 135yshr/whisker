package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A proof that leans on a callee's ensures stands only if the callee's does.
func TestACallerOfASkippedCalleeIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	// `bad` is recursive, so it is skipped, and its ensures is false.
	out, code := verifyFile(t, dialect.Whisker, `fn bad(n Int) Int
  requires n >= 0
  ensures result < 0
{
  if n == 0 { 1 } else { bad(n - 1) }
}
fn caller(n Int) Int
  requires n >= 0
  ensures result < 0
{
  bad(n)
}
`)
	if code == 0 || strings.Contains(out, "proved: caller") || !strings.Contains(out, "unknown: caller") ||
		!strings.Contains(out, "relies on the contract of bad") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A callee with no ensures promises nothing, so a proof that calls it leans on
// nothing of it; but what it does is outside what verify reads, so when it is
// skipped its caller is skipped as well, not left unknown.
func TestACallerOfASkippedCalleeWithNoEnsuresIsSkipped(t *testing.T) {
	t.Parallel()
	needZ3(t)
	// `starts` is skipped: verify does not write a list with toString.
	out, code := verifyFile(t, dialect.Whisker, `fn starts(s String, p String) Bool { toString([len(s)]) == p }
fn force(w String) Bool { starts(w, "--force") || (starts(w, "+") && len(w) > 1) }
`, "-strict")
	if !strings.Contains(out, "skipped: starts") || !strings.Contains(out, "skipped: force (it calls starts, which is skipped)") || code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A callee that fails outweighs one that is skipped: the caller is unknown,
// whichever it calls first.
func TestACallerOfASkippedAndAFailingCalleeIsUnknown(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `fn starts(s String, p String) Bool { toString([len(s)]) == p }
fn tenth(x Int) Int { 10 / x }
fn f(w String, x Int) Bool { starts(w, "a") && tenth(x) > 0 }
`, "-strict")
	if !strings.Contains(out, "unknown: f (it relies on the contract of tenth") || code == 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestACallerOfAProvedCalleeIsProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `fn id(n Int) Int
  ensures result == n
{
  n
}
fn twice(n Int) Int
  ensures result == n
{
  id(id(n))
}
`)
	if code != 0 || !strings.Contains(out, "proved: id") || !strings.Contains(out, "proved: twice") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// Two functions that each assume the other's ensures prove nothing.
func TestMutualAssumptionsAreNotAProof(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `fn a(n Int) Int
  ensures result < 0
{
  b(n)
}
fn b(n Int) Int
  ensures result < 0
{
  a(n)
}
`)
	if code == 0 || strings.Contains(out, "proved:") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

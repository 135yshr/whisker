package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
)

// writeFiles writes each file, a name and what it holds, into a directory of
// its own, which it answers.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// verifyPaths runs verify on the paths.
func verifyPaths(t *testing.T, args ...string) (output string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = runVerify(envOf(t), args, &out, &errOut)
	return out.String() + errOut.String(), code
}

// verifyPair runs verify on a directory holding f.wsk and f_test.wsk.
func verifyPair(t *testing.T, source, test string, flags ...string) (output string, code int) {
	t.Helper()
	needZ3(t)
	dir := writeFiles(t, map[string]string{"f.wsk": source, "f_test.wsk": test})
	return verifyPaths(t, append(flags, dir)...)
}

// testRun runs `whisker test` on f_test.wsk beside source, and answers what it
// printed and whether it passed.
func testRun(t *testing.T, source, test string) (output string, passed bool) {
	t.Helper()
	short.Skip(t)
	dir := writeFiles(t, map[string]string{"f.wsk": source, "f_test.wsk": test})
	var out bytes.Buffer
	c := compiler.New(nil)
	c.SetOutput(&out, &out)
	c.SetPropSeed(1)
	err := c.RunTest(filepath.Join(dir, "f_test.wsk"))
	if err != nil {
		out.WriteString(err.Error())
	}
	return out.String(), err == nil
}

// lineOf answers the line of out that says what became of the property.
func lineOf(out, property string) string {
	m := regexp.MustCompile(`(?m)^(proved|counterexample|unknown|skipped): property ` + property + `\b.*$`)
	return m.FindString(out)
}

const clampSource = `fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
  ensures result >= lo && result <= hi
  ensures (x >= lo && x <= hi && result == x) || (x < lo && result == lo) || (x > hi && result == hi)
{
  if x < lo {
    lo
  } else if x > hi {
    hi
  } else {
    x
  }
}

fn double(x Int) Int {
  if x > -1000 && x < 1000 {
    x * 2
  } else {
    x
  }
}

fn half(x Int) Int
  requires x >= 0
{
  x / 2
}

fn positive(x Int) Int
  ensures result > 0
{
  1
}
`

// A law that relates a function to itself, under a precondition written as an
// if, is proved through the callee's contract, and a callee with none is
// expanded. `whisker test` agrees.
func TestVerifyProvesAProperty(t *testing.T) {
	t.Parallel()
	test := `fn propClampIsIdempotent(x Int, lo Int, hi Int) {
  if lo <= hi {
    assertEq(clamp(clamp(x, lo, hi), lo, hi), clamp(x, lo, hi))
  }
}

fn propDoubleGrows(x Int) {
  if x >= 0 && x < 1000 {
    y := double(x)
    assert(y >= x, "it grows")
    assertNot(y < x)
    assertEq(y, x + x, "twice")
  }
}

fn propSign(x Int) {
  match x {
    0 => assert(x == 0)
    1..100 => {
      assert(x > 0)
    }
    _ if x > 100 => assert(x > 100)
    _ => assert(x < 0 || x > 100)
  }
}

fn propPiped(x Int) {
  seed(3)
  (x == x) |> assert
  clamp(x, 0, 10) |> assertEq(clamp(clamp(x, 0, 10), 0, 10))
}
`
	out, code := verifyPair(t, clampSource, test, "-strict")
	for _, name := range []string{"propClampIsIdempotent", "propDoubleGrows", "propSign", "propPiped"} {
		if got := lineOf(out, name); got != "proved: property "+name {
			t.Errorf("%s: %q", name, got)
		}
	}
	if code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
	if said, ok := testRun(t, clampSource, test); !ok {
		t.Errorf("whisker test fails what verify proved:\n%s", said)
	}
}

// An input that breaks a property is reported once a run of it has failed.
func TestVerifyDisprovesAProperty(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	test := `fn propNeverSeven(x Int) {
  assert(x != 7, "seven")
}

fn propSame(a Int, b Int) {
  assertEq(a, b)
}
`
	out, code := verifyPair(t, clampSource, test)
	for _, want := range []string{
		"counterexample: property propNeverSeven (x = 7)\n  breaks: assert(x != 7, \"seven\")\n  confirmed by a run: seven\n",
		"counterexample: property propSame (",
		"  breaks: assertEq(a, b)\n  confirmed by a run: expected ",
	} {
		if !strings.Contains(withoutAt(out), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("code %d", code)
	}
}

// What stops a run before an assertion, or in it, is asked of a property too.
func TestVerifyAsksAPropertyForItsDefects(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	test := `fn propDivides(x Int) {
  assert(10 / x == 10 / x)
}

fn propIndexes(xs List[Int]) {
  assert(xs[0] == xs[0])
}

fn propOverflows(x Int) {
  y := x + 1
  assert(y == y)
}

fn propCalls(x Int) {
  assert(half(x) <= half(x))
}

fn propMessage(x Int) {
  assert(true, toString([10 / x]))
}

fn propMessageDivides(x Int) {
  if 10 / x > 100 {
    assert(true)
  }
  assert(true)
}
`
	out, code := verifyPair(t, clampSource, test, "-strict")
	for name, breaks := range map[string]string{
		"propDivides":        "the divisor in 10 / x is not zero",
		"propIndexes":        "xs[0] is in range",
		"propOverflows":      "x + 1 does not overflow",
		"propCalls":          "the call half(x) satisfies requires x >= 0 of half",
		"propMessageDivides": "the divisor in 10 / x is not zero",
	} {
		if !strings.Contains(out, "counterexample: property "+name+" (") || !strings.Contains(out, "  breaks: "+breaks+"\n") {
			t.Errorf("%s: missing %q in\n%s", name, breaks, out)
		}
	}
	if got := lineOf(out, "propMessage"); !strings.HasPrefix(got, "skipped: ") {
		t.Errorf("propMessage: %q", got)
	}
	if code != 1 {
		t.Errorf("code %d", code)
	}
}

// What an assertion lets the rest assume holds only on its own path, and one
// false assertion leaves the property unproved whatever follows it.
func TestVerifyAssumesAnAssertionOnlyOnItsPath(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	test := `fn propBranch(x Int) {
  if x > 0 {
    assert(x > 0)
  }
  assert(x > 0)
}

fn propArm(x Int) {
  match x {
    0 => assert(x == 0)
    _ => assert(x != 0)
  }
  assert(x == 0)
}

fn propAfterFalse(x Int) {
  assert(false)
  assert(x == x)
}

fn propAfterPrintedAlike(x Int) {
  assertEq(["a, b"], ["a", "b"])
  assert(x != x)
}

fn propPrintedAlike(a String) {
  assertEq([a + ", b"], [a, "b"])
}
`
	out, code := verifyPair(t, clampSource, test)
	for _, name := range []string{"propBranch", "propArm", "propAfterFalse", "propAfterPrintedAlike"} {
		if got := lineOf(out, name); !strings.HasPrefix(got, "counterexample: ") && !strings.HasPrefix(got, "unknown: ") {
			t.Errorf("%s: %q", name, got)
		}
	}
	// Two lists that differ print alike, so the run passes what the solver
	// found: it is not reported.
	if got := lineOf(out, "propPrintedAlike"); !strings.HasPrefix(got, "unknown: ") || !strings.Contains(got, "holds when") {
		t.Errorf("propPrintedAlike: %q", got)
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// assertEq compares what two values print: NaN is NaN, and -0.0 is not 0.0.
func TestVerifyComparesAsAssertEqDoes(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	holds := `fn propSelf(x Float) {
  assertEq(x, x)
  assertEq((x, 1), (x, 1))
  assertEq(x * 1.0, x)
}

fn propDict(d Dict[Int], k String) {
  assertEq(d, d)
}

fn propText(s String, r Rune, b Bool, u UInt) {
  assertEq((s, r, b, u), (s, r, b, u))
}

fn propUnsigned(u UInt) {
  if u > 0u {
    assertEq(u - 1u + 1u, u)
  }
}
`
	out, code := verifyPair(t, clampSource, holds, "-strict")
	for _, name := range []string{"propSelf", "propDict", "propText", "propUnsigned"} {
		if got := lineOf(out, name); got != "proved: property "+name {
			t.Errorf("%s: %q", name, got)
		}
	}
	if code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
	if said, ok := testRun(t, clampSource, holds); !ok {
		t.Errorf("whisker test fails what verify proved:\n%s", said)
	}

	breaks := `fn propZeroSign(x Float) {
  if x == 0.0 {
    assertEq(x, 0.0)
  }
}

fn propAddZero(x Float) {
  assertEq(x + 0.0, x)
}

fn propReflexive(x Float) {
  assert(x == x)
}

fn propNegativeZeroLiteral(x Float) {
  assertEq(x, -0.0)
}

fn propMixed(x Int) {
  assertEq(x, 1u)
}

fn propBigUnsigned(x Int) {
  if x == -1 {
    assertEq(x, 18446744073709551615u)
  }
}

fn propRuneAndInt(r Rune) {
  if r == 'a' {
    assertEq(r, 97)
  }
}

fn propWraps(u UInt) {
  if u == 18446744073709551615u {
    assertEq(u, -1)
  }
}

fn propStringAndInt(x Int) {
  assertEq(x, "1")
}

fn propFunctions(x Int) {
  assertEq(double, double)
}
`
	out, _ = verifyPair(t, clampSource, breaks)
	for _, name := range []string{"propZeroSign", "propAddZero", "propReflexive"} {
		if got := lineOf(out, name); !strings.HasPrefix(got, "counterexample: ") && !strings.HasPrefix(got, "unknown: ") {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, name := range []string{"propNegativeZeroLiteral", "propMixed", "propBigUnsigned", "propRuneAndInt", "propWraps", "propStringAndInt", "propFunctions"} {
		if got := lineOf(out, name); !strings.HasPrefix(got, "skipped: ") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A property is not proved by an assertion no input reaches, or by none.
func TestVerifyDoesNotProveWhatAssertsNothing(t *testing.T) {
	t.Parallel()
	test := `fn propNone(x Int) {
  y := x
}

fn propDead(x Int) {
  if x > 0 && x < 0 {
    assert(false)
  }
}

fn propOneLive(x Int) {
  if x > 0 && x < 0 {
    assert(false)
  }
  if x > 0 {
    assert(x >= 1)
  }
}

fn propSeedOnly(x Int) {
  seed(1)
}
`
	out, code := verifyPair(t, clampSource, test, "-strict")
	for name, want := range map[string]string{
		"propNone":     "unknown: property propNone (it makes no assertion, so there is nothing to prove of it)",
		"propSeedOnly": "unknown: property propSeedOnly (it makes no assertion, so there is nothing to prove of it)",
		"propDead":     "unknown: property propDead (no input reaches an assertion of it, so there is nothing to prove of it)",
		"propOneLive":  "proved: property propOneLive",
	} {
		if got := lineOf(out, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// What a property does that is not read skips it, with the reason, and -strict
// refuses it.
func TestVerifySkipsAPropertyItCannotRead(t *testing.T) {
	t.Parallel()
	source := clampSource + `
effect fn shout(x Int) Int {
  print(x)
  x
}

`
	test := `fn propLambda(xs List[Int]) {
  ys := map(xs, fn(x Int) {
    assert(x > 0)
    x
  })
  assert(true)
}

fn propEffect(x Int) {
  assert(shout(x) == x)
}


fn propPrint(x Int) {
  print(x)
  assert(true)
}

fn propViolates(x Int) {
  assertViolates(fn() { half(x) })
}

fn propNested(x Int) {
  y := assert(x > 0)
}

fn propOther(x Int) {
  propPrint(x)
  assert(true)
}

fn propFunction(f fn(Int) Int) {
  assert(f(1) == f(1))
}

fn propContract(x Int)
  requires x > 0
{
  assert(x > 0)
}
`
	out, code := verifyPair(t, source, test, "-strict")
	for name, why := range map[string]string{
		"propLambda":   "asserts inside a function literal",
		"propEffect":   "side effects",
		"propPrint":    "print",
		"propViolates": "assertViolates",
		"propNested":   "assert",
		"propOther":    "propPrint",
		"propFunction": "function",
		"propContract": "contract",
	} {
		if got := lineOf(out, name); !strings.HasPrefix(got, "skipped: ") || !strings.Contains(got, why) {
			t.Errorf("%s: want a skip saying %q, got %q", name, why, got)
		}
	}
	if code != 1 || !strings.Contains(out, "-strict refuses the skipped properties") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A proof that rests on a contract that is not proved says so, and a helper of
// the test file is read, with its contract.
func TestVerifyAPropertyRestsOnWhatIsProved(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	source := `fn wrong(x Int) Int
  ensures result > 0
{
  x
}
`
	test := `fn small(x Int) Int
  ensures result == 1
{
  1
}

fn same(x Int) Int {
  x
}

fn propWrong(x Int) {
  assert(wrong(x) > 0)
}

fn propHelpers(x Int) {
  assertEq(small(x), 1)
  assertEq(same(x), x)
}

fn propList(xs List[Int]) {
  assert(len(xs) >= 0)
}
`
	out, code := verifyPair(t, source, test)
	for name, want := range map[string]string{
		"propHelpers": "proved: property propHelpers",
		"propList":    "proved: property propList",
	} {
		if got := lineOf(out, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	// The run finds what the solver could not rest on the contract for.
	if got := lineOf(out, "propWrong"); strings.HasPrefix(got, "proved: ") {
		t.Errorf("propWrong: %q", got)
	}
	if !strings.Contains(out, "counterexample: wrong (") || code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A name the test file declares is the source's too when the two are run
// together, so what was proved of the source alone does not stand for it.
func TestVerifyProvesTheSourceAgainWithItsTestFile(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const source = "fn one(x Int) Int\n  ensures result == 1\n{\n  len([x])\n}\n"
	const test = "fn len(xs List[Int]) Int {\n  0\n}\n\nfn propOne(x Int) {\n  assertEq(one(x), 1)\n}\n"
	out, code := verifyPair(t, source, test)
	if !strings.Contains(out, "proved: one\n") {
		t.Errorf("the source alone:\n%s", out)
	}
	if got := lineOf(out, "propOne"); strings.HasPrefix(got, "proved: ") || code != 1 {
		t.Errorf("code %d, propOne: %q", code, got)
	}
	if said, passed := testRun(t, source, test); passed {
		t.Errorf("whisker test passed:\n%s", said)
	}
}

// Which files are read: the test file with its source when it is among the
// files, and a file named alone as it is.
func TestVerifyReadsATestFileWithItsSource(t *testing.T) {
	t.Parallel()
	needZ3(t)
	source := `fn one() Int
  ensures result == 1
{
  1
}

fn propInSource(x Int) {
  assert(x == x)
}
`
	test := `fn propInTest(x Int) {
  assertEq(one(), 1)
}
`
	other := `fn propInTest(x Int) {
  assert(x == x)
}
`
	dir := writeFiles(t, map[string]string{"f.wsk": source, "f_test.wsk": test, "g_test.wsk": other})
	f, ft := filepath.Join(dir, "f.wsk"), filepath.Join(dir, "f_test.wsk")
	for name, tc := range map[string]struct {
		args []string
		want map[string]int
	}{
		"the source alone": {[]string{f}, map[string]int{
			"proved: one\n": 1, "proved: property propInSource\n": 1, "propInTest": 0}},
		"the test file alone": {[]string{ft}, map[string]int{
			"proved: one\n": 0, "proved: property propInSource\n": 1, "proved: property propInTest\n": 1}},
		"both, the test file first": {[]string{ft, f}, map[string]int{
			"proved: one\n": 1, "proved: property propInSource\n": 1, "proved: property propInTest\n": 1}},
		"both, the test file written another way": {[]string{dir + "/./f_test.wsk", f}, map[string]int{
			"proved: one\n": 1, "proved: property propInSource\n": 1, "proved: property propInTest\n": 1}},
		"the directory": {[]string{dir + "/..."}, map[string]int{
			"proved: one\n": 1, "proved: property propInSource\n": 1, "proved: property propInTest\n": 2}},
	} {
		out, code := verifyPaths(t, tc.args...)
		for want, n := range tc.want {
			if got := strings.Count(out, want); got != n {
				t.Errorf("%s: %q said %d times, want %d:\n%s", name, want, got, n, out)
			}
		}
		if code != 0 {
			t.Errorf("%s: code %d:\n%s", name, code, out)
		}
	}
}

// A test file that declares a function of the source again does not check, as
// `whisker test` refuses it, and the source is still verified.
func TestVerifyRefusesATestFileThatDeclaresAFunctionAgain(t *testing.T) {
	t.Parallel()
	out, code := verifyPair(t, "fn one() Int\n  ensures result == 1\n{\n  1\n}\n",
		"fn one() Int {\n  2\n}\n\nfn propOne(x Int) {\n  assertEq(one(), 2)\n}\n")
	if code != 1 || !strings.Contains(out, "proved: one\n") || !strings.Contains(out, "already declared") || strings.Contains(out, "propOne (") {
		t.Errorf("code %d:\n%s", code, out)
	}
	if lineOf(out, "propOne") != "" {
		t.Errorf("a property of a file that does not check:\n%s", out)
	}
}

// What hides an assertion or a failure from a reading of the property does not
// make it proved.
func TestVerifyIsNotFooledByAHiddenAssertion(t *testing.T) {
	t.Parallel()
	source := clampSource + `
effect fn helper(x Int) Int {
  assert(x > 0)
  x
}

fn total(xs List[Int]) Int {
  match xs {
    [] => 0
    [x, ..rest] => x % 2 + total(rest) % 2
  }
}

fn opaque(x Int) Int
  ensures result >= 0
{
  len(sort([x, 0, 1])) - 3
}
`
	test := `fn propValue(bs List[Bool]) {
  _ := map(bs, assert)
  assert(true)
}

fn propBound(x Int) {
  f := assert
  f(x > 0)
  assert(true)
}

fn propHelper(x Int) {
  _ := helper(x)
  assert(true)
}


fn propMapped(xs List[Int]) {
  _ := map(xs, propDiscarded)
  assert(true)
}

fn propNamed(x Int) {
  f := propHelper
  f(x)
  assert(true)
}

fn propDiscarded(x Int) {
  _ := 10 / x
  assert(true)
}

fn propDiscardedCall(x Int) {
  _ := half(x)
  assert(true)
}

fn propUnused(x Int) {
  y := 10 / x
  assert(true)
}

fn propRecursive(xs List[Int]) {
  assert(total(xs) < 2)
}

fn propOpaque(x Int) {
  assert(opaque(x) >= 0)
}

fn propNaNs(xs List[Float]) {
  assert(xs == xs)
}
`
	out, code := verifyPair(t, source, test)
	for _, name := range []string{"propValue", "propBound", "propHelper", "propMapped", "propNamed", "propDiscarded", "propDiscardedCall", "propUnused", "propRecursive", "propOpaque", "propNaNs"} {
		if got := lineOf(out, name); got == "" || strings.HasPrefix(got, "proved: ") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
	t.Log(out)
}

// A failure inside what a property calls, or inside a function literal it
// passes on, is not proved away.
func TestVerifyAsksWhatAPropertyCallsForItsDefects(t *testing.T) {
	t.Parallel()
	source := `zero := 0

fn inv(x Int) Int {
  10 / x
}

fn outer(x Int) Int {
  inv(x) - inv(x)
}

fn need(x Int) Int
  requires x > 0
{
  x
}

fn through(x Int) Int {
  need(x)
}

fn first[T](xs List[T]) T {
  xs[0]
}
`
	test := `fn propCallee(x Int) {
  assert(inv(x) == inv(x))
}

fn propDeeper(x Int) {
  assert(outer(x) == 0)
}

fn propThrough(x Int) {
  assert(through(x) == through(x))
}

fn propGeneric(xs List[Int]) {
  assert(first(xs) == first(xs))
}

fn propLambda(xs List[Int]) {
  ys := map(xs, fn(x Int) { 10 / x })
  assert(len(ys) == len(xs))
}

fn propConstant(x Int) {
  assert(x / zero == x / zero)
}

fn propUnreached(x Int) {
  _ := inv(x)
  assert(true)
}
`
	out, code := verifyPair(t, source, test)
	for _, name := range []string{"propCallee", "propDeeper", "propThrough", "propGeneric", "propLambda", "propConstant", "propUnreached"} {
		if got := lineOf(out, name); got == "" || strings.HasPrefix(got, "proved: ") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
	t.Log(out)
}

// check fails on a property that is not proved.
func TestCheckRefusesAPropertyNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, tc := range map[string]struct {
		body string
		code int
	}{
		"proved":  {"assert(x == x)", 0},
		"unknown": {"y := x", 1},
		"skipped": {"print(x)", 1},
		"broken":  {"assert(x > 0)", 1},
	} {
		dir := writeFiles(t, map[string]string{"f.wsk": "fn id(x Int) Int {\n  x\n}\n", "f_test.wsk": "fn propOne(x Int) {\n  " + tc.body + "\n}\n"})
		var out, errOut bytes.Buffer
		code := runCheck(envOf(t), []string{"-no-try", dir + "/..."}, &out, &errOut)
		if code != tc.code {
			t.Errorf("%s: code %d, want %d:\n%s%s", name, code, tc.code, &out, &errOut)
		}
	}
}

// A property the solver does not decide, since it relies on what a callee
// promises, is run on generated inputs, and one that fails there is a
// counterexample, as `whisker test` says it is. -no-try runs nothing, and a
// property no input breaks stays unknown.
func TestVerifyTriesAnUnknownProperty(t *testing.T) {
	t.Parallel()
	source := `fn dbl(n Int) Int
  requires n >= 0 && n < 100
  ensures result >= n
{ n * 2 }
`
	broken := "fn propSame(n Int) { if n >= 0 && n < 100 { assertEq(dbl(n), n) } }\n"
	out, code := verifyPair(t, source, broken)
	if got := lineOf(out, "propSame"); code != 1 || !strings.HasPrefix(got, "counterexample: property propSame (n = ") ||
		!strings.Contains(out, "found by a run on generated inputs, seed 1") {
		t.Errorf("status %d:\n%s", code, out)
	}
	out, code = verifyPair(t, source, broken, "-no-try")
	if got := lineOf(out, "propSame"); code != 1 || !strings.HasPrefix(got, "unknown: property propSame (") {
		t.Errorf("-no-try: status %d:\n%s", code, out)
	}
	out, code = verifyPair(t, source, "fn propFive(n Int) { assert(dbl(5) == 10, \"ten\") }\n")
	if got := lineOf(out, "propFive"); code != 1 || !strings.HasPrefix(got, "unknown: property propFive (") ||
		!strings.Contains(out, "tried: 100 generated inputs did not break it, seed 1") {
		t.Errorf("status %d:\n%s", code, out)
	}
}

// A callee that breaks its ensures fails a property under `whisker test`, so
// the run that tries an unknown property takes nothing on trust.
func TestATriedPropertyTrustsNoCallee(t *testing.T) {
	t.Parallel()
	out, code := verifyPair(t, `fn half(n Int) Int
  ensures result * 2 == n
{ n / 2 }
`, "fn propY(n Int) {\n  h := half(n)\n  assert(h == h)\n}\n")
	if got := lineOf(out, "propY"); code != 1 || !strings.HasPrefix(got, "counterexample: property propY (n = ") {
		t.Errorf("status %d:\n%s", code, out)
	}
}

// Where the solver has no input to name, as of a function with no parameters,
// the reason says it found a violation.
func TestVerifyNamesNoInputOfAFunctionWithNone(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := writeFiles(t, map[string]string{"f.wsk": `fn g() Int
  ensures result >= 0
{ 0 }

fn f() Int
  ensures result == 0
{ g() }
`})
	out, code := verifyPaths(t, dir)
	if code != 1 || !strings.Contains(out, "unknown: f (the solver found a violation, but it relies on the contract of g ") {
		t.Errorf("status %d:\n%s", code, out)
	}
}

// Two files can declare the same names, so where more than one file is
// reported on, the lines of each follow one that names it.
func TestVerifyNamesTheFileOfEachResult(t *testing.T) {
	t.Parallel()
	needZ3(t)
	util := "fn zero() Int\n  ensures result == 0\n{ 0 }\n"
	dir := inFiles(t, map[string]string{
		"main.wsk": "import \"x/util\"\nimport other \"y/util\"\n", "x/util.wsk": util, "y/util.wsk": util,
	})
	out, code := verifyFiles(t, dir, "main.wsk")
	if want := "in x/util.wsk:\nproved: zero\nin y/util.wsk:\nproved: zero\n"; out != want || code != 0 {
		t.Errorf("status %d, said\n%s\nwant\n%s", code, out, want)
	}
	out, code = verifyFiles(t, dir, "x/util.wsk")
	if want := "proved: zero\n"; out != want || code != 0 {
		t.Errorf("one file: status %d, said\n%s\nwant\n%s", code, out, want)
	}
}

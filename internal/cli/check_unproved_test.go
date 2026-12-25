package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The contract of an effect fn is not proved: check passes, but says so where
// it is named and in the last line, and does not say that all is well.
func TestCheckSaysWhichContractsAreNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	show := "effect fn show(x Int) Int\n  ensures result > 1000\n{\n  print(x)\n  x\n}\n"
	const line = "not proved: show (an effect fn: its contract is checked only when it runs)\n"
	for _, c := range []struct{ name, src, want string }{
		{"one", show, line + "All checks passed, but 1 contract is not proved: it is checked only when it runs (named above)\n"},
		{"two", show + strings.Replace(show, "show", "tell", 1),
			"All checks passed, but 2 contracts are not proved: they are checked only when they run (named above)\n"},
		{"beside a proved one", absWhisker + show, "proved: abs\n" + line},
		{"a type an effect fn makes", "type R struct { lo Int }\n  requires lo > 0\n\neffect fn mk(n Int) R { R(n) }\n",
			"All checks passed, but 1 contract is not proved: it is checked only when it runs (named above)\n"},
		{"none", absWhisker + "effect fn hi() { print(1) }\n", "proved: abs\nAll checks passed\n"},
	} {
		dir := t.TempDir()
		writeGuardFile(t, dir, "f.wsk", c.src)
		out, errs, code := checkIn(t, filepath.Join(dir, "f.wsk"))
		if code != 0 || !strings.Contains(out, c.want) || errs != "" {
			t.Errorf("%s: code %d, want %q\nstdout:\n%s\nstderr:\n%s", c.name, code, c.want, out, errs)
		}
	}
}

// Those of a test file are named once, with it, and not again for its source.
func TestCheckNamesTheUnprovedContractsOfATestFileOnce(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "a.wsk", "effect fn show(x Int) Int\n  ensures result > 0\n{ x }\n")
	writeGuardFile(t, dir, "a_test.wsk", "effect fn help(x Int) Int\n  ensures result > 0\n{ x }\n\nfn propOne(n Int) { assert(n == n) }\n")
	out, errs, code := checkIn(t, filepath.Join(dir, "a.wsk"), filepath.Join(dir, "a_test.wsk"))
	if code != 0 || strings.Count(out, "not proved: show") != 1 || strings.Count(out, "not proved: help") != 1 || !strings.Contains(out, "but 2 contracts") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// What an effect fn of a test file makes of a type of its source is not proved
// either: it is named, and counted once for both files.
func TestCheckCountsATypeATestFileMakesWhenItRuns(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const typ = "type R struct { lo Int }\n  requires lo > 0\n"
	const mk = "effect fn mk(n Int) R { R(n) }\n"
	for _, c := range []struct{ name, source, tests, want, not string }{
		{"only the test file", typ, mk, "not proved: type R (made in mk, an effect fn of the test file", ""},
		{"both", typ + mk, strings.Replace(mk, "mk", "mk2", 1), "but 1 contract is not proved", "but 2"},
		{"a test", typ, "r := test(\"r\", fn() { assertEq(R(1).lo, 1) })\n", "All checks passed\n", "not proved"},
	} {
		dir := t.TempDir()
		writeGuardFile(t, dir, "a.wsk", c.source)
		writeGuardFile(t, dir, "a_test.wsk", c.tests)
		out, errs, code := checkIn(t, dir+"/...")
		if code != 0 || !strings.Contains(out, c.want) || c.not != "" && strings.Contains(out, c.not) {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", c.name, code, out, errs)
		}
	}
}

// A contract of a function declared inside another is not translated, so
// check refuses it as any contract that is skipped, wherever it is declared.
func TestCheckRefusesAContractInsideAFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const inner = "  fn inner(y Int) Int\n    ensures result > 1000\n  { y }\n"
	for name, src := range map[string]string{
		"in a pure function":    "fn outer(x Int) Int {\n" + inner + "  inner(x)\n}\n",
		"in an effect fn":       "effect fn outer(x Int) Int {\n" + inner + "  inner(x)\n}\n",
		"in a branch of a body": "fn outer(x Int) Int {\n  if x > 0 {\n" + inner + "    inner(x)\n  } else { 1 }\n}\n",
	} {
		dir := t.TempDir()
		writeGuardFile(t, dir, "f.wsk", src)
		out, errs, code := checkIn(t, filepath.Join(dir, "f.wsk"))
		if code != 1 || !strings.Contains(out, "skipped: outer.inner (it is declared inside another function") || !strings.Contains(errs, "-strict refuses the skipped functions") {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", name, code, out, errs)
		}
	}
}

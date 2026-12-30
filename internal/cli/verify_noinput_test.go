package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

const contradictory = "fn contradictory(x Int) Int\n  requires x > 10\n  requires x < 5\n  ensures result == 999\n{ x }\n"

const contradictoryLine = "unknown: contradictory (no input meets requires x > 10 and requires x < 5, so there is nothing to prove of it)\n"

// noInputFile writes src to a file of its own.
func noInputFile(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "a.wsk", src)
	return filepath.Join(dir, "a.wsk")
}

func TestCheckFailsWhereNoInputMeetsTheRequires(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, errs, code := checkIn(t, noInputFile(t, contradictory))
	// Nothing is tried: there is no input to try.
	if code != 1 || !strings.Contains(out, contradictoryLine) || strings.Contains(out, "tried") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestVerifyWhereThereIsNoInput(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const empty = "type Empty struct { a Int }\n  requires a > 0\n  requires \"EMPTY-2\": a < 0\n"
	const emptyLine = "unknown: type Empty (no value meets requires a > 0 and EMPTY-2 (requires a < 0), so there is nothing to prove of it)\n"
	for name, tc := range map[string]struct {
		src  string
		code int
		want []string
	}{
		"a call of the function is an obligation that fails": {
			src:  contradictory + "fn caller(x Int) Int\n  ensures result == x\n{ contradictory(x) }\n",
			code: 1,
			want: []string{contradictoryLine, "counterexample: caller (x = ", "breaks: the call contradictory(x) satisfies requires x > 10 of contradictory\n"},
		},
		"a call that no run makes rests on what is not proved": {
			src:  contradictory + "fn dead(x Int) Int\n  ensures result == x\n{\n  if x != x { contradictory(x) } else { x }\n}\n",
			code: 1,
			want: []string{"unknown: dead (it relies on the contract of contradictory, which is not proved)\n"},
		},
		"a requires that rests on a broken contract": {
			src:  "fn bad(x Int) Int\n  ensures result > x\n{ x }\nfn f(x Int) Int\n  requires bad(x) < x\n  ensures result == 999\n{ 1 }\n",
			code: 1,
			want: []string{"counterexample: bad (", "unknown: f (it relies on the contract of bad, which is not proved)\n"},
		},
		// A skipped callee says nothing, so that there is no input stands.
		"a skipped callee": {
			src: "fn odd(n Int) Int { len(keys({\"a\": n})) }\n" +
				"fn f(n Int) Int\n  requires n > n\n  requires odd(n) > 0\n  ensures result == 999\n{ n }\n",
			code: 1,
			want: []string{"unknown: f (no input meets requires n > n, so there is nothing to prove of it)\n"},
		},
		"a type that calls one": {
			src: "fn odd(n Int) Int { len(keys({\"a\": n})) }\n" +
				"type T struct { a Int }\n  requires a > a\n  requires odd(a) > 0\n",
			code: 1,
			want: []string{"unknown: type T (no value meets requires a > a, so there is nothing to prove of it)\n"},
		},
		"a group": {
			src: "fn isEven(n Int) Bool\n  requires n > 10 && n < 5\n{\n  if n == 0 { true } else { isOdd(n - 1) }\n}\n" +
				"fn isOdd(n Int) Bool\n  requires n >= 0 && n < 100\n{\n  if n == 0 { false } else { isEven(n - 1) }\n}\n",
			code: 1,
			want: []string{"unknown: isEven (no input meets requires n > 10 && n < 5, so there is nothing to prove of it)\n", "counterexample: isOdd (n = 1)\n"},
		},
		"a group, on a broken contract": {
			src: "fn bad(x Int) Int\n  ensures result > x\n{ x }\n" +
				"fn isEven(n Int) Bool\n  requires n >= 0 && n < 100\n  requires bad(n) < n\n{\n  if n == 0 { true } else { isOdd(n - 1) }\n}\n" +
				"fn isOdd(n Int) Bool\n  requires n >= 0 && n < 100\n{\n  if n == 0 { false } else { isEven(n - 1) }\n}\n",
			code: 1,
			want: []string{"counterexample: bad (", "unknown: isEven (it relies on the contract of bad, which is not proved)\n"},
		},
		"a type no value of which can be made": {
			src:  empty,
			code: 1,
			want: []string{emptyLine},
		},
		"and a function that takes one": {
			src:  empty + "fn f(e Empty) Int\n  ensures result == 999\n{ e.a }\n",
			code: 1,
			want: []string{"unknown: f (no input can be made, as no value meets the clauses of Empty, so there is nothing to prove of it)\n", emptyLine},
		},
		// Its clauses stop on no value, which is all that is rested on.
		"and one that takes a list of them": {
			src:  empty + "fn f(es List[Empty]) Int\n  ensures result >= 0\n{\n  match es {\n    [e, ..rest] => 1,\n    _ => 0\n  }\n}\n",
			code: 1,
			want: []string{"proved: f\n", emptyLine},
		},
		"a type that holds one": {
			src:  empty + "type Outer struct { e Empty, n Int }\n  requires n > 0\n",
			code: 1,
			want: []string{"unknown: type Outer (no value can be made, as no value meets the clauses of Empty, so there is nothing to prove of it)\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, errs, code := verifyIn(t, "-strict", noInputFile(t, tc.src))
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q", want)
				}
			}
			if code != tc.code || t.Failed() {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// A requires that reads Go, and a lemma of a Go function that calls itself.
func TestVerifyWhereThereIsNoInputForGo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn over(n Int) Int\n  requires lib.max(n, 0) < n\n  ensures result == 999\n{ 1 }\n\n"+
		"fn depth(n Int) Int\n  requires n >= 0\n  requires n < 0\n  ensures result == 999\n{\n  lib.depth(n)\n}\n\n"+
		"fn deep(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  lib.depth(n)\n}\n\n"+
		"print(deep(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", "package lib\n\n"+
		"func Max(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n\n"+
		"func Depth(i int) int {\n\tif i <= 0 {\n\t\treturn 0\n\t}\n\treturn Depth(i - 1)\n}\n")
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		"unknown: over (no input meets requires lib.max(n, 0) < n, so there is nothing to prove of it)\n  reads Go: lib.Max",
		"unknown: depth (no input meets requires n >= 0 and requires n < 0, so there is nothing to prove of it)\n",
		"proved: deep\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// That no input meets the requires is decided, over what is newly read too, so
// it is not skipped and the run fails.
func TestNoInputOfANewFormIsNotSkipped(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn vac(n Int) Int
  requires n >= 5 && n < 3
  ensures result == n + 1
{ lib.newly(n) }

fn text(n Int) String
  requires n > 5 && n < 3
  ensures result == "x"
{ toString(n) }
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc bump(p *int) { *p = *p + 1 }\n\nfunc Newly(n int) int {\n\tbump(&n)\n\treturn n\n}\n")
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		"unknown: vac (no input meets requires n >= 5 && n < 3, so there is nothing to prove of it)\n",
		"unknown: text (no input meets requires n > 5 && n < 3, so there is nothing to prove of it)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

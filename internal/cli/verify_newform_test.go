package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A contract over Go that was not read before, not decided and not tried, is
// skipped as it was, and so is a function that calls its function: neither
// starts to fail.
func TestAContractOverNewlyReadGoThatIsNotDecidedIsSkipped(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn count(n Int) Int
  requires n >= 0
  ensures result == n
{ lib.count(n) }

fn pick(up Bool, s String) String
  ensures len(result) == len(s)
{ lib.pick(up, s) }

fn twice(n Int) Int
  requires n >= 0 && n < 100
  ensures result == n * 2
{ count(n) * 2 }

fn even(n Int) Int
  requires n >= 0
  ensures result == 0
{ if n <= 0 { lib.count(0) } else { odd(n - 1) } }

fn odd(n Int) Int
  requires n >= 0
  ensures result == 0
{ if n <= 0 { 0 } else { even(n - 1) } }
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

import "strings"

func bump(p *int) { *p = *p + 1 }

func Count(n int) int {
	t := 0
	for i := n; i > 0; i-- {
		bump(&t)
	}
	return t
}

func Pick(up bool, s string) string {
	f := strings.ToLower
	if up {
		f = strings.ToUpper
	}
	r := f(s)
	return r
}
`)
	out, errs, code := verifyIn(t, "-no-try", "-steps", "200000", path)
	for _, name := range []string{"count", "pick", "twice", "even", "odd"} {
		if !strings.Contains(out, "skipped: "+name+" (") {
			t.Errorf("%s is not skipped", name)
		}
	}
	if code != 0 {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A model of Go that was read before is compared with the bounds on the
// lengths of its strings, without which the solver does not evaluate this one.
func TestALoopReadBeforeIsStillComparedWithGo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn grow(s String) String
  requires len(s) < 5
  ensures len(result) == 12 + len(s)
{ lib.grow(s) }
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Grow(s string) string {\n\tfor i := 0; i < 12; i++ {\n\t\ts = s + s[:0] + \"x\"\n\t}\n\treturn s\n}\n")
	out, errs, code := verifyIn(t, "-no-try", path)
	if code != 0 || !strings.Contains(out, "proved: grow\n") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A contract that writes through a pointer and calls a function that doubles a
// text is skipped, though the function with the loop was read before: z3 does
// not end on the loop in a time its steps bound.
func TestANewFormOverALoopThatDoublesIsSkipped(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn via(s String, n Int) String
  requires n >= 0 && n < 10
  ensures len(result) >= len(s)
{ lib.via(s, n) }
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

func bump(p *int) { *p = *p + 1 }

func Dbl(s string, n int) string {
	if n < 0 || n > 16 {
		return s
	}
	for i := 0; i < n; i++ {
		s = s + s
	}
	return s
}

func Via(s string, n int) string {
	bump(&n)
	return Dbl(s, n)
}
`)
	out, errs, code := verifyIn(t, "-no-try", path)
	if code != 0 || !strings.Contains(out, "skipped: via (") || !strings.Contains(out, "more than one copy of itself") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

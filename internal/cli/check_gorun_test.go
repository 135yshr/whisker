package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// runGo holds functions the reader does not read and that have no effects, and
// one that is read.
const runGo = `package lib

import "strconv"

type Version struct {
	Major, Minor int
	Tag          string
}

// Less is wrong for the one tag "rc-legacy".
func (v Version) Less(o Version) bool {
	for _, d := range []int{v.Major - o.Major, v.Minor - o.Minor} {
		if d != 0 {
			return d < 0
		}
	}
	return v.Tag == "rc-legacy" || v.Tag < o.Tag
}

func Sum(n int) int {
	total := 0
	for i := n; i > 0; i-- {
		total += i
	}
	return total
}

func Show(n int) string { return strconv.Itoa(n) }

// Fee is wrong at 7919 alone.
func Fee(n int) int {
	switch {
	case n == 7919:
		return -1
	}
	return n % 10 * len(strconv.Itoa(n)) / len(strconv.Itoa(n))
}

func Double(n int) int { return n * 2 }

func One() int { return Sum(1) }
`

func runGoApp(t *testing.T, funcs string) string {
	t.Helper()
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+funcs)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", runGo)
	return path
}

const sumIsClosed = "fn total(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result == n * (n + 1) / 2\n{\n  lib.sum(n)\n}\n"

// Contracts over Go that is not read are tried: each is named as not proved
// and counted, one the solver proves is proved, and the output is the same
// every time.
func TestCheckCountsTheContractsItOnlyTried(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+
		"\nfn twice(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result == n * 2\n{\n  lib.double(n)\n}\n"+
		"\nfn one() Int\n  ensures result == 1\n{\n  lib.one()\n}\n"+
		"\neffect fn shout(n Int) Int\n  ensures result == n\n{\n  print(n)\n  n\n}\n")
	out, errs, code := checkIn(t, path)
	for _, want := range []string{
		"not proved: total (it calls lib.sum, Go that is not read: lib/lib.go:",
		"proved: twice\n",
		"not proved: one (it calls lib.one, Go that is not read: ",
		"\nAll checks passed, but 3 contracts are not proved: 2 only tried on generated inputs, and 1 checked only when run (named above)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 0 || strings.Contains(out, "\nproved: total") || strings.Contains(out, "\nproved: one") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	if again, _, _ := checkIn(t, path); again != out {
		t.Errorf("a second run said:\n%s\nthe first:\n%s", again, out)
	}
}

// A contract that Go breaks fails check, on an input written only in the Go,
// in a struct of the Go package as well.
func TestCheckBreaksAContractTheGoDoesNotKeep(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for name, tt := range map[string]struct{ src, want string }{
		"a number in the Go":       {"fn fee(n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  lib.fee(n)\n}\n", "7919"},
		"a struct":                 {"fn less(a lib.Version, b lib.Version) Bool\n  ensures !(result && b.less(a))\n{\n  a.less(b)\n}\n", "rc-legacy"},
		"a contract that is wrong": {strings.Replace(sumIsClosed, "/ 2", "/ 2 + 1", 1), "n = 0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, errs, code := checkIn(t, runGoApp(t, tt.src))
			if code != 1 || !strings.Contains(out, "counterexample: ") || !strings.Contains(out, tt.want) || strings.Contains(out, "All checks passed") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// A function that calls one whose Go is only run is not proved either, though
// the solver could prove it from the other's contract.
func TestACallerOfAContractOnlyTriedIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+"\nfn next(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result == n * (n + 1) / 2 + 1\n{\n  total(n) + 1\n}\n")
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "not proved: next (") || !strings.Contains(out, "but 2 contracts are not proved") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// What is not tried, or tried on too little, does not pass.
func TestCheckRefusesWhatItCouldNotTry(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	never := strings.Replace(sumIsClosed, "n <= 1000", "n * n == 1000003", 1)
	for name, args := range map[string][]string{
		"-no-try":         {"-no-try", runGoApp(t, sumIsClosed)},
		"no valid inputs": {runGoApp(t, never)},
		"most do not end": {runGoApp(t, strings.Replace(sumIsClosed, " && n <= 1000", " && n <= 1000000000000", 1))},
	} {
		out, errs, code := checkIn(t, args...)
		if code != 1 || strings.Contains(out, "All checks passed") {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", name, code, out, errs)
		}
	}
}

// A property over such a function is tried too, and one that prints is not run.
func TestCheckTriesAPropertyOverGoThatIsOnlyRun(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed)
	for name, tt := range map[string]struct {
		body, want string
		code       int
	}{
		"holds":  {"assert(total(n) >= n)", "not proved: property propTotal (", 0},
		"broken": {"assert(total(n) < 1000)", "counterexample: property propTotal (n = ", 1},
		"prints": {"print(total(n))", "skipped: property propTotal (", 1},
	} {
		test := strings.TrimSuffix(path, ".wsk") + "_test.wsk"
		writeGuardFile(t, filepath.Dir(path), filepath.Base(test), "fn propTotal(n Int) {\n  if n >= 0 && n <= 1000 { "+tt.body+" }\n}\n")
		out, errs, code := checkIn(t, path, test)
		if code != tt.code || !strings.Contains(out, tt.want) {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", name, code, out, errs)
		}
	}
}

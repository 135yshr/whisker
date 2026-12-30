package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// runGo holds functions the reader does not read and that have no effects, and
// one that is read.
const runGo = `package lib

import (
	"fmt"
	"strconv"
)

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
	total, i := 0, n
again:
	if i > 0 {
		total, i = total+i, i-1
		goto again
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
	return n % 10 * len(strconv.Quote("x")) / len(strconv.Quote("x"))
}

func Double(n int) int { return n * 2 }

func One() int { return Sum(1) }

type Loud struct{ N int }

func MakeLoud(n int) Loud { return Loud{N: n} }

func (l Loud) Say() int {
	fmt.Println("said", l.N)
	return l.N
}

type Box[T any] struct{ V T }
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

// A contract over Go that is read with a form a proof is often not found
// through is tried as one over Go that is not read: where neither z3 nor a run
// tells, check passes and says that it is not proved, of what rests on it too.
// One that an input breaks fails, one that is proved is proved, and one that is
// not tried fails. A loop that counts up is not such a form.
func TestCheckTriesGoThatIsHardToProve(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	const lib = "package lib\n\nvar weights = [4]int{1, 2, 3, 4}\n\n" +
		"func Down(n int) int {\n\ttotal := 0\n\tfor i := n; i > 0; i-- {\n\t\ttotal += i\n\t}\n\treturn total\n}\n\n" +
		"func Up(n int) int {\n\ttotal := 0\n\tfor i := 0; i < n; i++ {\n\t\ttotal += i\n\t}\n\treturn total\n}\n\n" +
		"// Halves is wrong at 640 alone.\nfunc Halves(n int) int {\n\tc := 0\n\tfor i := 0; i < 2; i++ {\n\t\tfor j := n; j > 0; j /= 2 {\n\t\t\tc++\n\t\t}\n\t}\n\tif n == 640 {\n\t\treturn -1\n\t}\n\treturn c\n}\n\n" +
		"func Weight(n int) int { return weights[n&3] }\n"
	const down = "fn total(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result == n * (n + 1) / 2\n{\n  lib.down(n)\n}\n"
	for name, tt := range map[string]struct {
		src  string
		args []string
		code int
		want []string
	}{
		"not decided": {src: down + "\nfn next(n Int) Int\n  requires n >= 0 && n <= 1000\n  ensures result == n * (n + 1) / 2 + 1\n{\n  total(n) + 1\n}\n", want: []string{
			"not proved: total (", "  tried: 10000 inputs did not break it", "  reads Go: lib.Down (lib/lib.go:5)\n", "not proved: next (", "but 2 contracts are not proved"}},
		"not tried":     {src: down, args: []string{"-no-try"}, code: 1, want: []string{"unknown: total ("}},
		"wrong":         {src: strings.Replace(down, "/ 2", "/ 2 + 1", 1), code: 1, want: []string{"counterexample: total ("}},
		"not supported": {src: "fn halves(n Int) Int\n  requires n <= 600\n  ensures result >= 0\n{\n  lib.halves(n)\n}\n", want: []string{"not proved: halves (", "  tried: 10000 "}},
		"not supported, and wrong at a number of the Go": {src: "fn halves(n Int) Int\n  ensures result >= 0\n{\n  lib.halves(n)\n}\n", code: 1, want: []string{"counterexample: halves (n = 640)"}},
		"proved":             {src: "fn weight(n Int) Int\n  ensures result >= 1 && result <= 4\n{\n  lib.weight(n)\n}\n", want: []string{"proved: weight\n", "\nAll checks passed\n"}},
		"a loop that counts": {src: strings.Replace(down, "lib.down", "lib.up", 1), code: 1, want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := runGoApp(t, tt.src)
			writeGuardFile(t, filepath.Dir(path), "lib/lib.go", lib)
			out, errs, code := checkIn(t, append(tt.args, path)...)
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q", want)
				}
			}
			if code != tt.code || t.Failed() {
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
		"few end":         {runGoApp(t, strings.Replace(sumIsClosed, "requires n >= 0 && n <= 1000", "requires n >= 0", 1))},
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

// A contract that passes for having been tried has been tried on many inputs,
// whatever number of cases is asked for.
// Not parallel: it sets an environment variable.
func TestCheckTriesNoFewerInputsThanItSays(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed)
	t.Setenv("WHISKER_PROP_COUNT", "1")
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "tried: 10000 ") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A local that has the name of a function over such Go is not that function.
func TestALocalNamedAsAFunctionOverGoIsNotIt(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+"\nfn odd(total Int) Int\n  requires total > 0\n  ensures result * result * result != 1000000007 * total\n{\n  total * total + 1\n}\n")
	out, errs, code := checkIn(t, path)
	if code != 1 && !strings.Contains(out, "proved: odd\n") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// verify runs no property that calls a method of a Go value with side effects,
// in itself, in a lambda or in a function it calls: without -strict nothing
// else refuses it.
func TestVerifyDoesNotRunAPropertyWithSideEffects(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+"\nfn quiet(n Int) Int {\n  lib.makeLoud(n).say()\n}\n")
	test := strings.TrimSuffix(path, ".wsk") + "_test.wsk"
	for name, body := range map[string]string{
		"itself":     "assert(lib.makeLoud(n).say() == n)",
		"a lambda":   "assert(len(map([n], fn(x Int) { lib.makeLoud(x).say() })) == 1)",
		"a function": "assert(quiet(n) == n)",
	} {
		writeGuardFile(t, filepath.Dir(path), filepath.Base(test), "fn propLoud(n Int) {\n  assert(lib.sum(1) == 1)\n  "+body+"\n}\n")
		out, errs, _ := verifyIn(t, path, test)
		_, said, ok := strings.Cut(out, "property propLoud")
		if !ok || strings.Contains(said, "tried: ") || !strings.HasPrefix(out, "skipped: property propLoud") && !strings.Contains(out, "\nskipped: property propLoud") {
			t.Errorf("%s:\nstdout:\n%s\nstderr:\n%s", name, out, errs)
		}
	}
}

// A property whose input cannot be made is not tried by itself: the others are.
func TestAPropertyThatCannotBeTriedLeavesTheOthers(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed)
	test := strings.TrimSuffix(path, ".wsk") + "_test.wsk"
	writeGuardFile(t, filepath.Dir(path), filepath.Base(test), "fn propBox(b lib.Box) {\n  assert(lib.sum(1) == 1)\n}\n"+
		"\nfn propAny(d Dict) {\n  assert(lib.sum(1) == 1)\n}\n"+
		"\nfn propLess(a lib.Version, b lib.Version) {\n  assert(!(a.less(b) && b.less(a)))\n}\n"+
		"\nfn propSum(n Int) {\n  if n >= 0 && n <= 1000 { assert(lib.sum(n) >= n) }\n}\n")
	out, errs, code := checkIn(t, path, test)
	for _, want := range []string{"not tried: property function propBox: parameter b ", "not tried: property function propAny: parameter d ",
		"counterexample: property propLess (", "not proved: property propSum ("} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || t.Failed() {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A contract with a parameter of a generic Go type is not tried by itself, and
// the clauses of a type may call Go that is only run.
func TestCheckTriesBesideAGenericGoType(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+"\nfn boxed(b lib.Box) Int\n  ensures result == 1\n{\n  lib.sum(1)\n}\n"+
		"\ntype Small struct {\n  n Int\n} requires lib.sum(1) == 1 && n >= 0\n"+
		"\nfn keep(s Small) Int\n  ensures result == 1\n{\n  lib.sum(1)\n}\n")
	out, errs, _ := checkIn(t, path)
	if !strings.Contains(out, "not proved: total (") || !strings.Contains(out, "not proved: keep (") || strings.Contains(out+errs, "undefined: ") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// What a trial builds holds when a property that is not tried is called, and
// when a Go package is named only by the type of an input.
func TestWhatIsTriedIsBuiltBesideWhatIsNot(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed)
	test := strings.TrimSuffix(path, ".wsk") + "_test.wsk"
	writeGuardFile(t, filepath.Dir(path), filepath.Base(test), "import go \"image\"\n\nfn propFn(f fn(Int) Int) {\n  assert(lib.sum(1) == f(1))\n}\n"+
		"\neffect fn helper() {\n  propFn(fn(x Int) { x })\n}\n"+
		"\nfn propPoint(p image.Point) {\n  assert(p.x * p.x != 1000003 * p.y + 5 || p.x == p.x)\n}\n"+
		"\nfn propSum(n Int) {\n  if n >= 0 && n <= 1000 { assert(lib.sum(n) >= n) }\n}\n")
	out, errs, _ := checkIn(t, path, test)
	if !strings.Contains(out, "not proved: property propSum (") || strings.Contains(out+errs, "undefined: ") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// A function declared inside another has effects of its own, not those of the
// top-level function of its name; and one that makes a value whose clauses call
// Go that is only run is tried.
func TestWhatAFunctionOverGoNames(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, sumIsClosed+"\neffect fn loud() {\n  effect fn quiet() { print(1) }\n  quiet()\n}\n"+
		"\nfn quiet(n Int) Int\n  ensures result == 1\n{\n  lib.sum(1)\n}\n"+
		"\ntype Small struct {\n  n Int\n} requires lib.sum(1) == 1 && n >= 0\n"+
		"\nfn small(n Int) Small\n  requires n >= 0\n  ensures result.n == n\n{\n  Small(n)\n}\n")
	out, errs, code := checkIn(t, path)
	if !strings.Contains(out, "not proved: quiet (") || !strings.Contains(out, "not proved: small (") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// That no input meets a requires is not said when that rests on what a function
// over such Go promises.
func TestNoInputDoesNotRestOnWhatIsOnlyTried(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := runGoApp(t, "fn two(n Int) Int\n  ensures result == 2\n{\n  lib.sum(1)\n}\n"+
		"\nfn needs(n Int) Int\n  requires two(n) == 1\n  ensures result == n\n{\n  n\n}\n")
	out, errs, code := checkIn(t, path)
	if code != 1 || strings.Contains(out+errs, "no input") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// guard follows the Go that is only run, through the functions, the variables
// and the constants of the modules it reaches, and not its comments.
func TestGuardFollowsTheGoThatIsOnlyRun(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const lib = "package lib\n\nimport \"strconv\"\n\nconst step = 1\n\nvar names = []string{\"a\"}\n\n// Sum adds.\nfunc Sum(n int) int {\n\tt := len(names) - 1\n\tfor i := n; i > 0; i -= step {\n\t\tt += add(i)\n\t}\n\treturn t + len(strconv.Quote(\"\")) - 2\n}\n\nfunc add(i int) int { return i }\n\nfunc Other() int { return 1 }\n"
	for name, tt := range map[string]struct {
		old, new string
		changed  bool
	}{
		"itself":              {"t += add(i)", "t += add(i) * 1", true},
		"a function it calls": {"return i }", "return i + 1 }", true},
		"a constant":          {"step = 1", "step = 2", true},
		"a variable":          {`"a"}`, `"a", "b"}`, true},
		"a comment":           {"// Sum adds.", "// Sum adds the numbers.", false},
		"another function":    {"Other() int { return 1 }", "Other() int { return 2 }", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := guardRepo(t, map[string]string{
				"go.mod":     "module example.com/app\n\ngo 1.24\n",
				"lib/lib.go": lib,
				"main.wsk":   "import go \"example.com/app/lib\"\n\nfn total(n Int) Int\n  requires n == lib.sum(n)\n  ensures result == lib.sum(n)\n{\n  n\n}\n",
			})
			if !strings.Contains(lib, tt.old) {
				t.Fatalf("no %q", tt.old)
			}
			writeGuardFile(t, dir, "lib/lib.go", strings.Replace(lib, tt.old, tt.new, 1))
			out, errs, code := guardIn(t, dir, "-since", "HEAD", filepath.Join(dir, "main.wsk"))
			want := "main.wsk: Go lib.Sum changed since HEAD, which is used by the contract of total"
			if strings.Contains(out, want) != tt.changed || (code == 1) != tt.changed {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

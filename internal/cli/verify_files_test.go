package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// inFiles writes files, by their path, into a directory of their own.
func inFiles(t *testing.T, files map[string]string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, text := range files {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// verifyFiles verifies names, files of dir, and answers what is said on both
// streams without the path of dir, and the status.
func verifyFiles(t *testing.T, dir string, args ...string) (out string, code int) {
	t.Helper()
	for i, a := range args {
		if strings.HasSuffix(a, ".wsk") || strings.HasSuffix(a, "...") {
			args[i] = filepath.Join(dir, filepath.FromSlash(a))
		}
	}
	var said bytes.Buffer
	code = runVerify(&runEnv{}, args, &said, &said)
	return strings.ReplaceAll(filepath.ToSlash(said.String()), filepath.ToSlash(dir)+"/", ""), code
}

const (
	moneyFile = `type Price struct { amount Int }
  requires amount >= 0

type State struct {
  Paid(on Int)
  Unpaid
}

fn addTax(n Int) Int
  requires n >= 0
  requires n < 1000000
  ensures result >= n
{
  n + n / 10
}

fn price(n Int) Price
  requires n >= 0
{
  Price(n)
}
`
	orderFile = `import "money"
import more "lib/more"

fn addTax(n Int) Int { n }

fn total(price Int, count Int) Int
  requires price >= 0 && price < 1000
  requires count >= 0 && count < 1000
  ensures result >= price * count
{
  money.addTax(price * count)
}

fn day(s money.State) Int
  ensures result >= 0
{
  match s {
    money.Paid(on) if on > 0 => on
    _ => more.zero()
  }
}
`
	moreFile = `import "../money"

fn zero() Int
  ensures result == 0
{
  0
}

fn cost(p money.Price) Int
  ensures result >= 0
{
  p.amount
}
`
)

// A proof rests on what the files a file imports hold, and each file is
// verified with the one that imports it.
func TestVerifyReadsTheFilesAFileImports(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{"order.wsk": orderFile, "money.wsk": moneyFile, "lib/more.wsk": moreFile})
	out, code := verifyFiles(t, dir, "order.wsk")
	want := `in order.wsk:
proved: total
proved: day
in money.wsk:
proved: addTax
proved: price
proved: type Price
  made in price
in lib/more.wsk:
proved: zero
proved: cost
`
	if out != want || code != 0 {
		t.Errorf("status %d, said\n%s\nwant\n%s", code, out, want)
	}
}

// What is said of a file is the same whichever files are named with it, and in
// whatever order.
func TestVerdictsDoNotDependOnWhichFilesAreNamed(t *testing.T) {
	t.Parallel()
	needZ3(t)
	broken := strings.Replace(moneyFile, "n + n / 10", "n - n / 10", 1)
	dir := inFiles(t, map[string]string{
		"order.wsk": orderFile, "money.wsk": broken, "lib/more.wsk": moreFile,
		"order_test.wsk": "import \"money\"\nfn propTotal(n Int) {\n  if n >= 0 && n < 100 { assert(total(n, 1) >= money.addTax(n)) }\n}\n",
	})
	lines := func(args ...string) []string {
		out, code := verifyFiles(t, dir, args...)
		if code != 1 {
			t.Errorf("%v: status %d", args, code)
		}
		said := strings.Split(strings.TrimSpace(out), "\n")
		slices.Sort(said)
		return said
	}
	alone := lines("order.wsk")
	for _, args := range [][]string{
		{"order.wsk", "money.wsk", "lib/more.wsk"}, {"lib/more.wsk", "money.wsk", "order.wsk"}, {"money.wsk", "order.wsk"},
	} {
		if got := lines(slices.Clone(args)...); !slices.Equal(got, alone) {
			t.Errorf("%v said\n%s\nand order.wsk alone\n%s", args, strings.Join(got, "\n"), strings.Join(alone, "\n"))
		}
	}
	all := lines("./...")
	if got := lines("order_test.wsk", "order.wsk"); !slices.Equal(got, all) {
		t.Errorf("the file and its test said\n%s\nand ./...\n%s", strings.Join(got, "\n"), strings.Join(all, "\n"))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{
		"counterexample: addTax (n = 10)",
		"unknown: total (it relies on the contract of money.addTax, which is not proved)",
		"proved: day", "proved: cost",
	} {
		if strings.Count(text, want) != 1 {
			t.Errorf("%q is not said once:\n%s", want, text)
		}
	}
}

// A name of the root that is a callee's too is told from it: a run that breaks
// the ensures of money.addTax is no counterexample of the caller, and one that
// breaks its requires is.
func TestARunTellsTheFilesOfTwoFunctionsOfOneName(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{
		"main.wsk": `import "lib"

fn f(n Int) Int
  requires n >= 0
  ensures result >= 0
{
  lib.f(n - 1)
}
`,
		"lib.wsk": `fn f(n Int) Int
  requires n >= 0
  ensures result >= 0
{
  n
}
`})
	out, code := verifyFiles(t, dir, "main.wsk", "-seed", "1")
	want := "in main.wsk:\ncounterexample: f (n = 0)\n  at: main.wsk:3\n  breaks: the call lib.f(n - 1) satisfies requires n >= 0 of lib.f\nin lib.wsk:\nproved: f\n"
	if out != want || code != 1 {
		t.Errorf("status %d, said\n%s\nwant\n%s", code, out, want)
	}
}

// What makes a value of a type of another file outside a proof is named.
func TestATypeOfAnotherFileMadeWhereNothingIsProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{
		"money.wsk": moneyFile,
		"main.wsk":  "import \"money\"\neffect fn f(n Int) { print(money.Price(n)) }\np := money.Price(3)\nfn g(n Int) money.Price { money.Price(n) }\n",
	})
	out, code := verifyFiles(t, dir, "main.wsk")
	for _, want := range []string{
		"counterexample: g (n = ",
		"not proved: type money.Price (made in f, the top level (line 3): its clauses are checked only when it runs)",
		"unknown: type money.Price (g, which makes one, has a counterexample)",
		"proved: type Price\n  made in price",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not said:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("status %d", code)
	}
}

// Whatever is wrong with an imported file fails the file that imports it, and
// is said once.
func TestVerifyFailsOnABadImport(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const importer = "import \"lib\"\nfn f(n Int) Int\n  ensures result == n\n{\n  n\n}\n"
	for name, tc := range map[string]struct{ lib, want string }{
		"syntax": {"fn (\n", "lib.wsk:1:5: error: "},
		"a type": {"fn g(n Int) String { n }\n", "lib.wsk:1:22: error: Return type mismatch"},
		"effect": {"x := print(1)\n", "lib.wsk is imported, so its top level cannot"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := inFiles(t, map[string]string{"main.wsk": importer, "lib.wsk": tc.lib})
			out, code := verifyFiles(t, dir, "main.wsk")
			if code != 1 || strings.Count(out, tc.want) != 1 || strings.Contains(out, "proved: f") {
				t.Errorf("status %d, want %q once:\n%s", code, tc.want, out)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		t.Parallel()
		out, code := verifyFiles(t, inFiles(t, map[string]string{"main.wsk": importer}), "main.wsk")
		if code != 1 || strings.Count(out, "cannot find lib.wsk") != 1 {
			t.Errorf("status %d:\n%s", code, out)
		}
	})
}

// check holds what a file imports to its contracts too.
func TestCheckFailsOnAnImportedFile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{
		"main.wsk": "import \"lib\"\nfn f(n Int) Int\n  ensures result == n\n{\n  n\n}\n",
		"lib.wsk":  "fn g(n Int) Int\n  ensures result > n\n{\n  n\n}\n",
	})
	var out bytes.Buffer
	code := runCheck(&runEnv{}, []string{filepath.Join(dir, "main.wsk")}, &out, &out)
	if code != 1 || !strings.Contains(out.String(), "proved: f") || !strings.Contains(out.String(), "counterexample: g") {
		t.Errorf("status %d:\n%s", code, out.String())
	}
}

// A name can be of any letters, of which a symbol of z3 cannot.
func TestVerifyReadsNamesOfAnyLetters(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{"main.wsk": `type 税 struct { 率 Int }
  requires 率 >= 0

type Kind struct {
  Aé(x Int)
  Bß
}

fn 足す(値 Int, r 税) Int
  requires 値 >= 0 && 値 < 100
  requires r.率 < 100
  ensures result >= 値
{
  値 + r.率
}

fn 名(s String) String
  ensures result != "!u7a0e."
{
  s + "税"
}

fn kind(k Kind) Int
  ensures result != 5
{
  match k {
    Aé(x) => 0
    Bß => 5
  }
}
`})
	out, code := verifyFiles(t, dir, "main.wsk")
	for _, want := range []string{"proved: 足す\n", "proved: 名\n", "counterexample: kind (k = Bß)", "proved: type 税\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not said:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("status %d", code)
	}
}

func TestVerifyOfATestAndWhatItImports(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const half = "fn half(n Int) Int\n  ensures result > n\n{\n  n\n}\n"
	const price = "type Price struct { n Int }\n  requires n >= 0\n"
	for name, tc := range map[string]struct {
		files map[string]string
		args  []string
		want  []string // each said once
		not   string
	}{
		"a test file that does not parse": {
			map[string]string{"m.wsk": "fn one(n Int) Int { n }\n", "m_test.wsk": "fn propX(n Int) {\n  assert(one(n) == n\n}\n"},
			[]string{"m_test.wsk"}, []string{"m_test.wsk:3:1: error: expected ) but got }"}, "panic",
		},
		"the file under test, imported by another": {
			map[string]string{
				"money.wsk":      half,
				"helper.wsk":     "import \"money\"\nfn two(n Int) Int { money.half(n) }\n",
				"money_test.wsk": "import \"helper\"\nfn propTwo(n Int) { assert(n == n) }\nx := helper.two(1)\n",
			},
			[]string{"money_test.wsk"}, []string{"counterexample: half (n = 0)"}, "",
		},
		"a type two test files make": {
			map[string]string{
				"money.wsk":  price,
				"a_test.wsk": "import \"money\"\neffect fn makea(n Int) money.Price { money.Price(n) }\n",
				"b_test.wsk": "import \"money\"\neffect fn makeb(n Int) money.Price { money.Price(n) }\n",
			},
			[]string{"a_test.wsk", "b_test.wsk"}, []string{"made in makea", "made in makeb"}, "",
		},
		"clauses of a generic type that can stop": {
			map[string]string{
				"lib.wsk":  "type Box[T] struct { v T, n Int }\n  requires 10 / n > 0\n",
				"main.wsk": "import \"lib\"\nfn mk(n Int) lib.Box[Int]\n  requires n > 0 && n < 10\n{\n  lib.Box(n, n)\n}\n",
			},
			[]string{"-no-try", "main.wsk"}, []string{"counterexample: type lib.Box (", "breaks: the divisor in 10 / n is not zero"}, "",
		},
		"one error of a file named in two ways": {
			map[string]string{"main.wsk": "import \"bad\"\n", "bad.wsk": "fn h(n Int) String { n }\n", "sub/x.wsk": "x := 1\n"},
			[]string{"main.wsk", "sub/../bad.wsk"}, []string{"Return type mismatch"}, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := inFiles(t, tc.files)
			args := slices.Clone(tc.args)
			for i, a := range args {
				if strings.HasSuffix(a, ".wsk") {
					args[i] = dir + "/" + a
				}
			}
			var said bytes.Buffer
			runVerify(&runEnv{}, args, &said, &said)
			for _, want := range tc.want {
				if n := strings.Count(said.String(), want); n != 1 {
					t.Errorf("%q is said %d times, want once, in\n%s", want, n, &said)
				}
			}
			if tc.not != "" && strings.Contains(said.String(), tc.not) {
				t.Errorf("said %s", &said)
			}
		})
	}
}

// A function of a test file is run in the program it is proved in, where a Go
// package or a file has the name it has there.
func TestACounterexampleInATestFileIsRunWithTheFileItTests(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := inFiles(t, map[string]string{
		"go.mod":       "module ex.com/x\n\ngo 1.27\n",
		"shop/shop.go": "package shop\n\nfunc Same(n int) int { return n }\n",
		"a/money.wsk":  "type Price struct { n Int }\n",
		"b/money.wsk":  "type Price struct { amount Int }\n",
		"main.wsk":     "import \"a/money\"\nfn of(p money.Price) Int { p.n }\n",
		"main_test.wsk": "import \"b/money\"\nimport go \"ex.com/x/shop\"\n" +
			"fn two(p money.Price) Int\n  ensures result != 3\n{\n  shop.same(p.amount)\n}\n",
	})
	out, code := verifyFiles(t, dir, "-no-try", "main_test.wsk")
	if code != 1 || !strings.Contains(out, "counterexample: two (p = money.Price{amount: 3})") || !strings.Contains(out, "confirmed by a run") {
		t.Errorf("status %d, said\n%s", code, out)
	}
}

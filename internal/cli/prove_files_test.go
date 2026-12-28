package cli

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// shopFiles is a program of three files. Two declare a max and a type of one
// name each, one is called in letters Lean does not read in a name, and a
// parameter has the name of an import.
var shopFiles = map[string]string{
	"money.wsk": `import tax "税"

type Amount struct { yen Int }
type Rank struct { Low, High(by Int) }

fn max(a Int, b Int) Int { if a > b { a } else { b } }

fn addTax(yen Int) Int
  requires yen >= 0 && yen <= 1000000
  ensures result >= yen
{ yen + tax.of(yen) }

fn rank(a Amount) Rank { if a.yen > 100 && a.yen < 1000 { High(a.yen - 100) } else { Low } }
`,
	"税.wsk": `fn of(yen Int) Int { yen / 10 }
`,
	"order.wsk": `import "money"

type Amount struct { n Int }

fn max(a Int) Int { a }

fn total(price Int, ship Int) Int
  requires price >= 0 && price <= 1000 && ship >= 0 && ship <= 1000
  ensures result >= price
{ money.addTax(price) + ship }

fn high(a money.Amount) Bool
  ensures result == (a.yen > 100 && a.yen < 1000)
{ match money.rank(a) { money.Low => false, money.High(by) => by > 0 } }

fn same(money Amount) Int
  ensures result == money.n
{ max(money.n) }
`,
	"order_test.wsk": `import "money"

fn propMax(a Int, b Int) { assert(max(a) <= money.max(a, b)) }
`,
}

// The definitions a file reaches are in its export, whatever file has them, and the theorems of
// that file alone.
func TestExportLeanOfAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, shopFiles)
	out, errs, code := exportPath(t, filepath.Join(dir, "order.wsk"))
	if code != 0 || errs != "" {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	for _, want := range []string{
		"def max (a : Int) : Int", "def «税'of» (yen : Int)",
		"structure money'Amount where\n  yen : Int", "structure Amount where\n  n : Int", "| Low\n  | High («by» : Int)",
		"money'addTax.requires price", "| money'Rank.Low => false",
		"-- For every a: high(a) returns without stopping",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	theorems := regexp.MustCompile(`(?m)^theorem (\S+)`).FindAllString(out, -1)
	if got := strings.Join(theorems, ", "); got != "theorem total_ensures_1, theorem high_ensures_1, theorem same_ensures_1" {
		t.Errorf("the theorems are %s", got)
	}
	if out, _, _ = exportPath(t, filepath.Join(dir, "order_test.wsk")); !strings.Contains(out, "def money'max (a : Int) (b : Int)") || !strings.Contains(out, "def max (a : Int) : Int") {
		t.Errorf("not both functions called max in the export of the test file:\n%s", out)
	}
	if out, _, _ = exportPath(t, filepath.Join(dir, "money.wsk")); !strings.Contains(out, "theorem addTax_ensures_1") {
		t.Errorf("no theorem of addTax in the export of its own file:\n%s", out)
	}
}

// A test file calls the names of the file it tests, a builtin's too, whether or
// not it holds a property, and whatever that file imports.
func TestExportLeanOfATestThatCallsABuiltinsName(t *testing.T) {
	t.Parallel()
	const own, size = "fn len(s String) Int { 0 - 1 }\n", "fn size(s String) Int\n  ensures result >= 0\n{ len(s) }\n"
	dir := writeFiles(t, map[string]string{
		"lib.wsk":      "x := 1\n",
		"one.wsk":      own,
		"one_test.wsk": size,
		"two.wsk":      "import \"lib\"\n" + own,
		"two_test.wsk": size,
		"go.wsk":       "import go \"strings\"\n" + own,
		"go_test.wsk":  size,
	})
	for _, name := range []string{"one_test.wsk", "two_test.wsk"} {
		out, errs, code := exportPath(t, filepath.Join(dir, name))
		if code != 0 || !strings.Contains(out, "len (s : Whisker.Bytes) : Except Whisker.Defect Int") || !strings.Contains(out, "theorem size_ensures_1") {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", name, code, out, errs)
		}
	}
	out, errs, code := exportPath(t, filepath.Join(dir, "go_test.wsk"))
	if code == 0 || out != "" || !strings.Contains(errs, "declares a len of its own") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// provedByUnfolding answers each theorem of a prompt with the definitions of
// the file unfolded.
func provedByUnfolding(_ context.Context, prompt string) (string, error) {
	_, defs, _ := strings.Cut(prompt, "The definitions, which may need a termination section: ")
	defs, _, _ = strings.Cut(defs, "\n")
	_, asked, _ := strings.Cut(prompt, "Write one proof section for each of these theorems:\n")
	asked, _, _ = strings.Cut(asked, "\n\n")
	var b strings.Builder
	for name := range strings.SplitSeq(asked, "\n") {
		b.WriteString("### proof " + strings.TrimPrefix(name, "- ") + "\nwhisker [" + defs + "]\n")
	}
	return b.String(), nil
}

// With Lean, the definitions of every file are compared with the program, and
// the theorems of each file proved with its own. A proof is not taken any more
// once a file imported does something else.
func TestProveAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	if _, err := leantest.LookLean(); err != nil {
		t.Skip("lean is not installed")
	}
	dir := writeFiles(t, shopFiles)
	setEnv(t).ai = func(string, string) (leanprove.AI, error) { return provedByUnfolding, nil }
	prove := func(name, flag string) (string, int) {
		var out, errOut strings.Builder
		path := filepath.Join(dir, name)
		code := runProve(envOf(t), []string{path, flag, proofFile(path)}, &out, &errOut)
		return errOut.String(), code
	}
	for name, want := range map[string][]string{
		"order.wsk": {
			"money.addTax on ", "money.rank on ", "税.of on ", "proved: total_ensures_1", "proved: high_ensures_1", "proved: same_ensures_1",
			"note: total_ensures_1 rests on the ensures of money.addTax, which this does not prove: whisker prove " + filepath.Join(dir, "money.wsk") + " does",
		},
		"money.wsk": {"tax.of on ", "proved: addTax_ensures_1"},
	} {
		said, code := prove(name, "-o")
		if code != 0 {
			t.Fatalf("%s: code %d:\n%s", name, code, said)
		}
		for _, w := range want {
			// The path of a file imported is written with slashes on every
			// system, and that of a file named as it was named.
			if !strings.Contains(filepath.ToSlash(said), filepath.ToSlash(w)) {
				t.Errorf("%s: no %q in:\n%s", name, w, said)
			}
		}
	}
	if said, code := prove("order.wsk", "-check"); code != 0 {
		t.Fatalf("-check: code %d:\n%s", code, said)
	}
	changed := strings.Replace(shopFiles["money.wsk"], "a.yen > 100", "a.yen > 200", 1)
	if err := os.WriteFile(filepath.Join(dir, "money.wsk"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if said, code := prove("order.wsk", "-check"); code == 0 || !strings.Contains(said, "high_ensures_1") {
		t.Errorf("-check of a proof about what money.rank did: code %d:\n%s", code, said)
	}
}

// check names the theorems that read a definition of a file imported that
// changed, though the file itself did not.
func TestCheckSaysWhatAFileImportedChanged(t *testing.T) {
	t.Parallel()
	files := maps.Clone(shopFiles)
	files["order.lean"] = ""
	dir := guardRepo(t, files)
	changed := strings.Replace(shopFiles["税.wsk"], "/ 10", "/ 20", 1)
	writeGuardFile(t, dir, "税.wsk", changed)
	s := &leanSince{since: "HEAD", at: map[string]*goSince{}}
	defer s.release()
	var out, errs strings.Builder
	path := filepath.Join(dir, "order.wsk")
	if !s.report(path, &out, &errs) {
		t.Fatal(errs.String())
	}
	if want := proofFile(path) + ": total_ensures_1 reads 税.of, which changed since HEAD\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

// A package holds what the functions of the file call, and exports those of the
// file alone.
func TestExportGoOfAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, shopFiles)
	var errs strings.Builder
	if code := runExport([]string{"go", filepath.Join(dir, "order.wsk"), "-o", dir}, nil, &errs); code != 0 || errs.String() != "" {
		t.Fatalf("code %d:\n%s", code, errs.String())
	}
	text, err := os.ReadFile(filepath.Join(dir, "order.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func Total(price int64, ship int64) int64", "func High(a MoneyAmount) bool", "func Same(money Amount) int64",
		"// MoneyAmount is the record money.Amount of ", "func money__addTax(",
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "func AddTax") || strings.Contains(string(text), "MoneyRank") {
		t.Errorf("what money.wsk declares is exported:\n%s", text)
	}
}

// What the file itself declares is said to be left out, a builtin's name too.
func TestExportLeanSaysWhatItLeavesOutOfTheFileItself(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"money.wsk": "k := 5\nfn add(a Int) Int { a }\nfn other(a Int) Int\n  ensures result < k\n{ add(a) }\n",
		"order.wsk": "import \"money\"\nk := 5\nfn len(a Int) Int\n  ensures result < k\n{ a }\nfn fine(a Int) Int\n  ensures result == a\n{ money.other(a) }\n",
	})
	_, errs, _ := exportPath(t, filepath.Join(dir, "order.wsk"))
	if !strings.Contains(errs, "skipped: len's contract (its contract: the name k is not a parameter or a local)") {
		t.Errorf("got:\n%s", errs)
	}
}

// What nobody here calls of a file imported is in its own export alone, so that
// it does not stop the proofs of this one.
func TestExportLeanOfWhatAFileReaches(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"money.wsk": `type Pos struct { n Int }
  requires good(n)
fn good(n Int) Bool { n > 0 }
fn half(n Int) Int { n / 2 }
fn tax(n Int) Int { half(n) }
fn countdown(n Int) Int { if n == 0 { 0 } else { countdown(n - 1) } }
`,
		"order.wsk": "import \"money\"\nfn total(n Int) Int { n + money.tax(n) }\n",
	})
	out, errs, code := exportPath(t, filepath.Join(dir, "order.wsk"))
	if code != 0 || !strings.Contains(out, "def money'half") || !strings.Contains(out, "def money'tax") || strings.Contains(out, "countdown") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}

// A parameter that has the name of a function of the file tested is not a use
// of it.
func TestExportLeanOfATestThatBindsANameItself(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"go.wsk":      "import go \"strings\"\nfn len(s String) Int { 0 - 1 }\n",
		"go_test.wsk": "fn dbl(len Int) Int\n  ensures result == len\n{ len }\n",
	})
	out, errs, code := exportPath(t, filepath.Join(dir, "go_test.wsk"))
	if code != 0 || !strings.Contains(out, "theorem dbl_ensures_1") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}

// A test file's theorems read what the file it tests imports.
func TestCheckSaysWhatAFileImportedByTheTestedOneChanged(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"money.wsk":     "fn tax(n Int) Int { n / 10 }\n",
		"foo.wsk":       "import \"money\"\nfn total(n Int) Int { n + money.tax(n) }\n",
		"foo_test.wsk":  "fn propTotal(n Int) { assert(total(n) == total(n)) }\n",
		"foo_test.lean": "",
	}
	dir := guardRepo(t, files)
	writeGuardFile(t, dir, "money.wsk", "fn tax(n Int) Int { n / 20 }\n")
	s := &leanSince{since: "HEAD", at: map[string]*goSince{}}
	defer s.release()
	var out, errs strings.Builder
	if !s.report(filepath.Join(dir, "foo_test.wsk"), &out, &errs) {
		t.Fatal(errs.String())
	}
	if !strings.Contains(out.String(), "reads money.tax, which changed since HEAD") {
		t.Errorf("got %q", out.String())
	}
}

// An import leads to another file through a symbolic link, with none changed.
func TestCheckSaysWhatALinkImportedChanged(t *testing.T) {
	t.Parallel()
	dir := guardRepo(t, map[string]string{
		"x.wsk":   "fn tax(n Int) Int { n / 10 }\n",
		"y.wsk":   "fn tax(n Int) Int { n / 20 }\n",
		"foo.wsk": "import \"money\"\nfn total(n Int) Int\n  ensures result == n + money.tax(n)\n{ n + money.tax(n) }\n",
	})
	link := filepath.Join(dir, "money.wsk")
	if err := os.Symlink("x.wsk", link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	gitRun(t, dir, "add", "money.wsk")
	gitRun(t, dir, "commit", "-q", "-m", "link")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("y.wsk", link); err != nil {
		t.Fatal(err)
	}
	s := &leanSince{since: "HEAD", at: map[string]*goSince{}}
	defer s.release()
	var out, errs strings.Builder
	if !s.report(filepath.Join(dir, "foo.wsk"), &out, &errs) {
		t.Fatal(errs.String())
	}
	if !strings.Contains(out.String(), "reads money.tax, which changed since HEAD") {
		t.Errorf("got %q", out.String())
	}
}

// The Go name of a type is the same whatever else is imported, and one that Go
// exports.
func TestExportGoNamesTheTypesOfAFileByItsPath(t *testing.T) {
	t.Parallel()
	const amount = "type Amount struct { yen Int }\n"
	dir := t.TempDir()
	for name, text := range map[string]string{
		"money.wsk": amount, "sub/money.wsk": amount, "subMoney.wsk": amount,
		"sub/three.wsk": "import \"money\"\nimport up \"../money\"\nimport c \"../subMoney\"\nfn all(a money.Amount, b up.Amount, d c.Amount) Int { a.yen + b.yen + d.yen }\n",
		"four.wsk":      "import a \"sub/money\"\nimport b \"subMoney\"\nfn all(x a.Amount, y b.Amount) Int { x.yen + y.yen }\n", "税.wsk": amount,
		"one.wsk": "import other \"sub/money\"\nfn net(a other.Amount) Int { a.yen }\n",
		"two.wsk": `import "money"
import other "sub/money"
import tax "税"
type Test struct { n Int }
fn len(s String) Int { 0 - 1 }
fn net(a other.Amount) Int { a.yen }
fn all(a money.Amount, b tax.Amount, c Test) Int { a.yen + b.yen + c.n + len("a") }
`,
	} {
		writeGuardFile(t, dir, name, text)
	}
	for name, want := range map[string][]string{
		"one": {"func Net(a SubMoneyAmount) int64"},
		"two": {
			"func Net(a SubMoneyAmount) int64", "func All(a MoneyAmount, b File税Amount, c Test) int64",
			"func Len(s string) int64", "// Len is len of ",
		},
		"sub/three": {"func All(a MoneyAmount, b UpMoneyAmount, d UpSubMoneyAmount) int64"},
		"four":      {"func All(x SubMoneyAmount, y SubMoney2Amount) int64"},
	} {
		var errs strings.Builder
		if code := runExport([]string{"go", filepath.Join(dir, name+".wsk"), "-o", dir}, nil, &errs); code != 0 || errs.String() != "" {
			t.Fatalf("%s: code %d:\n%s", name, code, errs.String())
		}
		text, err := os.ReadFile(filepath.Join(dir, filepath.Base(name)+".go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(text), w) {
				t.Errorf("%s: no %q in:\n%s", name, w, text)
			}
		}
	}
}

// The functions run beside the Lean ones are those the file reaches too: a
// binding made by a call is not run, and what reads it cannot be built.
func TestProveBesideAFunctionThatCannotBeRun(t *testing.T) {
	t.Parallel()
	if _, err := leantest.LookLean(); err != nil {
		t.Skip("lean is not installed")
	}
	dir := writeFiles(t, map[string]string{
		"lib.wsk": "fn dbl(a Int) Int { a * 2 }\nbase := dbl(3)\nfn show(a Int) Int { base + a }\nfn id(a Int) Int { a }\n",
		"two.wsk": "import \"lib\"\nfn f(a Int) Int\n  ensures result == a\n{ lib.id(a) }\n",
	})
	setEnv(t).ai = func(string, string) (leanprove.AI, error) { return provedByUnfolding, nil }
	var out, errOut strings.Builder
	path := filepath.Join(dir, "two.wsk")
	if code := runProve(envOf(t), []string{path, "-o", proofFile(path)}, &out, &errOut); code != 0 || !strings.Contains(errOut.String(), "proved: f_ensures_1") {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}

// A binding of an imported file that nothing here uses does not stop the
// program from being built, whatever it is bound to.
func TestProveBesideABindingToAFunctionNotUsed(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"lib.wsk": "fn id(a Int) Int { a }\nalias := id\n(one, two) := (id, 2)\nstep := 1\nfn next(a Int) Int { a + step }\n",
		"use.wsk": "import \"lib\"\nfn f(a Int) Int { lib.next(a) }\n",
	})
	path := filepath.Join(dir, "use.wsk")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := compiler.New(nil).BuildCalls(path, src, []string{"f"})
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	if got, err := calls.Run("f", [][]string{{"4"}}); err != nil || len(got) != 1 || got[0].Status != rttesting.CallOK {
		t.Errorf("%v, %v", got, err)
	}
}

// What a report says of a definition is said of the function, and a value that
// reads as the name of one is left.
func TestAReportNamesTheFunctionsNotTheValues(t *testing.T) {
	t.Parallel()
	m := model{path: "a.wsk", res: &leanexport.Result{}, prog: &ast.Program{Labels: map[string]string{"a.wsk": "", "money.wsk": "money"}}}
	if got, want := m.shown(`money'echo returns "money'echo"`), `money.echo returns "money'echo"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A path that leads to another file is a file that changed.
func TestAReaderSeesALinkThatLeadsToAnotherFile(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{"x.wsk": "n := 1\n", "y.wsk": "n := 2\n", "use.wsk": "import \"lib\"\nm := lib.n\n"})
	link := filepath.Join(dir, "lib.wsk")
	if err := os.Symlink("x.wsk", link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	var r reader
	if _, err := r.file(filepath.Join(dir, "use.wsk")); err != nil {
		t.Fatal(err)
	}
	if got := r.changed(); got != "" {
		t.Errorf("%s changed before it did", got)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("y.wsk", link); err != nil {
		t.Fatal(err)
	}
	if got := r.changed(); filepath.Base(got) != "lib.wsk" {
		t.Errorf("changed: %q, want lib.wsk", got)
	}
}

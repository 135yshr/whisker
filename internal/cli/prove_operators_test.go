package cli

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// operator is one a program writes, with the types of what it takes and gives.
type operator struct{ takes, gives, form string }

// applied is op on its operands, the others than the one at place being names
// of their type, each written once.
func (op operator) applied(place int, inner string) string {
	names := map[string][]string{"Int": {"a", "b"}, "Bool": {"p", "q"}, "String": {"s", "t"}, "uint8": {"x", "y"}}[op.takes]
	args := []any{names[0], names[1]}[:strings.Count(op.form, "%s")]
	args[place] = inner
	return fmt.Sprintf(op.form, args...)
}

// under is every operator of ops with every other that gives what it takes as
// each of its operands, in parentheses: how the two hold in the language they
// are exported to must not matter.
func under(ops []operator) (exprs, gives []string) {
	names := map[string][]any{"Int": {"c", "d"}, "Bool": {"r", "p"}, "String": {"u", "s"}, "uint8": {"z", "x"}}
	for _, op := range ops {
		for place := range strings.Count(op.form, "%s") {
			for _, in := range ops {
				if in.gives != op.takes {
					continue
				}
				inner := fmt.Sprintf(in.form, names[in.takes][:strings.Count(in.form, "%s")]...)
				exprs, gives = append(exprs, op.applied(place, "("+inner+")")), append(gives, op.gives)
			}
		}
	}
	return exprs, gives
}

// binaries are the operators ops, each between two operands.
func binaries(takes, gives, ops string) []operator {
	var out []operator
	for op := range strings.FieldsSeq(ops) {
		out = append(out, operator{takes, gives, "%s " + strings.ReplaceAll(op, "%", "%%") + " %s"})
	}
	return out
}

// leanTakesExports fails the test where Lean's parser finds an error in what export
// lean writes of the files at paths, those it has nothing to write of left out.
func leanTakesExports(t *testing.T, paths ...string) {
	t.Helper()
	bin, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	args := []string{"--run", filepath.Join("..", "..", "pkg", "leanprove", "parse.lean")}
	of := map[string]string{}
	for i, path := range paths {
		ex, release, ok := exportLeanKeeping(path, io.Discard)
		release()
		if !ok {
			continue
		}
		name := fmt.Sprintf("Export%d.lean", i)
		of[name] = path + "\n" + ex.res.Source
		writeGuardFile(t, dir, name, ex.res.Source)
		args = append(args, filepath.Join(dir, name))
	}
	if len(of) == 0 {
		t.Fatal("nothing is exported")
	}
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = leanprove.LeanEnv("")
	out, err := cmd.CombinedOutput()
	for _, m := range leanError.FindAllStringSubmatch(string(out), 10) {
		n, _ := strconv.Atoi(m[2])
		path, src, _ := strings.Cut(of[m[1]], "\n")
		t.Errorf("%s: %s\n%s", path, m[0], strings.Split(src, "\n")[n-1])
	}
	if err != nil && !t.Failed() {
		t.Errorf("%v\n%.2000s", err, out)
	}
	t.Logf("Lean read the exports of %d files", len(of))
}

var leanError = regexp.MustCompile(`(Export\d+\.lean):(\d+):\d+: error.*`)

// Lean reads what export lean writes of every program of the repository.
func TestLeanReadsTheExportOfEveryProgram(t *testing.T) {
	t.Parallel()
	var paths []string
	for _, dir := range []string{"testdata", "examples"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, _ fs.DirEntry, err error) error {
			if strings.HasSuffix(path, ".wsk") {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	leanTakesExports(t, paths...)
}

var modelDiffers = regexp.MustCompile(`(?m)^.*(?:differs from Go|could not|not evaluated|error: ).*$`)

// comparedAll has prove compare every function of the file at path with its
// model, and fails the test unless each of names was.
func comparedAll(t *testing.T, path string, names []string) {
	t.Helper()
	// Lean says at once where it cannot read the file; prove would look for
	// the definitions at fault one by one.
	leanTakesExports(t, path)
	if t.Failed() {
		return
	}
	ai, _ := countingAI("")
	withAI(t, ai)
	var errOut bytes.Buffer
	runProve(envOf(t), []string{path, "-seed", "9", "-tries", "1", "-no-try"}, io.Discard, &errOut)
	compared, asked, _ := strings.Cut(errOut.String(), "try 1 of 1")
	// The theorems have no proof, so Lean does not take the file, and it says
	// so having read it all.
	// That a while loop ends is left to the proof.
	asked = strings.ReplaceAll(asked, ": error: fail to show termination", "")
	if strings.Contains(asked, ": error") || !strings.Contains(asked, ": Lean did not take it (") || strings.Contains(asked, "did not check the file to its end") {
		t.Errorf("Lean does not take the statements:\n%.3000s", asked)
	}
	if said := modelDiffers.FindString(compared); said != "" {
		t.Errorf("%s\n%.3000s", said, compared)
	}
	for _, n := range names {
		if !strings.Contains(compared, " "+n+" on ") {
			t.Fatalf("%s is not compared:\n%.3000s", n, compared)
		}
	}
}

// params are those of typed, each a name and its type, that expr uses.
func params(expr string, typed ...string) string {
	var out []string
	for _, p := range typed {
		name, _, _ := strings.Cut(p, " ")
		if regexp.MustCompile(`\b` + name + `\b`).MatchString(expr) {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

// Whatever operators an expression has, and whichever is the operand of
// which, its model means what the program does: Lean's operators hold more or
// less tightly than Whisker's, and Lean's comparisons do not chain.
func TestTheModelOfEveryPairOfOperatorsAgrees(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	ops := slices.Concat(
		binaries("Int", "Int", "+ - * / %"), binaries("Int", "Bool", "< > <= >= == !="),
		binaries("Bool", "Bool", "== != && ||"), binaries("String", "String", "+"), binaries("String", "Bool", "== !="),
		[]operator{
			{"Int", "Int", "-%s"}, {"Bool", "Bool", "!%s"}, {"String", "Int", "len(%s)"},
			{"Int", "Int", "if p { %s } else { %s }"}, {"Bool", "Bool", "if %s { q } else { r }"},
			{"Int", "Bool", "match %s { 0 => p, _ => q }"}, {"Int", "Int", "match %s { 0 => 1, _ => 2 }"},
			{"Bool", "Bool", "match %s { true => q, _ => r }"}, {"Bool", "Bool", "match %s { true if p => q, _ => r }"},
			{"Bool", "Bool", "(%s, q) == (r, p)"}, {"Bool", "Bool", "[%s] == [q]"}, {"Bool", "Bool", "Some(%s) == Some(q)"},
		},
	)
	exprs, gives := under(ops)
	var src strings.Builder
	var names []string
	for i, x := range exprs {
		n := fmt.Sprintf("f%d", i)
		names = append(names, n)
		fmt.Fprintf(&src, "fn %s(%s) %s\n  ensures result == (%s)\n{\n  %s\n}\n\n", n,
			params(x, "a Int", "b Int", "c Int", "d Int", "p Bool", "q Bool", "r Bool", "s String", "t String", "u String"), gives[i], x, x)
	}
	setenv(t, "WHISKER_PROP_COUNT", "12")
	dir := t.TempDir()
	writeGuardFile(t, dir, "ops.wsk", src.String())
	t.Logf("%d expressions", len(exprs))
	comparedAll(t, filepath.Join(dir, "ops.wsk"), names)
}

// So does that of a Go function, whose operators hold as Go's do.
func TestTheModelOfEveryPairOfGoOperatorsAgrees(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	ops := slices.Concat(
		binaries("Int", "Int", "- * / %"), binaries("Int", "Bool", "< =="),
		binaries("Bool", "Bool", "!= && ||"),
		binaries("uint8", "uint8", "- * / & | ^ &^ << >>"), binaries("uint8", "Bool", "> !="),
		[]operator{{"Int", "Int", "-%s"}, {"Int", "Int", "%s << x"}, {"Int", "Int", "%s >> x"}, {"Bool", "Bool", "!%s"}, {"uint8", "uint8", "^%s"}, {"uint8", "Int", "int(%s)"}, {"Int", "uint8", "uint8(%s)"}},
	)
	exprs, gives := under(ops)
	goType := strings.NewReplacer("Int", "int", "Bool", "bool")
	const perCaller = 25
	lib := "package lib\n"
	src := "import go \"example.com/app/lib\"\n"
	var names, calls []string
	for i, x := range exprs {
		n := fmt.Sprintf("F%d", i)
		names = append(names, "lib."+n)
		typed := params(x, "a int", "b int", "c int", "d int", "p bool", "q bool", "r bool", "x uint8", "y uint8", "z uint8")
		lib += fmt.Sprintf("\nfunc %s(%s) %s { return %s }\n", n, typed, goType.Replace(gives[i]), x)
		var args []string
		for p := range strings.SplitSeq(typed, ", ") {
			args = append(args, map[string]string{"int": "1", "bool": "true", "uint8": "1"}[p[strings.Index(p, " ")+1:]])
		}
		call := n + "(" + strings.Join(args, ", ") + ")"
		calls = append(calls, call+" == "+call)
		if len(calls) == perCaller || i == len(exprs)-1 {
			lib += fmt.Sprintf("\nfunc All%d() bool {\n\treturn %s\n}\n", i, strings.Join(calls, " &&\n\t\t"))
			src += fmt.Sprintf("\nfn all%d() Bool\n  ensures true\n{\n  lib.all%[1]d()\n}\n", i)
			calls = nil
		}
	}
	setenv(t, "WHISKER_PROP_COUNT", "12")
	path := goApp(t, src)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", lib)
	t.Logf("%d expressions", len(exprs))
	comparedAll(t, path, names)
}

// A line that starts with - is one of its own to Whisker and to Go, where Lean
// would subtract it from what the let above it gives.
func TestTheModelOfALineThatStartsWithMinusAgrees(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/lib"

fn afterLet(a Float) Float
  ensures true
{
  b := a * 2.0
  -b
}

fn afterDestruct(a Float, b Float) Float
  ensures true
{
  (x, y) := (b, a)
  -x - y
}

fn inBranch(a Float, p Bool) Float
  ensures true
{
  if p {
    b := a + 1.0
    -b
  } else {
    a
  }
}

fn inValue(a Float, p Bool) Float
  ensures true
{
  c := if p {
    b := a + 1.0
    -b
  } else {
    a
  }
  c
}

fn callsGo(a Int) Int
  ensures true
{
  lib.afterLet(a) + lib.afterTwo(a) + lib.afterCall(a) + lib.afterLoop(a) + lib.afterWhile(a)
}
`)
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

func AfterLet(x int) int {
	y := x / 2
	return -y
}

func AfterTwo(x int) int {
	y, z := x/2, x/3
	return -y - z
}

func two(x int) (int, int) {
	return x / 2, x / 3
}

func AfterCall(x int) int {
	y, z := two(x)
	return -y - z
}

func AfterLoop(x int) int {
	s := x / 2
	for i := range 3 {
		s = s/2 + i
	}
	return -s
}

func AfterWhile(x int) int {
	n := x % 8
	for n > 0 {
		n = n - 3
	}
	return -n
}
`)
	comparedAll(t, path, []string{"afterLet", "afterDestruct", "inBranch", "inValue", "lib.AfterLet", "lib.AfterTwo", "lib.AfterCall", "lib.AfterLoop", "lib.AfterWhile"})
}

// A contract is one line to Lean, where the arms of a match in an arm have to
// end before the next arm, and nothing but the values says the type of what
// can stop: Lean takes the statement of each, and the model agrees.
func TestLeanTakesAContractWithPartsThatStop(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	exprs := []struct{ gives, expr string }{
		{"Int", "match n { 0 => xs[0], 1 => xs[1], _ => 7 }"},
		{"Int", "match n { 0 if p => xs[0], 1..3 => xs[1], _ => 7 }"},
		{"Int", "match xs { [] => xs[0], [y] if p => xs[1], [y, ..zs] => if p { y } else { xs[0] }, _ => 7 }"},
		{"Int", "match (a < b, n) { (x, 0) => if x { 1 } else { 2 }, _ => 0 }"},
		{"Int", "match (1, 5) { (x, y) => x - y }"},
		{"Bool", "match (match n { 0 => 1, _ => 2 }, 5) { (x, y) => x - y < 0 }"},
		{"Int", "match n { 0 => 5, _ => xs[1] }"},
		{"Int", "if p { if q { 1 } else { 2 } } else { xs[0] }"},
		{"Int", "if p { 1 } else { 10 / a }"},
		{"Int", "if p { 10 / a } else { 1 }"},
		{"Bool", "p && a / b < 3"},
		{"Bool", "p || a / b < 3"},
		{"Bool", "p && (q && a / b < 3)"},
		{"Bool", "if p { a < b } else { a / b == 3 }"},
		{"Bool", "if p { a / b < 3 } else { a < b }"},
		{"Bool", "match n { 0 => xs[0] < 1, _ => false }"},
		{"Bool", "match n { 0 if p => xs[0] < 1, _ => false }"},
		{"Bool", "match n { 0 => a < 1, _ => match a { 1 => xs[0] < 2, _ => q } }"},
		{"Int", "match n { 0 => match a { 1 => xs[0], _ => xs[1] }, _ => 7 }"},
		{"Int", "match n { 0 => match xs { [] => 1, [y, ..zs] => match a { 1 => y, _ => xs[1] } }, _ => 7 }"},
		{"Int", "match xs { [y] if p => match n { 0 => match a { 1 => xs[0], _ => 2 }, _ => xs[1] }, _ => 3 }"},
		{"Int", "match n { 0 => match a { 1 => 4, _ => b }, _ => xs[1] }"},
		{"Int", "match (match n { 0 => (1, 5), _ => (2, 3) }) { (x, y) => x - y }"},
		{"(Int, Bool)", "match n { 0 => (1, q), _ => (xs[0], q) }"},
		{"(Bool, Int)", "match n { 0 => (q, a), _ => (a < b, xs[0]) }"},
		{"List[Bool]", "map(xs, fn(x Int) { x / a < 3 })"},
		{"List[Bool]", "map(xs, fn(x Int) { p && x / a < 3 })"},
		{"List[Int]", "map(xs, fn(x Int) { match x { 0 => 5, _ => xs[1] } })"},
		{"Bool", "fold(xs, true, fn(acc Bool, x Int) { x / a < 3 })"},
		{"(Bool, Int)", "if p { (a / b < 3, a) } else { (q, b) }"},
		{"(Bool, Int)", "if p { (a < b, a) } else { (q, b) }"},
		{"Bool", "(match n { 0 => 1, _ => 2 }) == -1"},
		{"Bool", "-1 == (match n { 0 => 1, _ => 2 })"},
		{"Bool", "(match n { 0 => 1, _ => 2 }) < (match a { 0 => -1, _ => 2 })"},
	}
	var src strings.Builder
	var names []string
	for i, x := range exprs {
		n := fmt.Sprintf("f%d", i)
		names = append(names, n)
		// The statement about a function that cannot stop is another: it is
		// left on its lines.
		if x.gives != "List[Bool]" && x.gives != "List[Int]" {
			fmt.Fprintf(&src, "fn g%d(xs List[Int], a Int, b Int, n Int, p Bool, q Bool) Bool\n"+
				"  requires len(xs) > 1\n  requires a > 0\n  requires b > 0\n  ensures (%[2]s) == (%[2]s)\n{\n  true\n}\n\n", i, x.expr)
		}
		fmt.Fprintf(&src, "fn %s(xs List[Int], a Int, b Int, n Int, p Bool, q Bool) %s\n"+
			"  requires len(xs) > 1\n  requires a > 0\n  requires b > 0\n  ensures (%s) == result\n{\n  %[3]s\n}\n\n", n, x.gives, x.expr)
	}
	path := filepath.Join(t.TempDir(), "stops.wsk")
	writeGuardFile(t, filepath.Dir(path), "stops.wsk", src.String())
	comparedAll(t, path, names)
}

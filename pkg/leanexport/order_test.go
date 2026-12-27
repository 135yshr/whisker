package leanexport_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/internal/leantest"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// orderGo holds functions in each of which two operands can stop, in different
// ways, so that the defect says which was evaluated first.
const orderGo = `func B(n int) int { panic("b") }

func Ok(n int) int { return n }

func Two(x, y int) int { return x + y }

type P struct{ A, C int }

func Add(xs []int, i, n int) int { return 1/n + B(n) }

func Args(xs []int, i, n int) int { return Two(1/n, B(n)) }

func Values(xs []int, i, n int) int {
	x, y := 1/n, B(n)
	return x + y
}

func Returns(xs []int, i, n int) (int, int) { return 1 / n, B(n) }

func Lit(xs []int, i, n int) int { return len([]int{1 / n, B(n)}) }

func Fields(xs []int, i, n int) int {
	p := P{C: 1 / n, A: B(n)}
	return p.A
}

func Needs(xs []int, i, n int) int { return xs[i] + Two(1/n, B(n)) }

func Nested(xs []int, i, n int) int { return 1/n + Ok(xs[i]) + B(n) }

func Lens(xs []int, i, n int) int { return 1/n + len(xs[:i]) }

func Both(xs []int, i, n int) int { return xs[i] + Two(xs[i], B(n)) }

func Twice(xs []int, i, n int) int { return xs[i] + Ok(xs[i]+B(n)) }

func Again(xs []int, i, n int) int { return 1/n + Ok(1/n) }

func AndLeft(xs []int, i, n int) bool { return (xs[i] == 1/n) && B(n) == 1 }

func AndFirst(xs []int, i, n int) bool { return 1/n == 1 && B(n) == 1 }

func Same(x, y bool) bool { return x == y }

func AndValue(xs []int, i, n int) bool { return Same(1/n == 1, B(n) == 1 && n == 0) }

func AndAfter(xs []int, i, n int) bool { return Same(xs[i] == 1, n == 0 || 1/n == 1) }

func Cond(xs []int, i, n int) int {
	if 1/n > B(n) {
		return 1
	}
	return 0
}

func Index(xs []int, i, n int) int { return xs[1/n] + B(n) }

func Bounds(xs []int, i, n int) int {
	s := 0
	for j := 1 / n; j < Ok(xs[i]); j++ {
		s += j
	}
	return s
}
`

var orderFuncs = []string{
	"Add", "Args", "Values", "Returns", "Lit", "Fields", "Needs", "Nested", "Lens", "Both",
	"Twice", "Again", "AndLeft", "AndFirst", "AndValue", "AndAfter", "Cond", "Index", "Bounds",
}

// goStops runs each of the functions of libGo, compiled by gc, on args, and
// answers the kind of defect each stops on.
func goStops(t *testing.T, libGo string, funcs []string, args string) []string {
	t.Helper()
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/app/lib\"\n)\n\n" +
		"func try(f func()) {\n\tdefer func() { fmt.Println(recover()) }()\n\tf()\n}\n\nfunc main() {\n")
	for _, f := range funcs {
		main.WriteString("\ttry(func() { lib." + f + "(" + args + ") })\n")
	}
	main.WriteString("}\n")
	root := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": "package lib\n\n" + libGo,
		"main.go":    main.String(),
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v", err)
	}
	said := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(said) != len(funcs) {
		t.Fatalf("go run said %d lines:\n%s", len(said), out)
	}
	kinds := make([]string, len(said))
	for i, s := range said {
		kinds[i] = rttesting.DefectKind(s, true)
	}
	return kinds
}

// [#233 AC1] Where two operands of a Go function can stop, the definition
// stops on the one gc's program stops on: the calls, and what gc moves out
// with them, before what is left of the expression.
func TestOperandsStopInTheOrderGcEvaluatesThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	for _, f := range orderFuncs {
		if f == "Returns" {
			continue
		}
		typ := "Int"
		if strings.HasPrefix(f, "And") {
			typ = "Bool"
		}
		name := strings.ToLower(f[:1]) + f[1:]
		src.WriteString("fn " + name + "(xs List[Int], i Int, n Int) " + typ + " { lib." + name + "(xs, i, n) }\n\n")
	}
	src.WriteString("fn returns(xs List[Int], i Int, n Int) (Int, Int) { lib.returns(xs, i, n) }\n")
	r := exportGo(t, orderGo, src.String())
	if len(r.Skipped) != 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	needsLean(t)
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	for i, k := range goStops(t, orderGo, orderFuncs, "[]int{1}, 5, 0") {
		evals = append(evals, [2]string{"lib." + orderFuncs[i] + " [1] 5 0", "Except.error (Whisker.Defect." + k + ")"})
	}
	leanEvals(t, r.Source, evals...)
}

// [#233] A Whisker function's operands are calls in the Go it compiles to, so
// they run as they are written; a value handed to a Go function is converted
// once all of them are worked out. The definition stops on the defect the
// compiled program stops on.
func TestAWhiskerFunctionStopsWhereTheCompiledProgramStops(t *testing.T) {
	t.Parallel()
	files := map[string]string{"lib/lib.go": "package lib\n\nfunc Two(x int8, y int) int { return int(x) + y }\n"}
	const fns = "fn stop(n Int) Int { 1 / n }\n\n" +
		"fn written(n Int) Int { 1 / n + [1][n + 5] }\n\n" +
		"fn handed(n Int) Int { lib.two(n + 1000, stop(n)) }\n\n" +
		"fn literal(n Int) Int { lib.two(1000, stop(n)) }\n\n" +
		"fn narrow(n Int) Int { lib.two(n + 1000, stop(n + 1)) }\n\n"
	r := exportGoFiles(t, files, fns)
	if len(r.Skipped) != 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	needsLean(t)
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	for _, f := range []string{"written", "handed", "literal", "narrow"} {
		kind := runtimeStops(t, files, fns+"effect fn main() {\n  print("+f+"(0))\n}\n\nmain()\n")
		evals = append(evals, [2]string{f + " 0", "Except.error (Whisker.Defect." + kind + ")"})
	}
	leanEvals(t, r.Source, evals...)
}

// runtimeStops builds src, beside the files of the module, runs it, and
// answers the kind of defect it stops on.
func runtimeStops(t *testing.T, files map[string]string, src string) string {
	t.Helper()
	root := t.TempDir()
	// exportGoFiles left its own go.mod and main.wsk in files.
	all := maps.Clone(files)
	all["go.mod"] = "module example.com/app\n\ngo 1.27\n"
	all["main.wsk"] = "import go \"example.com/app/lib\"\n\n" + src
	for name, text := range all {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, goenv.Exe("prog"))
	if err := compiler.New(nil).Build(filepath.Join(root, "main.wsk"), bin); err != nil {
		t.Fatalf("build: %v", err)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err == nil {
		t.Fatalf("the program did not stop:\n%s", out)
	}
	return rttesting.DefectKind(string(out), false)
}

// needsLean skips the test without a lean to work the definitions out with.
func needsLean(t *testing.T) {
	t.Helper()
	if _, err := leantest.LookLean(); err != nil {
		t.Skip(err)
	}
}

// writeGo holds writes to slices and arrays, and len and range of arrays, in
// which two things can stop, in different ways.
const writeGo = `func F(i int) int { return i }

func B(n int) int { panic("b") }

func Read(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]] = 10 / d
	return ys[0]
}

func Plain(d, j, k int) int {
	ys := []int{1, 2}
	ys[j] = 10 / d
	return ys[0]
}

func Value(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]] = ys[k] / d
	return ys[0]
}

func Divided(d, j, k int) int {
	ys := []int{1, 2}
	ys[1/d] = ys[k]
	return ys[0]
}

func Loaded(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]] = ys[k]
	return ys[0]
}

func Summed(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]+0] = 10 / d
	return ys[0]
}

func Converted(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[int(int32(zs[j]))] = 10 / d
	return ys[0]
}

func Widened(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[uint(zs[j])] = 10 / d
	return ys[0]
}

func Negated(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[-zs[j]] = 10 / d
	return ys[0]
}

func Compound(d, j, k int) int {
	ys := []int{1, 2}
	ys[j] += 10 / d
	return ys[0]
}

func ArraySummed(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	a := [2]int{}
	a[zs[j]+0] = 10 / d
	ys[0] = a[0]
	return ys[0]
}

func ArrayRead(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	a := [2]int{}
	a[zs[j]] = 10 / d
	ys[0] = a[0]
	return ys[0]
}

func Late(d, j, k int) int {
	ys := []int{1, 2}
	ys[j+1/d] = ys[k]
	return ys[0]
}

func Inner(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j/d]] = ys[k]
	return ys[0]
}

func InnerSum(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j+1]] = ys[k]
	return ys[0]
}

func Looked(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	m := map[string]int{}
	ys[m["a"]+zs[j]] = 10 / d
	return ys[0]
}

func Keyed(d, j, k int) int {
	ys := []int{1, 2}
	m := map[string]int{}
	ss := []string{"a"}
	m[ss[j]+"b"] = 10 / d
	ys[0] = len(m)
	return ys[0]
}

func Called(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[F(zs[j])] = 10 / d
	return ys[0]
}

func CalledValue(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]+0] = B(d)
	return ys[0]
}

func LenCall(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = len(g[F(j)])
	return ys[0]
}

func LenDivided(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = len(g[1/d+F(j)])
	return ys[0]
}

func LenArg(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = len(g[F(1/d)])
	return ys[0]
}

func LenSum(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = len(g[j+F(0)])
	return ys[0]
}

func LenSliced(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ws := []int{1}
	ys[0] = len(g[len(ws[k:])])
	return ys[0]
}

func LenAfter(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = B(j) + len(g[F(j)])
	return ys[0]
}

func LenBefore(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = len(g[F(j)]) + B(j)
	return ys[0]
}

func LenFirst(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	ys[0] = 1/d + len(g[F(j)])
	return ys[0]
}

func Ranged(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	for i := range g[F(j)] {
		ys[0] += i
	}
	return ys[0]
}

func RangedDivided(d, j, k int) int {
	ys := []int{1, 2}
	g := [2][3]int{}
	for i, _ := range g[F(j)+1/d] {
		ys[0] += i
	}
	return ys[0]
}
`

var writeFuncs = []string{
	"Read",
	"Plain",
	"Value",
	"Divided",
	"Loaded",
	"Summed",
	"Converted",
	"Widened",
	"Negated",
	"Compound",
	"ArraySummed",
	"ArrayRead",
	"Late",
	"Inner",
	"InnerSum",
	"Looked",
	"Keyed",
	"Called",
	"CalledValue",
	"LenCall",
	"LenDivided",
	"LenArg",
	"LenSum",
	"LenSliced",
	"LenAfter",
	"LenBefore",
	"LenFirst",
	"Ranged",
	"RangedDivided",
}

// [#231] A write stops where gc's program stops: what gc computes of the index
// of a slice or an array comes before the value, and what it only reads after
// it. len and range of an array that holds a call evaluate the whole of it.
func TestWritesAndArrayLengthsStopWhereGcStops(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	for _, f := range writeFuncs {
		name := strings.ToLower(f[:1]) + f[1:]
		src.WriteString("fn " + name + "(d Int, j Int, k Int) Int { lib." + name + "(d, j, k) }\n\n")
	}
	r := exportGo(t, writeGo, src.String())
	if len(r.Skipped) != 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	needsLean(t)
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	for i, k := range goStops(t, writeGo, writeFuncs, "0, 5, 9") {
		evals = append(evals, [2]string{"lib." + writeFuncs[i] + " 0 5 9", "Except.error (Whisker.Defect." + k + ")"})
	}
	leanEvals(t, r.Source, evals...)
}

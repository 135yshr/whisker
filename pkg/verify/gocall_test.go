package verify_test

import (
	"errors"
	"fmt"
	"go/build"
	"go/importer"
	"go/token"
	gotypes "go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

const goModule = "example.com/app"

// readGo is the Go packages of a module read by a real goreader.Reader: the
// signature the checker is given is the one the reader read, and the function a
// proof expands is what it read.
type readGo struct{ r *goreader.Reader }

func whiskerOf(ty goreader.Type) types.Type {
	switch {
	case ty.Kind == goreader.Bool:
		return types.BoolType{}
	case ty.Kind == goreader.String:
		return types.StringType{}
	case ty.Kind == goreader.UInt, ty.Go == "uint":
		return types.UIntType{}
	case ty.Kind == goreader.SliceKind, ty.Kind == goreader.ArrayKind:
		return types.ListType{Elem: whiskerOf(*ty.Elem)}
	case ty.Kind == goreader.MapKind:
		return types.MapType{Val: whiskerOf(*ty.Elem)}
	}
	return types.IntType{}
}

func (g readGo) Member(path, written string) (types.GoMember, error) {
	name := strings.ToUpper(written[:1]) + written[1:]
	f, rej := g.r.Read(path, name)
	if rej != nil {
		return types.GoMember{}, &types.GoMemberError{Path: path, Written: written}
	}
	sig := &types.GoFunc{}
	for _, p := range f.Params {
		sig.Params = append(sig.Params, types.GoParam{Type: whiskerOf(p.Type), Go: p.Type.Go})
	}
	for i, r := range f.Results {
		if i == len(f.Results)-1 && r.Type.Kind == goreader.Error {
			sig.Fails = true
			break
		}
		sig.Results = append(sig.Results, whiskerOf(r.Type))
	}
	return types.GoMember{Kind: types.GoFuncMember, Path: path, Name: name, Func: sig}, nil
}

func (g readGo) Pure(path, name string) (pure bool, why string) {
	if _, rej := g.r.Read(path, name); rej != nil {
		return false, rej.Error()
	}
	return true, ""
}

func (g readGo) ReadGo(path, name string) (*goreader.Func, *goreader.Rejection) {
	return g.r.Read(path, name)
}

// goModuleReader writes the Go files into a module and reads it for arch.
func goModuleReader(t *testing.T, files map[string]string, arch string) *goreader.Reader {
	t.Helper()
	_, r := goModuleAt(t, files, arch)
	return r
}

// goModuleAt is goModuleReader, and answers the module's directory too.
func goModuleAt(t *testing.T, files map[string]string, arch string) (string, *goreader.Reader) {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module " + goModule + "\n\ngo 1.27\n"
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	std := importer.ForCompiler(token.NewFileSet(), "source", nil)
	return root, goreader.New(goreader.Config{
		Module:    goModule,
		GOARCH:    arch,
		GoVersion: runtime.Version(),
		Locate: func(importPath string) (goreader.Files, error) {
			rel := strings.TrimPrefix(strings.TrimPrefix(importPath, goModule), "/")
			dir := filepath.Join(root, filepath.FromSlash(rel))
			entries, err := os.ReadDir(dir)
			if err != nil {
				return goreader.Files{}, err
			}
			var names []string
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".go") {
					names = append(names, e.Name())
				}
			}
			sort.Strings(names)
			return goreader.Files{Dir: dir, Names: names}, nil
		},
		Std: func(importPath string) (goreader.Files, error) {
			p, err := build.Default.Import(importPath, "", 0)
			if err != nil || !p.Goroot {
				return goreader.Files{}, fmt.Errorf("%s is not of the standard library: %v", importPath, err)
			}
			return goreader.Files{Dir: p.Dir, Names: p.GoFiles}, nil
		},
		Import: func(p string) (*gotypes.Package, error) { return std.Import(p) },
		// Every directory that holds Go files, which the test wrote.
		Packages: func() ([]string, error) {
			var out []string
			for name := range files {
				if !strings.HasSuffix(name, ".go") {
					continue
				}
				dir := goModule
				if d := filepath.ToSlash(filepath.Dir(name)); d != "." {
					dir += "/" + d
				}
				if !slices.Contains(out, dir) {
					out = append(out, dir)
				}
			}
			sort.Strings(out)
			return out, nil
		},
	})
}

// goTranslate checks a program that imports the package lib of a module
// holding libGo (and any other files), and translates fn.
func goTranslate(t *testing.T, files map[string]string, arch, src, fn string) (*verify.Verification, error) {
	t.Helper()
	gp := readGo{goModuleReader(t, files, arch)}
	prog, perrs := whisker.Parse("import go \""+goModule+"/lib\"\n\n"+src, "p.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	info, cerrs := checker.New(checker.WithGoPackages(gp)).Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == fn {
			return verify.Translate(prog, info, f)
		}
	}
	t.Fatalf("no function %s", fn)
	return nil, nil
}

// goRun is goTranslate on amd64 with lib/lib.go holding libGo, put to z3.
func goRun(t *testing.T, libGo, src, fn string) verify.Report {
	t.Helper()
	return goRunFiles(t, map[string]string{"lib/lib.go": "package lib\n\n" + libGo}, "amd64", src, fn)
}

func goRunFiles(t *testing.T, files map[string]string, arch, src, fn string) verify.Report {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	v, err := goTranslate(t, files, arch, src, fn)
	if err != nil {
		t.Fatalf("%s: %v", fn, err)
	}
	rep, err := verify.Run(v, z3, verify.Limit{})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func wantProved(t *testing.T, rep verify.Report) {
	t.Helper()
	if rep.Status != verify.Proved {
		t.Fatalf("got %s (%s), breaks %s", rep.Status, rep.Detail, rep.Violates)
	}
}

func wantCounterexample(t *testing.T, rep verify.Report, detail, violates string) {
	t.Helper()
	if rep.Status != verify.Counterexample || (detail != "" && rep.Detail != detail) || rep.Violates != violates {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
}

const addGo = "func Add(a, b int) int {\n\treturn a + b\n}\n"

func TestAGoFunctionIsExpandedAndProved(t *testing.T) {
	t.Parallel()
	rep := goRun(t, addGo, "fn add(a Int, b Int) Int\n  requires a > -1000 && a < 1000 && b > -1000 && b < 1000\n  ensures result == a + b\n{\n  lib.add(a, b)\n}\n", "add")
	wantProved(t, rep)
	if strings.Join(rep.ReadsGo, "; ") != "lib.Add (lib/lib.go:3)" {
		t.Errorf("reads %q", rep.ReadsGo)
	}
}

// A pipe into the Go function is the same call.
func TestAPipeIntoAGoFunctionIsExpanded(t *testing.T) {
	t.Parallel()
	rep := goRun(t, "func Inc(n int) int { return n + 1 }\n", "fn inc(n Int) Int\n  requires n < 100\n  ensures result > n\n{\n  n |> lib.inc\n}\n", "inc")
	wantProved(t, rep)
}

// A pipe into a Go function whose last result is an error is the same call
// too: its Result is the type the checker gave the pipe.
func TestAPipeIntoAGoFunctionThatFailsIsExpanded(t *testing.T) {
	t.Parallel()
	const same = "func Same(n int) (int, error) { return n, nil }\n"
	for _, pipe := range []string{"n |> lib.same", "n |> lib.same()", "lib.same(n)"} {
		t.Run(pipe, func(t *testing.T) {
			t.Parallel()
			wantProved(t, goRun(t, same, "fn f(n Int) Int\n  ensures result == n\n{\n  match "+pipe+" {\n    Ok(v) => v\n    Err(e) => 0\n  }\n}\n", "f"))
		})
	}
}

// Go's arithmetic wraps at the type's width: an int8 at 127 plus one is -128,
// and the counterexample names the Go return it went through.
func TestGoArithmeticWrapsAtItsWidth(t *testing.T) {
	t.Parallel()
	rep := goRun(t, "func Inc(n int8) int8 {\n\treturn n + 1\n}\n", "fn inc(n Int) Int\n  requires n >= -128 && n <= 127\n  ensures result == n + 1\n{\n  lib.inc(n)\n}\n", "inc")
	wantCounterexample(t, rep, "n = 127", "ensures result == n + 1")
	if strings.Join(rep.InGo, "; ") != "lib.Inc returned at lib/lib.go:4" {
		t.Errorf("in Go: %q", rep.InGo)
	}
}

// The smallest int divided by -1 wraps to itself in Go, and is no failure.
func TestMinIntDividedByMinusOneWrapsAsGoDoes(t *testing.T) {
	t.Parallel()
	lib := "func Div(a, b int) int { return a / b }\nfunc Rem(a, b int) int { return a % b }\n"
	src := "fn div(a Int, b Int) Int\n  requires a < -9223372036854775807 && b == -1\n  ensures result == a\n{\n  lib.div(a, b)\n}\n" +
		"fn rem(a Int, b Int) Int\n  requires a < -9223372036854775807 && b == -1\n  ensures result == 0\n{\n  lib.rem(a, b)\n}\n"
	wantProved(t, goRun(t, lib, src, "div"))
	wantProved(t, goRun(t, lib, src, "rem"))
}

func TestAGoDivisionByZeroNamesTheGoFileAndLine(t *testing.T) {
	t.Parallel()
	src := "fn quotient(a Int, b Int) Int\n  ensures true\n{\n  lib.div(a, b)\n}\n"
	rep := goRun(t, "func Div(a, b int) int {\n\treturn a / b\n}\n", src, "quotient")
	wantCounterexample(t, rep, "", "the divisor at lib/lib.go:4 is not zero (in lib.Div)")
	if !strings.Contains(rep.Detail, "b = 0") {
		t.Errorf("detail %s", rep.Detail)
	}
	rep = goRun(t, "func Rem(a, b uint8) uint8 {\n\treturn a % b\n}\n", "fn quotient(a Int, b Int) Int\n  requires a >= 0 && a < 256 && b >= 0 && b < 256\n  ensures true\n{\n  lib.rem(a, b)\n}\n", "quotient")
	if rep.Status != verify.Counterexample || rep.Violates != "the divisor at lib/lib.go:4 is not zero (in lib.Rem)" {
		t.Errorf("got %s, breaks %q", rep.Status, rep.Violates)
	}
}

// A Go function that guards its division is proved, and so is a division
// after && that the left side guards.
func TestAGuardedGoDivisionIsProved(t *testing.T) {
	t.Parallel()
	rep := goRun(t, "func Safe(a, b int) bool {\n\treturn b != 0 && a/b > 1\n}\n", "fn safe(a Int, b Int) Bool\n  ensures result || b == 0 || b == -1 || a / b <= 1\n{\n  lib.safe(a, b)\n}\n", "safe")
	// Whisker's own division in the ensures has a divisor obligation, which the
	// || before it guards; the Go one is guarded by &&.
	wantProved(t, rep)
}

func TestAShiftByANegativeCountIsAnObligation(t *testing.T) {
	t.Parallel()
	rep := goRun(t, "func Shl(n int, k int) int {\n\treturn n << k\n}\n", "fn shl(n Int, k Int) Int\n  ensures true\n{\n  lib.shl(n, k)\n}\n", "shl")
	wantCounterexample(t, rep, "", "the shift count at lib/lib.go:4 is not negative (in lib.Shl)")
	if !strings.Contains(rep.Detail, "k = -") {
		t.Errorf("detail %s", rep.Detail)
	}
}

// A count past the width shifts every bit out; >> of a negative number fills
// with its sign. An unsigned count has no obligation.
func TestShiftsPastTheWidthAsGoDoes(t *testing.T) {
	t.Parallel()
	lib := "func Shl(n int, k uint) int { return n << k }\nfunc Sar(n int8, k uint8) int8 { return n >> k }\nfunc Shr(n uint16, k int64) uint16 { return n >> k }\n"
	wantProved(t, goRun(t, lib, "fn shl(n Int, k UInt) Int\n  requires k > 63u\n  ensures result == 0\n{\n  lib.shl(n, k)\n}\n", "shl"))
	wantProved(t, goRun(t, lib, "fn sar(n Int, k Int) Int\n  requires n < 0 && n >= -128 && k > 7 && k < 256\n  ensures result == -1\n{\n  lib.sar(n, k)\n}\n", "sar"))
	wantProved(t, goRun(t, lib, "fn shr(n Int, k Int) Int\n  requires n >= 0 && n < 65536 && k >= 16\n  ensures result == 0\n{\n  lib.shr(n, k)\n}\n", "shr"))
}

func TestReachingAGoPanicIsAnObligation(t *testing.T) {
	t.Parallel()
	lib := "func Check(n int) int {\n\tif n < 0 {\n\t\tpanic(\"negative\")\n\t}\n\treturn n\n}\n"
	rep := goRun(t, lib, "fn check(n Int) Int\n  ensures result == n\n{\n  lib.check(n)\n}\n", "check")
	wantCounterexample(t, rep, "", `lib.Check does not reach panic("negative") (lib/lib.go:5)`)
	wantProved(t, goRun(t, lib, "fn check(n Int) Int\n  requires n >= 0\n  ensures result == n\n{\n  lib.check(n)\n}\n", "check"))
}

// A Whisker Int handed to a narrower Go parameter has to fit it, as the
// bridge refuses one that does not.
func TestAnArgumentHasToFitANarrowerGoParameter(t *testing.T) {
	t.Parallel()
	lib := "func Small(n int8) int8 { return n }\nfunc Byte(n uint8) uint8 { return n }\n"
	rep := goRun(t, lib, "fn small(n Int) Int\n  ensures true\n{\n  lib.small(n)\n}\n", "small")
	wantCounterexample(t, rep, "", "the argument n fits in int8, the type of parameter n of lib.Small (lib/lib.go:3)")
	wantProved(t, goRun(t, lib, "fn small(n Int) Int\n  requires n >= -128 && n <= 127\n  ensures result == n\n{\n  lib.small(n)\n}\n", "small"))
	rep = goRun(t, lib, "fn byte(n Int) Int\n  requires n < 256\n  ensures true\n{\n  lib.byte(n)\n}\n", "byte")
	wantCounterexample(t, rep, "", "the argument n fits in uint8, the type of parameter n of lib.Byte (lib/lib.go:4)")
	if !strings.Contains(rep.Detail, "n = -") {
		t.Errorf("a negative number does not fit a uint8: %s", rep.Detail)
	}
}

// On a 32-bit target int and uint are 32 bits wide: a Whisker number past them
// does not fit.
func TestIntIsTheTargetsWidth(t *testing.T) {
	t.Parallel()
	files := map[string]string{"lib/lib.go": "package lib\n\nfunc Id(n uint) uint { return n }\n"}
	rep := goRunFiles(t, files, "386", "fn id(n UInt) UInt\n  ensures result == n\n{\n  lib.id(n)\n}\n", "id")
	wantCounterexample(t, rep, "", "the argument n fits in uint, the type of parameter n of lib.Id (lib/lib.go:3)")
	files = map[string]string{"lib/lib.go": "package lib\n\nfunc Id(n uint) uint { return n }\n"}
	wantProved(t, goRunFiles(t, files, "386", "fn id(n UInt) UInt\n  requires n < 4294967296u\n  ensures result == n\n{\n  lib.id(n)\n}\n", "id"))
}

// A conversion keeps the low bits, or extends the sign, as Go converts.
func TestGoConversionsTruncateAndExtend(t *testing.T) {
	t.Parallel()
	lib := "func Trunc(n int) int { return int(int8(n)) }\nfunc Widen(n int8) uint16 { return uint16(n) }\n"
	wantProved(t, goRun(t, lib, "fn trunc(n Int) Int\n  requires n == 300\n  ensures result == 44\n{\n  lib.trunc(n)\n}\n", "trunc"))
	wantProved(t, goRun(t, lib, "fn trunc(n Int) Int\n  ensures result >= -128 && result <= 127\n{\n  lib.trunc(n)\n}\n", "trunc"))
	wantProved(t, goRun(t, lib, "fn widen(n Int) Int\n  requires n == -1\n  ensures result == 65535\n{\n  lib.widen(n)\n}\n", "widen"))
}

// Several results are a tuple; named results start at zero and a bare return
// gives them.
func TestSeveralGoResultsAreATuple(t *testing.T) {
	t.Parallel()
	lib := "func MinMax(a, b int) (lo, hi int) {\n\tif a < b {\n\t\treturn a, b\n\t}\n\tlo, hi = b, a\n\treturn\n}\n" +
		"func Zero(a int) (n int, ok bool) {\n\tif a == 0 {\n\t\tok = true\n\t}\n\treturn\n}\n"
	wantProved(t, goRun(t, lib, "fn order(a Int, b Int) Bool\n  ensures result\n{\n  (lo, hi) := lib.minMax(a, b)\n  lo <= hi\n}\n", "order"))
	wantProved(t, goRun(t, lib, "fn zero(a Int) Bool\n  ensures result == (a == 0)\n{\n  (n, ok) := lib.zero(a)\n  ok && n == 0\n}\n", "zero"))
}

// A Go function that calls another, in another package of the module, is
// expanded with it, and both are named.
func TestAGoCalleeIsExpandedToo(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go":   "package lib\n\nimport \"example.com/app/calc\"\n\nfunc Quad(n int) int { return calc.Double(calc.Double(n)) }\n",
		"calc/calc.go": "package calc\n\nfunc Double(n int) int {\n\treturn n * 2\n}\n",
	}
	rep := goRunFiles(t, files, "amd64", "fn quad(n Int) Int\n  requires n > -1000 && n < 1000\n  ensures result == 4 * n\n{\n  lib.quad(n)\n}\n", "quad")
	wantProved(t, rep)
	if got := strings.Join(rep.ReadsGo, "; "); got != "lib.Quad (lib/lib.go:5); calc.Double (calc/calc.go:3)" {
		t.Errorf("reads %s", got)
	}
}

// A switch, variables assigned on some paths and not others, and a branch
// that falls through.
func TestGoControlFlowIsFollowed(t *testing.T) {
	t.Parallel()
	lib := "func Clamp(n int) int {\n\tswitch {\n\tcase n < 0:\n\t\treturn 0\n\tcase n > 100:\n\t\treturn 100\n\t}\n\treturn n\n}\n" +
		"func Abs(n int) int {\n\tx := n\n\tif x < 0 {\n\t\tx = -x\n\t}\n\treturn x\n}\n" +
		"func Grade(n int) int {\n\tswitch n {\n\tcase 1, 2:\n\t\treturn 10\n\tcase 3:\n\t\treturn 20\n\tdefault:\n\t\treturn 30\n\t}\n}\n"
	wantProved(t, goRun(t, lib, "fn clamp(n Int) Int\n  ensures result >= 0 && result <= 100\n{\n  lib.clamp(n)\n}\n", "clamp"))
	rep := goRun(t, lib, "fn abs(n Int) Int\n  ensures result >= 0\n{\n  lib.abs(n)\n}\n", "abs")
	wantCounterexample(t, rep, "n = -9223372036854775808", "ensures result >= 0")
	if strings.Join(rep.InGo, "; ") != "lib.Abs returned at lib/lib.go:17" {
		t.Errorf("in Go: %q", rep.InGo)
	}
	wantProved(t, goRun(t, lib, "fn grade(n Int) Int\n  requires n == 2\n  ensures result == 10\n{\n  lib.grade(n)\n}\n", "grade"))
}

// A planted wrong comparison is a counterexample through the return it took.
func TestAWrongComparisonInGoIsACounterexample(t *testing.T) {
	t.Parallel()
	lib := "func Max(a, b int) int {\n\tif a < b {\n\t\treturn a\n\t}\n\treturn b\n}\n"
	rep := goRun(t, lib, "fn biggest(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  lib.max(a, b)\n}\n", "biggest")
	if rep.Status != verify.Counterexample || len(rep.InGo) != 1 || !strings.HasPrefix(rep.InGo[0], "lib.Max returned at lib/lib.go:") {
		t.Fatalf("got %s (%s) %q", rep.Status, rep.Detail, rep.InGo)
	}
}

// Constants and iota are their values; bitwise operators are Go's.
func TestGoConstantsAndBitwiseOperators(t *testing.T) {
	t.Parallel()
	lib := "const (\n\tA = iota\n\tB\n\tC\n)\n\nconst Mask = 0xF0\n\nfunc Bits(n uint32) uint32 { return (n&Mask | C) ^ B &^ 0 }\n"
	wantProved(t, goRun(t, lib, "fn bits(n Int) Int\n  requires n == 255\n  ensures result == 243\n{\n  lib.bits(n)\n}\n", "bits"))
}

// Go calls that double at each level are refused past a bound, rather than
// written out.
func TestExpandingTooManyGoCallsIsRefused(t *testing.T) {
	t.Parallel()
	var lib strings.Builder
	lib.WriteString("func F0(n int) int { return n }\n")
	for i := 1; i <= 13; i++ {
		fmt.Fprintf(&lib, "func F%d(n int) int { return F%d(n) + F%d(n) }\n", i, i-1, i-1)
	}
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + lib.String()}, "amd64", "fn f(n Int) Int\n  ensures true\n{\n  lib.f13(n)\n}\n", "f")
	var u *verify.Unsupported
	if !errors.As(err, &u) || !strings.Contains(u.Reason, "calls Go functions more than 4096 times") {
		t.Fatalf("got %v", err)
	}
}

// A Go call in a function given to map is expanded there: what makes the Go
// function panic is an obligation at every element.
func TestAGoCallInALambdaIsExpanded(t *testing.T) {
	t.Parallel()
	lib := "func Div(a, b int) int {\n\treturn a / b\n}\n"
	rep := goRun(t, lib, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(x) { lib.div(100, x) })\n}\n", "f")
	wantCounterexample(t, rep, "", "the divisor at lib/lib.go:4 is not zero (in lib.Div)")
	wantProved(t, goRun(t, lib, "fn f(a Int, b Int) List[Int]\n  requires a > 0 && b > 0\n  ensures len(result) == 2\n{\n  map([a, b], fn(x) { lib.div(100, x) })\n}\n", "f"))
}

// A Go call in a contract is what the Go function does there too.
func TestAGoCallInAContractIsExpanded(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, addGo, "fn add(a Int, b Int) Int\n  requires a > -1000 && a < 1000 && b > -1000 && b < 1000\n  ensures result == lib.add(a, b)\n{\n  a + b\n}\n", "add"))
	// A callee whose contract calls Go is relied on through it.
	src := "fn add(a Int, b Int) Int\n  requires a > -1000 && a < 1000 && b > -1000 && b < 1000\n  ensures result == lib.add(a, b)\n{\n  a + b\n}\n" +
		"fn three() Int\n  ensures result == 3\n{\n  add(1, 2)\n}\n"
	wantProved(t, goRun(t, addGo, src, "three"))
}

// A counterexample that rests on the contract of a callee is confirmed by
// expanding the callee's body, Go call and all.
func TestACounterexampleThroughACalleeThatCallsGoIsConfirmed(t *testing.T) {
	t.Parallel()
	src := "fn twice(n Int) Int\n  requires n > -1000 && n < 1000\n  ensures result > n - 2000\n{\n  lib.add(n, n)\n}\n" +
		"fn four() Int\n  ensures result == 5\n{\n  twice(2)\n}\n"
	rep := goRun(t, addGo, src, "four")
	wantCounterexample(t, rep, "", "ensures result == 5")
}

// Every argument is evaluated before any is narrowed to its Go parameter, as
// a run does: a division by zero in a later argument stops the run before an
// earlier argument is found not to fit.
func TestArgumentsAreEvaluatedBeforeAnyIsNarrowed(t *testing.T) {
	t.Parallel()
	lib := "func F(a int8, b int) int {\n\treturn b\n}\n\nfunc Div(a, b int) int {\n\treturn a / b\n}\n"
	rep := goRun(t, lib, "fn f(n Int, m Int) Int\n  ensures true\n{\n  lib.f(n, lib.div(1, m))\n}\n", "f")
	wantCounterexample(t, rep, "", "the divisor at lib/lib.go:8 is not zero (in lib.Div)")
}

// A Go function that hands its result to itself again and again is written
// once per call, not once per use: the script stays small however deep the
// calls nest.
func TestNestedGoCallsDoNotGrowTheScript(t *testing.T) {
	t.Parallel()
	call := "n"
	for range 24 {
		call = "D(" + call + ")"
	}
	lib := "package lib\n\nfunc D(n int) int { return n + n }\n\nfunc F(n int) int { return " + call + " }\n"
	v, err := goTranslate(t, map[string]string{"lib/lib.go": lib}, "amd64", "fn f(n Int) Int\n  ensures true\n{\n  lib.f(n)\n}\n", "f")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range v.Obligations {
		if len(o.Script) > 200_000 {
			t.Fatalf("the script of %q is %d bytes", o.Description, len(o.Script))
		}
	}
}

// The Go return a counterexample names is the one its confirmed run goes
// through, not one the callee's contract only allows.
func TestTheGoReturnNamedIsTheConfirmedRuns(t *testing.T) {
	t.Parallel()
	lib := "func Mark(n int) int {\n\tif n == 0 {\n\t\treturn 10\n\t}\n\treturn 20\n}\n"
	src := "fn choose(n Int) Int\n  ensures result == 0 || result == 1\n{\n  1\n}\n" +
		"fn marked(n Int) Int\n  ensures result == 30\n{\n  lib.mark(choose(n))\n}\n"
	rep := goRun(t, lib, src, "marked")
	wantCounterexample(t, rep, "", "ensures result == 30")
	if strings.Join(rep.InGo, "; ") != "lib.Mark returned at lib/lib.go:7" {
		t.Errorf("in Go: %q", rep.InGo)
	}
}

// A counterexample the solver is asked for again, for dicts of finitely many
// keys, still names the Go return it goes through.
func TestARetriedCounterexampleNamesItsGoReturn(t *testing.T) {
	t.Parallel()
	lib := "func Id(n int) int {\n\treturn n\n}\n"
	rep := goRun(t, lib, "fn f(d Dict[Int], k String) Int\n  ensures get(d, k) == None\n{\n  lib.id(1)\n}\n", "f")
	wantCounterexample(t, rep, "", "ensures get(d, k) == None")
	if strings.Join(rep.InGo, "; ") != "lib.Id returned at lib/lib.go:4" {
		t.Errorf("in Go: %q", rep.InGo)
	}
}

// wantLimit wants the report unknown, for an input that passes a limit of the
// model where Go may not panic: a make longer than it allows, or a slice past
// the length within the capacity.
func wantLimit(t *testing.T, rep verify.Report, violates string) {
	t.Helper()
	if rep.Status != verify.Unknown || rep.Violates != violates || !strings.Contains(rep.Detail, "passes a limit of the model") {
		t.Errorf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
}

// The models of strings are of a 64-bit int: on a 32-bit target a call that
// gives or takes an int is not translated.
func TestAStdModelOfIntIsNotTranslatedOnA32BitTarget(t *testing.T) {
	t.Parallel()
	files := map[string]string{"lib/lib.go": "package lib\n\nimport \"strings\"\n\nfunc Find(s string) int { return strings.Index(s, \"b\") }\n"}
	_, err := goTranslate(t, files, "386", "fn find(s String) Int\n  requires s == \"ab\"\n  ensures result == 1\n{\n  lib.find(s)\n}\n", "find")
	if err == nil || !strings.Contains(err.Error(), "strings.Index is modeled for an int of 64 bits, and this target's int is of 32") {
		t.Fatalf("got %v", err)
	}
	// An int given to one is refused too.
	files = map[string]string{"lib/lib.go": "package lib\n\nimport \"strings\"\n\nfunc Twice(s string, n int) string { return strings.Repeat(s, n) }\n"}
	_, err = goTranslate(t, files, "386", "fn twice(s String, n Int) String\n  requires n == 2\n  ensures result == s + s\n{\n  lib.twice(s, n)\n}\n", "twice")
	if err == nil || !strings.Contains(err.Error(), "strings.Repeat is modeled for an int of 64 bits, and this target's int is of 32") {
		t.Fatalf("got %v", err)
	}
	files = map[string]string{"lib/lib.go": "package lib\n\nimport \"strings\"\n\nfunc Has(s string) bool { return strings.Contains(s, \"b\") }\n"}
	wantProved(t, goRunFiles(t, files, "386", "fn has(s String) Bool\n  requires s == \"ab\"\n  ensures result\n{\n  lib.has(s)\n}\n", "has"))
}

// Go panics on a Repeat longer than it can allocate, which takes no memory to
// ask for, so a count that large is not proved past, as of make.
func TestARepeatPastWhatMakeMayMakeIsNotProved(t *testing.T) {
	t.Parallel()
	const lib = "import \"strings\"\n\nfunc Long(n int) int {\n\t_ = strings.Repeat(\"a\", n)\n\treturn n\n}\n"
	for limit, want := range map[string]bool{"4294967296": true, "4294967297": false, "1125899906842624": false} {
		rep := goRun(t, lib, "fn long(n Int) Int\n  requires n >= 0 && n <= "+limit+"\n  ensures true\n{\n  lib.long(n)\n}\n", "long")
		if want {
			wantProved(t, rep)
		} else if rep.Status != verify.Unknown || !strings.Contains(rep.Detail, "passes a limit of the model") {
			t.Errorf("n <= %s: got %s (%s)", limit, rep.Status, rep.Detail)
		}
	}
}

// Where nothing is known of the string, whether its Repeat is short enough is
// asked in few steps: z3 took over a minute to look for one of millions of
// characters. Whatever may bound it has all the steps, which some proofs need.
func TestARepeatOfAnyStringIsAskedAboutBriefly(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\nimport \"strings\"\n\n" +
		"func Rep(s string, n uint8) int {\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n\n" +
		"func Path(s string, n uint8) int {\n\tk := len(s)\n\tif k > 100 {\n\t\treturn 1\n\t}\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n\n" +
		"func Count(s string, n uint8) int {\n\tk := 1\n\tif len(s) > 100 {\n\t\tk = 0\n\t}\n\t_ = strings.Repeat(s, k)\n\treturn 1\n}\n\n" +
		"func Read(s string, n uint8) int {\n\tif n > 0 && s[0] == 'a' {\n\t\t_ = strings.Repeat(\"b\", int(n))\n\t}\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n\n" +
		"func Trim(s string, n uint8) int {\n\t_ = strings.Repeat(strings.TrimSpace(s), int(n))\n\treturn 1\n}\n\n" +
		"func While(s string, n uint8) int {\n\tk := 0\n\tfor k < 10 && k < len(s) {\n\t\tk++\n\t}\n\tif k == 10 {\n\t\treturn 1\n\t}\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n\n" +
		"func For(s string, n uint8) int {\n\tc := 0\n\tfor i := 0; i < 20; i++ {\n\t\tif c < len(s) {\n\t\t\tc++\n\t\t}\n\t}\n\tif c == 20 {\n\t\treturn 1\n\t}\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n\n" +
		"func Twice(s string, n uint8) int {\n\t_ = strings.Repeat(s, int(n))\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n"
	for _, c := range []struct {
		fn, requires string
		brief        int
	}{
		{"rep", "true", 1},
		{"rep", "len(s) < 1000", 0},
		{"rep", "s == \"ab\"", 0},
		{"path", "true", 0},
		{"count", "true", 0},
		{"read", "true", 0},
		{"trim", "true", 0},
		{"while", "true", 0},
		{"for", "true", 0},
		// The first says the string is short enough for the second.
		{"twice", "true", 1},
	} {
		src := "fn f(s String, n Int) Int\n  requires n >= 0 && n < 256\n  requires " + c.requires + "\n  ensures result == 1\n{\n  lib." + c.fn + "(s, n)\n}\n"
		v, err := goTranslate(t, map[string]string{"lib/lib.go": lib}, "amd64", src, "f")
		if err != nil {
			t.Fatal(err)
		}
		brief := 0
		for _, o := range v.Obligations {
			if verify.Brief(o) {
				brief++
			}
		}
		if brief != c.brief {
			t.Errorf("%s, requires %s: %d questions are asked briefly, want %d", c.fn, c.requires, brief, c.brief)
		}
	}
}

// The proof needs more than UnboundedSteps.
func TestARepeatOfABoundedStringIsProved(t *testing.T) {
	t.Parallel()
	const lib = "import \"strings\"\n\nfunc Rep(s string, n uint8) int {\n\t_ = strings.Repeat(s, int(n))\n\treturn 1\n}\n"
	wantProved(t, goRun(t, lib, "fn f(s String, n Int) Int\n  requires n >= 0 && n < 256 && len(s) < 16000000\n  ensures result == 1\n{\n  lib.rep(s, n)\n}\n", "f"))
}

// Grow of a buffer that holds bytes makes under 2*len+3*n of them, so the
// count alone does not say whether Go panics. And where an int is 32 bits, a
// Grow within a page of the largest one panics too, as its size is rounded up
// to a whole page.
func TestAGrowPastWhatGoAllocatesIsNotProved(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\nimport (\n\t\"bytes\"\n\t\"strings\"\n)\n\n" +
		"func Held(n int) int {\n\tvar b bytes.Buffer\n\tb.WriteString(\"0123456789\")\n\tb.Grow(n)\n\treturn b.Len()\n}\n\n" +
		"func Fresh(n int) int {\n\tvar b strings.Builder\n\tb.Grow(n)\n\treturn b.Len()\n}\n"
	for _, c := range []struct {
		arch, fn, limit, result string
		proved                  bool
	}{
		{"386", "held", "1000", "10", true},
		// (2^31 - 8192 - 20) / 3 is 715825145.3.
		{"386", "held", "715825145", "10", true},
		{"386", "held", "715825146", "10", false},
		{"386", "held", "2147483647", "10", false},
		{"386", "fresh", "2147475456", "0", true},
		{"386", "fresh", "2147475457", "0", false},
		{"amd64", "held", "4294967296", "10", true},
		{"amd64", "fresh", "4294967296", "0", true},
	} {
		rep := goRunFiles(t, map[string]string{"lib/lib.go": lib}, c.arch,
			"fn "+c.fn+"(n Int) Int\n  requires n >= 0 && n <= "+c.limit+"\n  ensures result == "+c.result+"\n{\n  lib."+c.fn+"(n)\n}\n", c.fn)
		switch {
		case c.proved && rep.Status != verify.Proved:
			t.Errorf("%s %s n <= %s: got %s (%s)", c.arch, c.fn, c.limit, rep.Status, rep.Detail)
		case !c.proved && (rep.Status != verify.Unknown || !strings.Contains(rep.Detail, "passes a limit of the model")):
			t.Errorf("%s %s n <= %s: got %s (%s)", c.arch, c.fn, c.limit, rep.Status, rep.Detail)
		}
	}
}

// A 64-bit target asks no more of a Grow than its count: a buffer would have to
// hold close to 2^47 bytes for Go to panic there, which is outside the model.
func TestAGrowOfABufferHoldingAStringOfAnyLength(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const lib = "package lib\n\nimport \"bytes\"\n\n" +
		"func Add(s string, n int) int {\n\tvar b bytes.Buffer\n\tb.WriteString(s)\n\tb.Grow(n)\n\treturn 0\n}\n"
	for arch, proved := range map[string]bool{"amd64": true, "386": false} {
		v, err := goTranslate(t, map[string]string{"lib/lib.go": lib}, arch,
			"fn add(s String, n Int) Int\n  requires n >= 0 && n <= 100\n  ensures result == 0\n{\n  lib.add(s, n)\n}\n", "add")
		if err != nil {
			t.Fatal(err)
		}
		// z3 does not find a string of a gigabyte, so on 386 it gives up, and
		// is not given long to.
		rep, err := verify.Run(v, z3, verify.Limit{Steps: 500_000})
		if err != nil {
			t.Fatal(err)
		}
		if (rep.Status == verify.Proved) != proved {
			t.Errorf("%s: got %s (%s)", arch, rep.Status, rep.Detail)
		}
	}
}

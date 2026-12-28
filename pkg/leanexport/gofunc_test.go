package leanexport_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/whisker"
)

// exportGo exports a program that imports the package lib of a module
// example.com/app whose lib/lib.go holds libGo.
func exportGo(t *testing.T, libGo, src string) *leanexport.Result {
	t.Helper()
	return exportGoFiles(t, map[string]string{"lib/lib.go": "package lib\n\n" + libGo}, src)
}

// exportGoFiles writes the files into the module, beside main.wsk holding
// src after its import of lib, and has the Go packages read as export reads
// them.
func exportGoFiles(t *testing.T, files map[string]string, src string) *leanexport.Result {
	t.Helper()
	return exportGoFilesIn(t, nil, files, src)
}

// exportGoIn is exportGo with the compiler's Go commands started in env.
func exportGoIn(t *testing.T, env []string, libGo, src string) *leanexport.Result {
	t.Helper()
	return exportGoFilesIn(t, env, map[string]string{"lib/lib.go": "package lib\n\n" + libGo}, src)
}

func exportGoFilesIn(t *testing.T, env []string, files map[string]string, src string) *leanexport.Result {
	t.Helper()
	prog, info, cerrs := checkGoFilesIn(t, env, files, src)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	return leanexport.Export(prog, info, leanexport.Options{Theorems: true})
}

// notWritten answers why the function fn of src is not written: what the checker
// says of the program, or why it is left out.
func notWritten(t *testing.T, files map[string]string, src, fn string) string {
	t.Helper()
	prog, info, errs := checkGoFiles(t, files, src)
	if len(errs) > 0 {
		var all []string
		for _, e := range errs {
			all = append(all, e.Error())
		}
		return strings.Join(all, "\n")
	}
	return skippedFor(leanexport.Export(prog, info, leanexport.Options{Theorems: true}), fn)
}

// checkGoFiles writes the files into the module as exportGoFiles does, and
// checks the program as export checks it.
func checkGoFiles(t *testing.T, files map[string]string, src string) (*ast.Program, *checker.TypeInfo, []*checker.TypeError) {
	t.Helper()
	return checkGoFilesIn(t, nil, files, src)
}

func checkGoFilesIn(t *testing.T, env []string, files map[string]string, src string) (*ast.Program, *checker.TypeInfo, []*checker.TypeError) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root := t.TempDir()
	files["go.mod"] = "module example.com/app\n\ngo 1.27\n"
	files["main.wsk"] = "import go \"example.com/app/lib\"\n\n" + src
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "main.wsk")
	prog, perrs := whisker.Parse(files["main.wsk"], path)
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	c := compiler.New(nil)
	c.SetEnv(env)
	gp, release, err := c.GoPackages(prog, path)
	if err != nil {
		t.Fatalf("go packages: %v", err)
	}
	t.Cleanup(release)
	info, cerrs := checker.New(checker.WithGoPackages(gp), checker.WithGoMemberErrors()).Check(prog)
	return prog, info, cerrs
}

// wants fails the test unless the file holds every one of the texts, and
// nothing was skipped, and Lean takes the file.
func wants(t *testing.T, r *leanexport.Result, texts ...string) {
	t.Helper()
	if len(r.Skipped) > 0 {
		t.Errorf("skipped: %v", r.Skipped)
	}
	for _, s := range texts {
		if !strings.Contains(r.Source, s) {
			t.Errorf("no %q in:\n%s", s, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

// [13] leanAccepts has Lean check the file when lean is on the PATH: that it
// is well-typed, which is all a file of sorrys can be. With no lean, the
// check is left out, as it is where the tests run with no Lean.
func leanAccepts(t *testing.T, src string) {
	t.Helper()
	lean, err := leantest.LookLean()
	if err != nil {
		return
	}
	path := filepath.Join(t.TempDir(), "Export.lean")
	if err = os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	// A recursive definition is left for the proof to show it terminates
	// (the file says so): that is the one error Lean may give.
	out, err := exec.Command(lean, path).CombinedOutput()
	errs := strings.Count(string(out), "error:")
	if (err != nil && errs == 0) || errs != strings.Count(string(out), "error: fail to show termination") {
		t.Errorf("lean refuses the file:\n%s\n%s", out, src)
	}
}

// [2] A Go function is a definition named as Go names it, of Go's own widths;
// a Whisker Int handed to an int32 gives .error .overflow where it does not
// fit, a literal that fits is handed as it is, and what comes back is widened.
func TestAGoFunctionIsADefinitionOfItsOwnWidths(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Clamp(x, lo, hi int32) int32 {\n\tif x < lo {\n\t\treturn lo\n\t}\n\tif x > hi {\n\t\treturn hi\n\t}\n\treturn x\n}\n",
		"fn clamp(x Int) Int\n  requires x >= 0 && x < 1000\n  ensures result >= 10 && result <= 20\n{\n  lib.clamp(x, 10, 20)\n}\n")
	wants(t, r,
		"def lib.Clamp (x : Int32) (lo : Int32) (hi : Int32) : Int32 :=\n  if x < lo then\n    lo\n  else\n    if x > hi then\n      hi\n    else\n      x\n",
		"def clamp (x : Int) : Except Whisker.Defect Int := do\n  if x < -2 ^ 31 || x >= 2 ^ 31 then .error .overflow\n  pure (lib.Clamp (Int32.ofInt x) 10 20).toInt\n",
		"theorem clamp_ensures_1",
	)
	if !slices.Equal(r.Exported, []string{"lib.Clamp", "clamp"}) {
		t.Errorf("exported %v", r.Exported)
	}
	golden(t, "go_clamp", r.Source)
}

// [3] An assignment is a let, and an if whose branches run on is written with
// what follows it in each branch.
func TestAGoAssignmentIsALetAndAnIfRunsOnInEachBranch(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Abs(x int) int {\n\ty := x\n\tif y < 0 {\n\t\ty = -y\n\t}\n\treturn y + 1\n}\n",
		"fn abs(x Int) Int { lib.abs(x) }\n")
	wants(t, r,
		"def lib.Abs (x : Int64) : Int64 :=\n  let y : Int64 := x\n  if y < 0 then\n    let y : Int64 := -y\n    y + 1\n  else\n    y + 1\n",
		"def abs (x : Int) : Int := (lib.Abs (Int64.ofInt x)).toInt\n",
	)
}

// [4] Go functions that call each other come before those that call them,
// and recursive ones are flagged as Whisker's are.
func TestGoRecursionAndCallsBetweenGoFunctions(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Twice(i int) int { return Depth(i) * 2 }\n\nfunc Depth(i int) int {\n\tif i <= 0 {\n\t\treturn 0\n\t}\n\treturn Depth((i-1)/2) + 1\n}\n\nfunc Even(n uint8) bool {\n\tif n == 0 {\n\t\treturn true\n\t}\n\treturn Odd(n - 1)\n}\n\nfunc Odd(n uint8) bool {\n\tif n == 0 {\n\t\treturn false\n\t}\n\treturn Even(n - 1)\n}\n",
		"fn twice(i Int) Int { lib.twice(i) }\n\nfn even(n Int) Bool { lib.even(n) }\n")
	wants(t, r,
		"def lib.Depth (i : Int64) : Int64 :=\n  if i <= 0 then\n    0\n  else\n    lib.Depth ((i - 1) / 2) + 1\n",
		"def lib.Twice (i : Int64) : Int64 := lib.Depth i * 2\n",
		"mutual\ndef lib.Even (n : UInt8) : Bool :=",
		"lib.Odd (n - 1)",
		"def even (n : Int) : Except Whisker.Defect Bool := do\n  if n < 0 || n >= 2 ^ 8 then .error .overflow\n  pure (lib.Even (UInt8.ofNat n.toNat))\n",
		"Some functions are recursive",
	)
	if strings.Index(r.Source, "def lib.Depth") > strings.Index(r.Source, "def lib.Twice") {
		t.Errorf("Depth should come before Twice:\n%s", r.Source)
	}
}

// [5] Each width and signedness is Lean's type of it, a Go conversion keeps
// the low bits or extends the sign, and a uint64 is Whisker's UInt.
func TestGoWidthsAndConversions(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Low(x int64) uint8 { return uint8(x) }\n\nfunc Wide(x int8) uint64 { return uint64(x) }\n\nfunc Same(x uint16) int16 { return int16(x) }\n\nfunc Back(x uint32) uint32 { return uint32(uint64(x)) }\n\nfunc Big(x uint64) uint64 { return x + 1 }\n",
		"fn low(x Int) Int { lib.low(x) }\n\nfn wide(x Int) UInt { lib.wide(x) }\n\nfn same(x Int) Int { lib.same(x) }\n\nfn back(x Int) Int { lib.back(x) }\n\nfn big(x UInt) UInt { lib.big(x) }\n")
	wants(t, r,
		"def lib.Low (x : Int64) : UInt8 := UInt8.ofInt x.toInt\n",
		"def lib.Wide (x : Int8) : UInt64 := UInt64.ofInt x.toInt\n",
		"def lib.Same (x : UInt16) : Int16 := Int16.ofNat x.toNat\n",
		"def lib.Back (x : UInt32) : UInt32 := UInt32.ofNat (UInt64.ofNat x.toNat).toNat\n",
		"def low (x : Int) : Int := Int.ofNat (lib.Low (Int64.ofInt x)).toNat\n",
		"def wide (x : Int) : Except Whisker.Defect Nat := do\n  if x < -2 ^ 7 || x >= 2 ^ 7 then .error .overflow\n  pure (lib.Wide (Int8.ofInt x)).toNat\n",
		"def big (x : Nat) : Nat := (lib.Big (UInt64.ofNat x)).toNat\n",
	)
}

// [6] A shift by a count of the width or more is what Go makes of it, not
// Lean's count taken modulo the width. A negative count, a division by zero
// and a panic stop the function: each gives .error with what stopped it.
func TestGoShiftsDivisionAndPanic(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Shl(x int64, n uint) int64 { return x << n }\n\nfunc Shr(x int32, n int) int32 { return x >> n }\n\nfunc Ushr(x uint8, n uint8) uint8 { return x >> n }\n\nfunc Three(x int64) int64 { return x << 3 }\n\nfunc Div(a, b int) int {\n\tif a < 0 {\n\t\tpanic(\"negative\")\n\t}\n\treturn a / b % 7\n}\n",
		"fn shl(x Int, n UInt) Int { lib.shl(x, n) }\n\nfn shr(x Int, n Int) Int { lib.shr(x, n) }\n\nfn ushr(x Int, n Int) Int { lib.ushr(x, n) }\n\nfn three(x Int) Int { lib.three(x) }\n\nfn div(a Int, b Int) Int { lib.div(a, b) }\n")
	wants(t, r,
		"def lib.Shl (x : Int64) (n : UInt64) : Int64 := if n.toNat < 64 then x <<< Int64.ofNat n.toNat else 0\n",
		"def lib.Shr (x : Int32) (n : Int64) : Except Whisker.Defect Int32 := do\n  if n < 0 then .error .shift\n  pure (if n.toInt.toNat < 32 then x >>> Int32.ofNat n.toInt.toNat else if x < 0 then -1 else 0)\n",
		"def lib.Ushr (x : UInt8) (n : UInt8) : UInt8 := if n.toNat < 8 then x >>> UInt8.ofNat n.toNat else 0\n",
		"def lib.Three (x : Int64) : Int64 := x <<< 3\n",
		"def lib.Div (a : Int64) (b : Int64) : Except Whisker.Defect Int64 := do\n  if a < 0 then\n    .error .panic\n  else\n    if b == 0 then .error .divByZero\n    pure (a / b % 7)\n",
		"def div (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  let __v1 : Int64 ← lib.Div (Int64.ofInt a) (Int64.ofInt b)\n  pure __v1.toInt\n",
		"def shr (x : Int) (n : Int) : Except Whisker.Defect Int := do\n  if x < -2 ^ 31 || x >= 2 ^ 31 then .error .overflow\n  let __v1 : Int32 ← lib.Shr (Int32.ofInt x) (Int64.ofInt n)\n  pure __v1.toInt\n",
		"-- The Go functions are written as Go runs them",
	)
	if strings.Contains(r.Source, "Lean gives a value") || strings.Contains(r.Source, "panic!") {
		t.Errorf("a panic is given a value:\n%s", r.Source)
	}
}

// [8] A Go string is its bytes, Whisker.Bytes, as Whisker's is too (#195):
// literals, comparison, joining, and its length in bytes.
func TestGoStrings(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Greet(name string) string {\n\tif name == \"\" || len(name) > 10 {\n\t\treturn \"hi \\\"you\\\"\"\n\t}\n\treturn \"hi \" + name\n}\n\nfunc Before(a, b string) bool { return a < b && a != b || a >= b }\n",
		"fn greet(name String) String { lib.greet(name) }\n\nfn before(a String, b String) Bool { lib.before(a, b) }\n")
	wants(t, r,
		"def lib.Greet (name : Whisker.Bytes) : Whisker.Bytes :=\n  if name == ([] : Whisker.Bytes) || Int64.ofNat name.length > 10 then\n    ([104, 105, 32, 34, 121, 111, 117, 34] : Whisker.Bytes)\n  else\n    ([104, 105, 32] : Whisker.Bytes) ++ name\n",
		"def lib.Before (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a < b && a != b || a >= b\n",
		"def greet (name : Whisker.Bytes) : Whisker.Bytes := lib.Greet name\n",
	)
}

// [9] What is not written yet of a string, its runes, is left out, and says
// so.
func TestGoStringBytesAreLeftOut(t *testing.T) {
	t.Parallel()
	const onString, onInt = "fn f(x String) Int { lib.f(x) }\n", "fn f(x Int) Int { lib.f(x) }\n"
	for name, tc := range map[string]struct{ goSrc, wsk, why string }{
		"its runes":  {"func F(s string) int { return len([]rune(s)) }\n", onString, "the runes of a string"},
		"a range":    {"func F(s string) int { n := 0; for range s { n++ }; return n }\n", onString, "the runes of a string"},
		"from runes": {"func F(n int) int { return len(string([]rune{rune(n)})) }\n", onInt, "a string of runes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := exportGo(t, tc.goSrc, tc.wsk)
			if len(r.Skipped) != 2 || r.Skipped[0].Func != "lib.F" || !strings.Contains(r.Skipped[0].Reason, tc.why) ||
				r.Skipped[1].Func != "f" || !strings.Contains(r.Skipped[1].Reason, "it calls lib.F, which cannot be exported") {
				t.Errorf("skipped %v", r.Skipped)
			}
		})
	}
}

// [10] A Go struct of the module is a Lean structure of its fields, built and
// read as Go builds and reads it; Whisker reads its fields under the names it
// writes.
func TestGoStructs(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Point struct {\n\tX, Y int\n}\n\ntype Box struct {\n\tMin, Max Point\n\tName     string\n}\n\nfunc Origin() Point { return Point{} }\n\nfunc Shift(p Point, d int) Point { return Point{X: p.X + d, Y: p.Y} }\n\nfunc Width(b Box) int { return b.Max.X - b.Min.X }\n",
		"fn shift(p lib.Point, d Int) lib.Point { lib.shift(p, d) }\n\nfn width(b lib.Box) Int { lib.width(b) }\n\nfn sumOf(p lib.Point) Int { p.x + p.y }\n\nfn originX() Int { lib.origin().x }\n")
	wants(t, r,
		"structure lib.Point where\n  X : Int64\n  Y : Int64\n  deriving Repr, Inhabited, DecidableEq\n",
		"structure lib.Box where\n  Min : lib.Point\n  Max : lib.Point\n  Name : Whisker.Bytes\n  deriving Repr, Inhabited, DecidableEq\n",
		"def lib.Origin : lib.Point := { X := 0, Y := 0 : lib.Point }\n",
		"def lib.Shift (p : lib.Point) (d : Int64) : lib.Point := { X := p.X + d, Y := p.Y : lib.Point }\n",
		"def lib.Width (b : lib.Box) : Int64 := b.Max.X - b.Min.X\n",
		"def shift (p : lib.Point) (d : Int) : lib.Point := lib.Shift p (Int64.ofInt d)\n",
		"def width (b : lib.Box) : Int := (lib.Width b).toInt\n",
		"def sumOf (p : lib.Point) : Except Whisker.Defect Int := do\n  if p.X.toInt + p.Y.toInt < -2 ^ 63 || p.X.toInt + p.Y.toInt >= 2 ^ 63 then .error .overflow\n  pure (p.X.toInt + p.Y.toInt)\n",
		"def originX : Int := (lib.Origin).X.toInt\n",
	)
	if strings.Index(r.Source, "structure lib.Box") > strings.Index(r.Source, "def lib.Origin") ||
		strings.Index(r.Source, "structure lib.Point") > strings.Index(r.Source, "structure lib.Box") {
		t.Errorf("each structure should come before what uses it:\n%s", r.Source)
	}
}

// A struct is named by the name its package declares, as its functions are,
// not by the last part of the package's path.
func TestAGoStructIsNamedByItsPackagesName(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{
		"lib/lib.go": "package geom\n\ntype Point struct {\n\tX, Y int\n}\n\nfunc At(x int) Point { return Point{X: x} }\n",
	}, "fn f(x Int) Int { lib.at(x).x }\n")
	wants(t, r,
		"structure geom.Point where\n",
		"def geom.At (x : Int64) : geom.Point := { X := x, Y := 0 : geom.Point }\n",
	)
}

// A Go function a contract calls, and the body does not, is written too.
func TestAContractCallsAGoFunction(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Double(n int) int { return n + n }\n",
		"fn twice(n Int) Int\n  ensures result == lib.double(n)\n{\n  n * 2\n}\n")
	wants(t, r, "def lib.Double (n : Int64) : Int64 := n + n\n", "theorem twice_ensures_1", "(lib.Double (Int64.ofInt n)).toInt")
}

// A contract that reads a Go pointer stops where it is nil, as the program
// would: the clause is worked out in Except.
func TestAContractReadingAGoPointerCanStop(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal int\n}\n\ntype Box struct {\n\tPtr *Cell\n}\n\nfunc MakeBox(v int) Box { return Box{Ptr: &Cell{Val: v}} }\n",
		"fn mk(v Int) lib.Box { lib.makeBox(v) }\n\nfn k(b lib.Box) Int\n  ensures result == b.ptr.val\n{\n  0\n}\n")
	wants(t, r, "theorem k_ensures_1 (b : lib.Box) : ((if b.Ptr.isNone then .error .nil else pure (k b == b.Ptr.get!.Val.toInt)) : Except Whisker.Defect Bool) = .ok true := by sorry\n")
	if strings.Contains(r.Source, "taken not to be nil") {
		t.Errorf("a nil pointer is .error, not taken away:\n%s", r.Source)
	}
}

// A Go field widened to Whisker's Int is an application, which an argument
// holds in brackets.
func TestAWidenedGoFieldIsAnArgumentInBrackets(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal uint8\n}\n\nfunc Mk(v uint8) Cell { return Cell{Val: v} }\n",
		"fn id(x Int) Int { x }\n\nfn g(c lib.Cell) Int { id(c.val) }\n\nfn mk(v Int) lib.Cell { lib.mk(v) }\n")
	wants(t, r, "def g (c : lib.Cell) : Int := id (")
}

// Two Go packages of one name are not told apart in Lean: a call of either is
// left out, so that it cannot be written as a call of the other.
func TestTwoGoPackagesOfOneNameAreLeftOut(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{
		"lib/lib.go":       "package lib\n\nimport olib \"example.com/app/other/lib\"\n\nfunc F() int { return 1 }\n\nfunc G() int { return olib.F() }\n",
		"other/lib/lib.go": "package lib\n\nfunc F() int { return 2 }\n",
	}, "fn f() Int { lib.f() }\n\nfn g() Int { lib.g() }\n")
	if slices.Contains(r.Exported, "g") || strings.Contains(r.Source, "def lib.G") {
		t.Errorf("lib.G calls the other lib.F, and was written:\n%s", r.Source)
	}
}

// [11] A Go pointer is an Option: nil is none, &T{...} is some, and what it
// points at is read with get!, after .error .nil where it is nil, as Go panics
// there. A pointer Go hands to Whisker is the struct it points at, as the
// bridge holds it, and a nil one stops the function as verify asks it not to.
func TestGoPointers(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal int\n}\n\nfunc NewCell(v int) *Cell {\n\tif v < 0 {\n\t\treturn nil\n\t}\n\treturn &Cell{Val: v}\n}\n\nfunc ValOr(c *Cell, d int) int {\n\tif c == nil {\n\t\treturn d\n\t}\n\treturn c.Val\n}\n\nfunc Get(c *Cell) int { return c.Val }\n",
		"fn valOr(v Int, d Int) Int { lib.valOr(lib.newCell(v), d) }\n\nfn get(c lib.Cell) Int { lib.get(c) }\n\nfn made(v Int) Int { lib.newCell(v).val }\n")
	wants(t, r,
		"def lib.NewCell (v : Int64) : Option lib.Cell :=\n  if v < 0 then\n    none\n  else\n    some { Val := v : lib.Cell }\n",
		"def lib.ValOr (c : Option lib.Cell) (d : Int64) : Int64 :=\n  if c.isNone then\n    d\n  else\n    c.get!.Val\n",
		"def lib.Get (c : Option lib.Cell) : Except Whisker.Defect Int64 := do\n  if c.isNone then .error .nil\n  pure c.get!.Val\n",
		"def valOr (v : Int) (d : Int) : Except Whisker.Defect Int := do\n  if (lib.NewCell (Int64.ofInt v)).isNone then .error .nil\n  pure (lib.ValOr (some (lib.NewCell (Int64.ofInt v)).get!) (Int64.ofInt d)).toInt\n",
		"def get (c : lib.Cell) : Except Whisker.Defect Int := do\n  let __v1 : Int64 ← lib.Get (some c)\n  pure __v1.toInt\n",
		"def made (v : Int) : Except Whisker.Defect Int := do\n  if (lib.NewCell (Int64.ofInt v)).isNone then .error .nil\n  pure (lib.NewCell (Int64.ofInt v)).get!.Val.toInt\n",
	)
	if strings.Contains(r.Source, "taken not to be nil") {
		t.Errorf("a nil pointer is .error, not taken away:\n%s", r.Source)
	}
}

// A nil pointer or a negative shift count that a condition already rules out
// cannot stop the function: no check is written there, and a function with
// nothing else that can stop returns its value. A pointer assigned after the
// condition is checked again.
func TestAGoCheckThatAConditionSettlesIsLeftOut(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal int\n}\n\n"+
			"func ValOr(c *Cell, d int) int {\n\tif c == nil {\n\t\treturn d\n\t}\n\treturn c.Val\n}\n\n"+
			"func Pos(c *Cell) bool { return c != nil && c.Val > 0 }\n\n"+
			"func NilOr(c *Cell) bool { return c == nil || c.Val > 0 }\n\n"+
			"func ValIf(c *Cell, d int) int {\n\tif c != nil {\n\t\treturn c.Val\n\t}\n\treturn d\n}\n\n"+
			"func Shl(x int, n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn x << n\n}\n\n"+
			"func ShlPos(x int, n int) int {\n\tif n >= 0 {\n\t\treturn x << n\n\t}\n\treturn 0\n}\n\n"+
			"func Again(c *Cell, e *Cell) int {\n\tif c == nil {\n\t\treturn 0\n\t}\n\tc = e\n\treturn c.Val\n}\n\n"+
			"func Other(c *Cell, e *Cell) int {\n\tif c == nil {\n\t\treturn 0\n\t}\n\treturn e.Val\n}\n",
		"fn valOr(c lib.Cell, d Int) Int { lib.valOr(c, d) }\n\nfn pos(c lib.Cell) Bool { lib.pos(c) }\n\nfn nilOr(c lib.Cell) Bool { lib.nilOr(c) }\n\nfn valIf(c lib.Cell, d Int) Int { lib.valIf(c, d) }\n\nfn shl(x Int, n Int) Int { lib.shl(x, n) }\n\nfn shlPos(x Int, n Int) Int { lib.shlPos(x, n) }\n\nfn again(c lib.Cell, e lib.Cell) Int { lib.again(c, e) }\n\nfn other(c lib.Cell, e lib.Cell) Int { lib.other(c, e) }\n")
	wants(t, r,
		"def lib.ValOr (c : Option lib.Cell) (d : Int64) : Int64 :=\n  if c.isNone then\n    d\n  else\n    c.get!.Val\n",
		"def lib.Pos (c : Option lib.Cell) : Bool := !c.isNone && c.get!.Val > 0\n",
		"def lib.NilOr (c : Option lib.Cell) : Bool := c.isNone || c.get!.Val > 0\n",
		"def lib.ValIf (c : Option lib.Cell) (d : Int64) : Int64 :=\n  if !c.isNone then\n    c.get!.Val\n  else\n    d\n",
		"def lib.Shl (x : Int64) (n : Int64) : Int64 :=\n  if n < 0 then\n    0\n  else\n",
		"def lib.ShlPos (x : Int64) (n : Int64) : Int64 :=\n  if n >= 0 then\n",
		"def lib.Again (c : Option lib.Cell) (e : Option lib.Cell) : Except Whisker.Defect Int64 := do\n  if c.isNone then\n    pure 0\n  else\n    let c : Option lib.Cell := e\n    if c.isNone then .error .nil\n",
		"def lib.Other (c : Option lib.Cell) (e : Option lib.Cell) : Except Whisker.Defect Int64 := do\n  if c.isNone then\n    pure 0\n  else\n    if e.isNone then .error .nil\n",
		"def valOr (c : lib.Cell) (d : Int) : Int := (lib.ValOr (some c) (Int64.ofInt d)).toInt\n",
	)
}

// A name written in «guillemets», a word Lean reserves or a Go variable that
// hides another (c#2), loses what a condition settled of it when it is
// assigned, as a plain name does: the pointer is checked again.
func TestAQuotedGoNameAssignedIsCheckedAgain(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal int\n}\n\n"+
			"func F(match *Cell) int {\n\tif match == nil {\n\t\treturn 0\n\t}\n\tmatch = nil\n\treturn match.Val\n}\n\n"+
			"func G(c *Cell, e *Cell) int {\n\tif c == nil {\n\t\tc := e\n\t\tif c == nil {\n\t\t\treturn 0\n\t\t}\n\t\tc = nil\n\t\treturn c.Val\n\t}\n\treturn 1\n}\n",
		"fn f(c lib.Cell) Int { lib.f(c) }\n\nfn g(c lib.Cell, e lib.Cell) Int { lib.g(c, e) }\n")
	wants(t, r,
		"def lib.F («match» : Option lib.Cell) : Except Whisker.Defect Int64 := do\n",
		"    let «match» : Option lib.Cell := none\n    if «match».isNone then .error .nil\n    pure «match».get!.Val\n",
		"def lib.G (c : Option lib.Cell) (e : Option lib.Cell) : Except Whisker.Defect Int64 := do\n",
		"      let «c#2» : Option lib.Cell := none\n      if «c#2».isNone then .error .nil\n      pure «c#2».get!.Val\n",
	)
}

// A Go package called Defect would put its functions inside the defects, and
// one called rec would be the eliminator Lean declares of them: the defects
// take a name nothing else in the file has.
func TestTheDefectsHideNoGoPackage(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{"lib/lib.go": "package Defect\n\nfunc F(x, y int) int { return x / y }\n\nfunc G(x int) int { return rec(x) }\n\nfunc rec(x int) int { return x }\n"},
		"fn f(x Int, y Int) Int { lib.f(x, y) }\n\nfn g(x Int) Int { lib.g(x) }\n")
	wants(t, r,
		"\ninductive Defect_ where\n",
		"def Defect.F (x : Int64) (y : Int64) : Except Whisker.Defect_ Int64 := do\n",
		"def Defect.«rec» (x : Int64) : Int64 := x\n",
		"def f (x : Int) (y : Int) : Except Whisker.Defect_ Int := do\n",
	)
}

// [12] What is not written of Go leaves the Go function out and says why,
// and the function that calls it too; a Dict handed to a Go map leaves out
// the function that hands it.
func TestWhatGoCannotBeWrittenSaysWhy(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ goSrc, wsk, goWhy, fWhy string }{
		"a map handed from Whisker": {
			"func F(m map[string]int) int { return m[\"a\"] }\n",
			"fn f(m Dict[Int]) Int { lib.f(m) }\n", "", "a Dict is not handed to Go as a map"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := exportGo(t, tc.goSrc, tc.wsk)
			if !slices.Contains(r.Exported, "f") {
				var got []string
				for _, s := range r.Skipped {
					got = append(got, s.Func+": "+s.Reason)
				}
				all := strings.Join(got, "\n")
				goLeftOut := tc.goWhy == "" || (strings.Contains(all, "lib.F: ") && strings.Contains(all, tc.goWhy))
				if !goLeftOut || !strings.Contains(all, "f: ") || !strings.Contains(all, tc.fWhy) {
					t.Errorf("skipped:\n%s", all)
				}
				return
			}
			t.Errorf("f was exported:\n%s", r.Source)
		})
	}
}

// [7] Go's bitwise operators and bools.
func TestGoBitwiseAndBools(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Bits(a, b uint32) uint32 { return (a & b) | (a ^ b) | (a &^ b) | ^a }\n\nfunc Both(a, b bool) bool { return a && !b || a == b }\n",
		"fn bits(a Int, b Int) Int { lib.bits(a, b) }\n\nfn both(a Bool, b Bool) Bool { lib.both(a, b) }\n")
	wants(t, r,
		"def lib.Bits (a : UInt32) (b : UInt32) : UInt32 := (((a &&& b) ||| (a ^^^ b)) ||| (a &&& ~~~b)) ||| (~~~a)\n",
		"def lib.Both (a : Bool) (b : Bool) : Bool := a && !b || a == b\n",
		"def both (a : Bool) (b : Bool) : Bool := lib.Both a b\n",
	)
}

// A Go function that panics only on a nil pointer gives .error .nil there, and
// the file no longer says that a panic is given a value.
func TestAGoNilPointerIsAnError(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Cell struct {\n\tVal int\n}\n\nfunc Val(c *Cell) int { return (*c).Val + 1 }\n\nfunc Make(v int) *Cell { return &Cell{Val: v} }\n",
		"fn val(v Int) Int { lib.val(lib.make(v)) }\n")
	wants(t, r,
		"def lib.Val (c : Option lib.Cell) : Except Whisker.Defect Int64 := do\n  if c.isNone then .error .nil\n  pure (c.get!.Val + 1)\n",
		"def lib.Make (v : Int64) : Option lib.Cell := some { Val := v : lib.Cell }\n",
		"\nimport Whisker\n",
	)
	head, _, _ := strings.Cut(r.Source, "namespace")
	if strings.Contains(head, "gives a value") || strings.Contains(head, "Where Go panics") {
		t.Errorf("the note that a panic is given a value is still there:\n%s", head)
	}
}

// A Go function that cannot panic is written as before, returning its value.
func TestAGoFunctionThatCannotPanicIsWrittenAsBefore(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Div(a, b int) int {\n\tif b == 0 {\n\t\treturn 0\n\t}\n\treturn a / 2\n}\n",
		"fn div(a Int, b Int) Int { lib.div(a, b) }\n")
	wants(t, r,
		"def lib.Div (a : Int64) (b : Int64) : Int64 :=\n  if b == 0 then\n    0\n  else\n    a / 2\n",
		"def div (a : Int) (b : Int) : Int := (lib.Div (Int64.ofInt a) (Int64.ofInt b)).toInt\n",
	)
	if strings.Contains(r.Source, "Defect") {
		t.Errorf("nothing here can stop:\n%s", r.Source)
	}
}

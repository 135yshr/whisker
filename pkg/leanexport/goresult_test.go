package leanexport_test

import (
	"strings"
	"testing"
)

// goDiv is a Go function of a value and an error, with the sentinel errors it
// returns, and one that tells them apart.
const goDiv = "import \"errors\"\n\n" +
	"var (\n\tErrZero = errors.New(\"zero\")\n\tErrNeg  = errors.New(\"negative\")\n)\n\n" +
	"func Div(a, b int) (int, error) {\n\tif b == 0 {\n\t\treturn 0, ErrZero\n\t}\n\tif a < 0 {\n\t\treturn 0, ErrNeg\n\t}\n\treturn a / b, nil\n}\n\n" +
	"func IsZero(a, b int) bool {\n\t_, err := Div(a, b)\n\treturn err == ErrZero\n}\n"

// [AC1] A Go function of several results gives their product: a return the
// tuple of its values, named results start at zero and a bare return gives
// what they hold, a return of a call of as many results gives them, and an
// assignment of a call's results to several names takes the product apart,
// _ for a result not kept. Whisker reads the results as a tuple, each part
// as the bridge reads it.
func TestAGoFunctionOfSeveralResultsGivesTheirProduct(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func DivMod(a, b int) (q, r int) {\n\tif b == 0 {\n\t\treturn\n\t}\n\tq = a / b\n\tr = a % b\n\treturn\n}\n\n"+
			"func Swap(a, b int) (int, int) { return b, a }\n\n"+
			"func Pass(a, b int) (int, int) { return Swap(a, b) }\n\n"+
			"func Quot(a, b int) int {\n\tq, _ := DivMod(a, b)\n\treturn q\n}\n",
		"fn sum(a Int, b Int) Int {\n  (x, y) := lib.divMod(a, b)\n  x + y\n}\n\n"+
			"fn pass(a Int, b Int) Int {\n  (x, y) := lib.pass(a, b)\n  x - y\n}\n\n"+
			"fn quot(a Int, b Int) Int { lib.quot(a, b) }\n")
	wants(t, r,
		"def lib.DivMod (a : Int64) (b : Int64) : Except Whisker.Defect (Int64 × Int64) := do\n"+
			"  let q : Int64 := 0\n  let r : Int64 := 0\n  if b == 0 then\n    pure (q, r)\n  else\n",
		"    let q : Int64 := a / b\n",
		"    let r : Int64 := a % b\n    pure (q, r)\n",
		"def lib.Swap (a : Int64) (b : Int64) : Int64 × Int64 := (b, a)\n",
		"def lib.Pass (a : Int64) (b : Int64) : Int64 × Int64 := lib.Swap a b\n",
		"def lib.Quot (a : Int64) (b : Int64) : Except Whisker.Defect Int64 := do\n"+
			"  let __v1 : Int64 × Int64 ← lib.DivMod a b\n  let (q, _) : Int64 × Int64 := __v1\n  pure q\n",
		"  let (x, y) := (match lib.Pass (Int64.ofInt a) (Int64.ofInt b) with | (__v1, __v2) => (__v1.toInt, __v2.toInt))\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.DivMod 7 2", "Except.ok (3, 1)"},
		[2]string{"lib.DivMod 7 0", "Except.ok (0, 0)"},
		[2]string{"lib.Pass 1 2", "(2, 1)"},
		[2]string{"sum 7 2", "Except.ok 4"},
		[2]string{"pass 1 5", "Except.ok 4"},
		[2]string{"quot 9 4", "Except.ok 2"},
	)
}

// A name assigned twice in one assignment, x, x = f() or x, x = a, b, keeps
// what is assigned last, as in Go: the earlier place binds nothing, as Lean
// does not take a pattern that binds a name twice. A call written into an
// Except is taken apart the same way.
func TestANameAssignedTwiceKeepsTheLastValue(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Pair(a, b int) (int, int) { return a, b }\n\n"+
			"func QR(a, b int) (int, int) { return a / b, a % b }\n\n"+
			"func Last(a, b int) int {\n\tx := 0\n\tx, x = Pair(a, b)\n\treturn x\n}\n\n"+
			"func LastQR(a, b int) int {\n\tx := 0\n\tx, x = QR(a, b)\n\treturn x\n}\n\n"+
			"func LastOf(a, b int) int {\n\tx := 0\n\tx, x = a, b\n\treturn x\n}\n",
		"fn last(a Int, b Int) Int { lib.last(a, b) }\n\n"+
			"fn lastOf(a Int, b Int) Int { lib.lastOf(a, b) }\n\n"+
			"fn lastQR(a Int, b Int) Int { lib.lastQR(a, b) }\n")
	wants(t, r,
		"  let (_, x) : Int64 × Int64 := lib.Pair a b\n",
		"  let (_, x) : Int64 × Int64 := __v1\n",
		"  let x : Int64 := 0\n  let x : Int64 := b\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Last 1 2", "2"},
		[2]string{"lib.LastQR 7 2", "Except.ok 1"},
		[2]string{"lib.LastOf 1 2", "2"},
		[2]string{"last 3 4", "4"},
		[2]string{"lastOf 3 4", "4"},
		[2]string{"lastQR 9 4", "Except.ok 1"},
	)
}

// [AC2] An error is GoError, an inductive of nil and the sentinel errors the
// functions written can return, named as Go names them, declared once after
// the namespace; err == ErrX compares the constructors.
func TestAGoErrorIsNilOrASentinel(t *testing.T) {
	t.Parallel()
	r := exportGo(t, goDiv, "fn isZero(a Int, b Int) Bool { lib.isZero(a, b) }\n")
	wants(t, r,
		"inductive GoError where\n  | nil\n  | lib.ErrZero -- errors.New(\"zero\")\n  | lib.ErrNeg -- errors.New(\"negative\")\n  deriving Repr, Inhabited, DecidableEq\n",
		"def lib.Div (a : Int64) (b : Int64) : Except Whisker.Defect (Int64 × Whisker.GoError) := do\n"+
			"  if b == 0 then\n    pure (0, Whisker.GoError.lib.ErrZero)\n  else\n    if a < 0 then\n      pure (0, Whisker.GoError.lib.ErrNeg)\n",
		"      pure (a / b, Whisker.GoError.nil)\n",
		"  let (_, err) : Int64 × Whisker.GoError := __v1\n  pure (err == Whisker.GoError.lib.ErrZero)\n",
	)
	if strings.Count(r.Source, "inductive GoError") != 1 {
		t.Errorf("GoError is not declared once:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Div 7 0", "Except.ok (0, Whisker.GoError.lib.ErrZero)"},
		[2]string{"lib.Div (-7) 2", "Except.ok (0, Whisker.GoError.lib.ErrNeg)"},
		[2]string{"lib.Div 7 2", "Except.ok (3, Whisker.GoError.nil)"},
		[2]string{"isZero 1 0", "Except.ok true"},
		[2]string{"isZero (-1) 1", "Except.ok false"},
	)
}

// A Go function that gives only an error is a definition of GoError, and
// err != nil of what it gives compares it with GoError.nil.
func TestAGoFunctionOfOnlyAnErrorGivesAGoError(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import \"errors\"\n\nvar ErrZero = errors.New(\"zero\")\n\n"+
			"func Check(b int) error {\n\tif b == 0 {\n\t\treturn ErrZero\n\t}\n\treturn nil\n}\n\n"+
			"func Safe(a, b int) int {\n\tif err := Check(b); err != nil {\n\t\treturn 0\n\t}\n\treturn a / b\n}\n",
		"fn safe(a Int, b Int) Int { lib.safe(a, b) }\n")
	wants(t, r,
		"def lib.Check (b : Int64) : Whisker.GoError :=\n  if b == 0 then\n    Whisker.GoError.lib.ErrZero\n  else\n    Whisker.GoError.nil\n",
		"  let err : Whisker.GoError := lib.Check b\n  if err != Whisker.GoError.nil then\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"safe 7 0", "Except.ok 0"},
		[2]string{"safe 7 2", "Except.ok 3"},
	)
}

// A Whisker call of a Go function that gives only an error is the
// Result[Unit, error] the bridge makes of it: Ok of () where the error is nil
// and Err of it where it is not. A method that gives only an error, of a value
// receiver or a pointer receiver, gives Ok of the value it is called on.
func TestAWhiskerCallOfOnlyAnErrorIsAResultOfUnit(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import \"errors\"\n\nvar ErrZero = errors.New(\"zero\")\n\n"+
			"func Check(b int) error {\n\tif b == 0 {\n\t\treturn ErrZero\n\t}\n\treturn nil\n}\n\n"+
			"type Box struct {\n\tN int\n}\n\n"+
			"func New(n int) Box { return Box{N: n} }\n\n"+
			"func (b Box) Valid() error {\n\tif b.N == 0 {\n\t\treturn ErrZero\n\t}\n\treturn nil\n}\n\n"+
			"func (b *Box) Pos() error {\n\tif b.N <= 0 {\n\t\treturn ErrZero\n\t}\n\treturn nil\n}\n",
		"fn safe(a Int, b Int) Int {\n  match lib.check(b) {\n    Ok(u) => a\n    Err(e) => -1\n  }\n}\n\n"+
			"fn zero(b Int) Bool {\n  match lib.check(b) {\n    Ok(u) => false\n    Err(e) => e == lib.errZero\n  }\n}\n\n"+
			"fn valid(n Int) Int {\n  match lib.new(n).valid() {\n    Ok(x) => x.n\n    Err(e) => -1\n  }\n}\n\n"+
			"fn pos(n Int) Int {\n  match lib.new(n).pos() {\n    Ok(x) => x.n\n    Err(e) => -1\n  }\n}\n")
	wants(t, r,
		"(match lib.Check (Int64.ofInt b) with | Whisker.GoError.nil => Result.Ok () | __v1 => Result.Err __v1 : Result Unit Whisker.GoError)",
		"(match lib.Box.Valid (lib.New (Int64.ofInt n)) with | Whisker.GoError.nil => Result.Ok (lib.New (Int64.ofInt n)) | __v1 => Result.Err __v1 : Result lib.Box Whisker.GoError)",
	)
	for _, fn := range []string{"safe", "zero", "valid", "pos"} {
		if why := skippedFor(r, fn); why != "" {
			t.Errorf("%s is skipped: %s", fn, why)
		}
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"safe 7 2", "7"},
		[2]string{"safe 7 0", "-1"},
		[2]string{"zero 0", "true"},
		[2]string{"zero 3", "false"},
		[2]string{"valid 5", "5"},
		[2]string{"valid 0", "-1"},
		[2]string{"pos 3", "Except.ok 3"},
		[2]string{"pos (-3)", "Except.ok (-1)"},
	)
}

// A file with no Go error declares no GoError.
func TestNoGoErrorNoGoErrorType(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "func Swap(a, b int) (int, int) { return b, a }\n", "fn first(a Int, b Int) Int {\n  (x, _) := lib.swap(a, b)\n  x\n}\n")
	wants(t, r, "def lib.Swap")
	if strings.Contains(r.Source, "GoError") {
		t.Errorf("GoError is declared with no error:\n%s", r.Source)
	}
}

// [AC3] A Whisker match on a call of a value and an error reads the pair as
// the bridge converts it: Err of the error where it is not nil, Ok of the
// value otherwise, and e == pkg.errX or e != pkg.errX compares the error with
// the sentinel. What the bridge checks of the value (a pointer that is nil)
// stops the program only where the error is nil.
func TestAWhiskerMatchReadsAGoResultAsTheBridgeDoes(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		goDiv+"\ntype Cell struct {\n\tVal int\n}\n\n"+
			"func Find(n int) (*Cell, error) {\n\tif n < 0 {\n\t\treturn nil, ErrNeg\n\t}\n\treturn &Cell{Val: n}, nil\n}\n",
		"fn zero(a Int, b Int) Bool {\n  match lib.div(a, b) {\n    Ok(n) => false\n    Err(e) => e == lib.errZero\n  }\n}\n\n"+
			"fn notNeg(a Int, b Int) Bool {\n  match lib.div(a, b) {\n    Ok(n) => n >= 0\n    Err(e) => e != lib.errNeg\n  }\n}\n\n"+
			"fn found(n Int) Int {\n  match lib.find(n) {\n    Ok(c) => c.val\n    Err(e) => -1\n  }\n}\n")
	wants(t, r,
		"  let __v1 : Int64 × Whisker.GoError ← lib.Div (Int64.ofInt a) (Int64.ofInt b)\n"+
			"  pure (let __s := (match __v1 with | (__v2, Whisker.GoError.nil) => Result.Ok __v2.toInt | (_, __v3) => Result.Err __v3 : Result Int Whisker.GoError)\n",
		"  | Result.Err e => e == Whisker.GoError.lib.ErrZero)\n",
		"  | Result.Err e => e != Whisker.GoError.lib.ErrNeg)\n",
		"  let __v3 : Result lib.Cell Whisker.GoError ← do\n"+
			"    match lib.Find (Int64.ofInt n) with\n"+
			"    | (__v1, Whisker.GoError.nil) =>\n"+
			"      do\n        if __v1.isNone then .error .nil\n        pure (Result.Ok __v1.get!)\n"+
			"    | (_, __v2) => pure (Result.Err __v2)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"zero 1 0", "Except.ok true"},
		[2]string{"zero (-1) 1", "Except.ok false"},
		[2]string{"zero 4 2", "Except.ok false"},
		[2]string{"notNeg (-1) 1", "Except.ok false"},
		[2]string{"notNeg 1 0", "Except.ok true"},
		[2]string{"found 5", "Except.ok 5"},
		[2]string{"found (-5)", "Except.ok (-1)"},
	)
}

// [AC4] A method of a struct of the module, of a value receiver or a pointer
// receiver, is a definition that takes the receiver as its first parameter,
// named as Go names it; Whisker's p.twice() and Go's b.Twice() call it, a
// pointer receiver given the address of the value, `some`.
func TestAGoMethodTakesItsReceiverFirst(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Box struct {\n\tN int\n}\n\n"+
			"func (b Box) Twice() int { return b.N * 2 }\n\n"+
			"func (b *Box) Plus(d int) int { return b.N + d }\n\n"+
			"func New(n int) Box { return Box{N: n} }\n\n"+
			"func Both(n int) int {\n\tb := New(n)\n\treturn b.Twice() + b.Plus(1)\n}\n",
		"fn twice(n Int) Int { lib.new(n).twice() }\n\n"+
			"fn plus(n Int, d Int) Int { lib.new(n).plus(d) }\n\n"+
			"fn both(n Int) Int { lib.both(n) }\n")
	wants(t, r,
		"def lib.Box.Twice (b : lib.Box) : Int64 := b.N * 2\n",
		"def lib.Box.Plus (b : Option lib.Box) (d : Int64) : Except Whisker.Defect Int64 := do\n  if b.isNone then .error .nil\n  pure (b.get!.N + d)\n",
		"  let b : lib.Box := lib.New n\n  let __v1 : Int64 ← lib.Box.Plus (some b) 1\n  pure (lib.Box.Twice b + __v1)\n",
		"def twice (n : Int) : Int := (lib.Box.Twice (lib.New (Int64.ofInt n))).toInt\n",
		"  let __v1 : Int64 ← lib.Box.Plus (some (lib.New (Int64.ofInt n))) (Int64.ofInt d)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"twice 21", "42"},
		[2]string{"plus 2 3", "Except.ok 5"},
		[2]string{"both 4", "Except.ok 13"},
	)
}

// A method with a name Lean gives a structure itself is left out, and says
// why.
func TestAGoMethodNamedAsAStructureFieldOfLeanIsSkipped(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Box struct {\n\tN int\n}\n\nfunc (b Box) mk() int { return b.N }\n\nfunc (b Box) Get() int { return b.mk() }\n\nfunc New(n int) Box { return Box{N: n} }\n",
		"fn get(n Int) Int { lib.new(n).get() }\n")
	if why := skippedFor(r, "lib.Box.mk"); !strings.Contains(why, "the method mk has a name Lean gives a structure itself") {
		t.Errorf("lib.Box.mk: %q\n%v", why, r.Skipped)
	}
	if why := skippedFor(r, "get"); why == "" {
		t.Errorf("get is written:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

// A Go error that the program reads as its message, and a call of several
// values and an error, which verify does not read either, are left out with
// the reason.
func TestWhatIsNotWrittenOfAGoErrorSaysWhy(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		goDiv+"\nfunc Two(a int) (int, int, error) {\n\tif a < 0 {\n\t\treturn 0, 0, ErrNeg\n\t}\n\treturn a, a, nil\n}\n",
		"fn said(a Int, b Int) String {\n  match lib.div(a, b) {\n    Ok(n) => \"ok\"\n    Err(e) => \"failed: \" + e\n  }\n}\n\n"+
			"fn two(a Int) Bool {\n  match lib.two(a) {\n    Ok(p) => true\n    Err(e) => false\n  }\n}\n")
	for fn, want := range map[string]string{
		"said": "the Go error e is read as its message, which is not written yet",
		"two":  "only a call that gives one value and an error, or an error alone, is supported",
	} {
		if why := skippedFor(r, fn); !strings.Contains(why, want) {
			t.Errorf("%s: %q, want %q", fn, why, want)
		}
	}
	leanAccepts(t, r.Source)
}

// [AC6] An error made in a body (errors.New, fmt.Errorf), a wrapped error and
// an error type of the module are not read: the Go function is not pure, and
// the program does not check, with the reason verify gives.
func TestAGoErrorThatIsNotReadLeavesTheFunctionImpure(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ body, why string }{
		"errors.New in a body": {"return 0, errors.New(\"zero\")", "a call of errors.New, which is outside the module, is not read"},
		"fmt.Errorf":           {"return 0, fmt.Errorf(\"zero %d\", n)", "a call of fmt.Errorf, which is outside the module, is not read"},
		"a wrapped error":      {"return 0, fmt.Errorf(\"wrap: %w\", ErrZero)", "a call of fmt.Errorf, which is outside the module, is not read"},
		"an error type":        {"return 0, MyErr{Code: 1}", "an error of the type lib.MyErr is not read: an error type of the module is not read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib := "package lib\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nvar ErrZero = errors.New(\"zero\")\n\n" +
				"var _ = fmt.Sprint\n\ntype MyErr struct{ Code int }\n\nfunc (e MyErr) Error() string { return \"my\" }\n\n" +
				"func F(n int) (int, error) {\n\tif n == 0 {\n\t\t" + tc.body + "\n\t}\n\treturn n, nil\n}\n"
			_, _, cerrs := checkGoFiles(t, map[string]string{"lib/lib.go": lib},
				"fn f(n Int) Bool {\n  match lib.f(n) {\n    Ok(v) => true\n    Err(e) => false\n  }\n}\n")
			var all []string
			for _, e := range cerrs {
				all = append(all, e.Error())
			}
			if got := strings.Join(all, "\n"); !strings.Contains(got, "cannot call lib.f, which has side effects") || !strings.Contains(got, tc.why) {
				t.Errorf("check: %s", got)
			}
		})
	}
}

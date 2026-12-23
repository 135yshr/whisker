package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// orderRulesWsk is a domain model as a Go service would import it: a contract
// that verify proves, a Result with an error type of its own, a sum type, a
// record in and a tuple out, bindings that read each other, a generic helper,
// Unit results, and an effect fn and a print that stay behind.
const orderRulesWsk = `type Order struct {
  total Int
  count Int
}

type PasswordError struct {
  TooShort(min Int)
  NoDigit
}

type Shape struct {
  Circle(radius Int)
  Square(side Int)
  Dot
}

fn unitPrice(total Int, count Int) Int
  requires count > 0
  requires total >= 0
  ensures result <= total
{
  total / count
}

least := 4

passwordMin := least * 2

fn checkPassword(p String) Result[String, PasswordError] {
  if len(p) < passwordMin { Err(TooShort(passwordMin)) } else { Ok(p) }
}

fn pick[T](cond Bool, a T, b T) T {
  if cond { a } else { b }
}

fn clamp(n Int) Int { pick(n > 100, 100, pick(n < 0, 0, n)) }

fn validateCount(n Int) Result[Unit, String] {
  if n > 0 { Ok(()) } else { Err("count must be positive") }
}

fn mustBePositive(n Int) Unit
  requires n > 0
{
  ()
}

fn ticks(n Int) List[Unit] {
  if n > 0 { [(), ()] } else { [] }
}

fn shapeOf(n Int) Shape {
  if n > 10 { Circle(n) } else { if n > 0 { Square(n) } else { Dot } }
}

fn summary(o Order) (Int, String) {
  (o.total * 2, toString(o.count) + " items")
}

type Tree struct {
  Leaf
  Node(left Tree, value Int, right Tree)
}

fn total(t Tree) Int {
  match t {
    Leaf => 0,
    Node(l, v, r) => total(l) + v + total(r)
  }
}

fn firstBig(xs List[Int], limits Dict[Int]) Option[Int] {
  find(xs, fn(x) { x > unwrapOr(get(limits, "big"), 0) })
}

fn orZero(r Result[Int, String]) Int {
  match r {
    Ok(n) => n,
    Err(_) => 0
  }
}

fn half(n Int) Result[Int, String] {
  if n % 2 == 0 { Ok(n / 2) } else { Err("odd") }
}

fn make(n Int) List[Int] { [n, n] }

fn panic(s String) String { s + "!" }

effect fn shout(s String) {
  print(s)
}

print(clamp(7))
`

// shopTest is the Go service's own test, which imports the package.
const shopTest = `package shop_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"example.com/shop/rules"
	"github.com/135yshr/whisker/runtime/rt"
)

func TestUnitPriceIsCalledUnderItsUpperCasedName(t *testing.T) {
	t.Parallel()
	if got := rules.UnitPrice(10, 3); got != 3 {
		t.Errorf("UnitPrice(10, 3) = %d", got)
	}
}

func TestErrIsAnErrorThatHoldsTheValue(t *testing.T) {
	t.Parallel()
	_, err := rules.CheckPassword("short")
	if err == nil {
		t.Fatal("an Err should be a non-nil error")
	}
	var pe rules.PasswordError
	if !errors.As(err, &pe) || pe != (rules.TooShort{Min: 8}) {
		t.Errorf("errors.As gave %#v", pe)
	}
	var we *rules.Error[rules.PasswordError]
	if !errors.As(err, &we) || we.Value != (rules.TooShort{Min: 8}) {
		t.Errorf("errors.As gave %#v", we)
	}
	if err.Error() != "TooShort(8)" {
		t.Errorf("the error says %q", err.Error())
	}
	v, err := rules.CheckPassword("long enough")
	if err != nil || v != "long enough" {
		t.Errorf("an Ok should be the value and a nil error, got %q, %v", v, err)
	}
}

func TestAnErrThatIsNoSumTypeIsReadAsAnError(t *testing.T) {
	t.Parallel()
	_, err := rules.Half(3)
	var e *rules.Error[string]
	if !errors.As(err, &e) || e.Value != "odd" {
		t.Errorf("errors.As gave %#v from %v", e, err)
	}
	if v, err := rules.Half(4); err != nil || v != 2 {
		t.Errorf("Half(4) = %d, %v", v, err)
	}
}

func TestANameGoPredeclaresIsExported(t *testing.T) {
	t.Parallel()
	if got := rules.Make(3); len(got) != 2 || got[0] != 3 {
		t.Errorf("Make(3) = %v", got)
	}
	if got := rules.Panic("no"); got != "no!" {
		t.Errorf("Panic = %q", got)
	}
}

// Not parallel: reads the source position the runtime keeps in one process-wide variable, which every call into the package changes.
func TestABrokenRequiresPanicsWithADefect(t *testing.T) {
	defer func() {
		r := recover()
		d, ok := r.(*rt.Defect)
		if !ok {
			t.Fatalf("recovered %#v, not a *rt.Defect", r)
		}
		if !strings.Contains(d.Error(), "unitPrice requires count > 0") || !strings.Contains(d.Error(), "shop_test.go:") {
			t.Errorf("the defect says %q", d.Error())
		}
	}()
	rules.UnitPrice(10, 0)
	t.Fatal("a broken requires should panic")
}

func TestASumTypeIsTakenApartWithATypeSwitch(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]string{20: "circle 20", 5: "square 5", 0: "dot"} {
		var got string
		switch s := rules.ShapeOf(n).(type) {
		case rules.Circle:
			got = "circle " + itoa(s.Radius)
		case rules.Square:
			got = "square " + itoa(s.Side)
		case rules.Dot:
			got = "dot"
		default:
			t.Fatalf("ShapeOf(%d) is %T", n, s)
		}
		if got != want {
			t.Errorf("ShapeOf(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestARecordInATupleOut(t *testing.T) {
	t.Parallel()
	got := rules.Summary(rules.Order{Total: 21, Count: 3})
	if got.V0 != 42 || got.V1 != "3 items" {
		t.Errorf("Summary = %#v", got)
	}
}

func TestARecursiveSumTypeGoesIn(t *testing.T) {
	t.Parallel()
	tree := rules.Node{Left: rules.Leaf{}, Value: 3, Right: &rules.Node{Left: rules.Leaf{}, Value: 4, Right: rules.Leaf{}}}
	if got := rules.Total(tree); got != 7 {
		t.Errorf("Total = %d", got)
	}
}

func TestAListAndADictGoInAndAnOptionComesOut(t *testing.T) {
	t.Parallel()
	if got := rules.FirstBig([]int64{1, 5, 9}, map[string]int64{"big": 4}); got != (rules.Some[int64]{Value: 5}) {
		t.Errorf("FirstBig = %#v", got)
	}
	if got := rules.FirstBig(nil, nil); got != (rules.None[int64]{}) {
		t.Errorf("FirstBig of nothing = %#v", got)
	}
}

func TestAResultHandedInIsASumType(t *testing.T) {
	t.Parallel()
	if got := rules.OrZero(rules.Ok[int64, string]{Value: 3}); got != 3 {
		t.Errorf("OrZero(Ok(3)) = %d", got)
	}
	if got := rules.OrZero(rules.Err[int64, string]{Error: "no"}); got != 0 {
		t.Errorf("OrZero(Err) = %d", got)
	}
}

// Not parallel: reads the source position the runtime keeps in one process-wide variable, which every call into the package changes.
func TestAValueThatIsNoVariantIsADefect(t *testing.T) {
	defer func() {
		d, ok := recover().(*rt.Defect)
		if !ok {
			t.Fatal("a nil Tree should be a defect")
		}
		if !strings.Contains(d.Error(), "shop_test.go:") || !strings.Contains(d.Error(), "Tree") {
			t.Errorf("the defect should name the line of Go that made the call, got %q", d.Error())
		}
	}()
	rules.Total(nil)
}

func TestAGenericHelperIsCalledInsideThePackage(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]int64{150: 100, -3: 0, 42: 42} {
		if got := rules.Clamp(n); got != want {
			t.Errorf("Clamp(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestAResultOfUnitIsJustAnError(t *testing.T) {
	t.Parallel()
	var validate func(int64) error = rules.ValidateCount
	if err := validate(3); err != nil {
		t.Errorf("ValidateCount(3) = %v", err)
	}
	var e *rules.Error[string]
	if err := validate(0); !errors.As(err, &e) || e.Value != "count must be positive" {
		t.Errorf("ValidateCount(0) = %v", err)
	}
}

func TestAUnitResultIsNothing(t *testing.T) {
	t.Parallel()
	var check func(int64) = rules.MustBePositive
	check(3)
	defer func() {
		if _, ok := recover().(*rt.Defect); !ok {
			t.Error("a broken requires should panic with a *rt.Defect")
		}
	}()
	check(0)
	t.Fatal("a broken requires should panic")
}

func TestAUnitInAListIsAnEmptyStruct(t *testing.T) {
	t.Parallel()
	var got []struct{} = rules.Ticks(2)
	if len(got) != 2 || got[0] != (struct{}{}) {
		t.Errorf("Ticks(2) = %#v", got)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
`

// outsideShape tries to make a value of the sum type outside its package.
const outsideShape = `package outside

import "example.com/shop/rules"

type Fake struct{}

func (Fake) isShape() {}

var _ rules.Shape = Fake{}
`

// goIn runs the go command in dir, offline, against the working copy of the
// runtime.
func goIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// [E2E] A Go module imports the package written from a .wsk whose contract is
// proved, and its go test builds and calls the exported functions.
func TestExportGoPackageIsImportedByAGoModule(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mod := t.TempDir()
	writeGuardFile(t, mod, "go.mod", "module example.com/shop\n\ngo 1.27\n\nrequire github.com/135yshr/whisker v0.0.0\n\nreplace github.com/135yshr/whisker => "+strconv.Quote(root)+"\n")
	writeGuardFile(t, mod, "order-rules.wsk", orderRulesWsk)
	writeGuardFile(t, mod, "shop/shop_test.go", shopTest)
	wsk := filepath.Join(mod, "order-rules.wsk")

	if _, lookErr := exec.LookPath("z3"); lookErr == nil {
		var out, errBuf bytes.Buffer
		if code := runVerify(envOf(t), []string{wsk}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "proved: unitPrice") {
			t.Fatalf("the contract should be proved; verify said (code %d):\n%s%s", code, out.String(), errBuf.String())
		}
	}

	var out, errBuf bytes.Buffer
	if code := runExport([]string{"go", wsk, "-o", filepath.Join(mod, "rules"), "-package", "rules"}, &out, &errBuf); code != 0 {
		t.Fatalf("export go: code %d:\n%s", code, errBuf.String())
	}
	for _, want := range []string{"skipped: shout (", "skipped: pick (is generic", "skipped: the statement at line "} {
		if !strings.Contains(errBuf.String(), want) {
			t.Errorf("missing %q: the effect fn, the generic function and the print should be reported as not exported:\n%s", want, errBuf.String())
		}
	}

	got, err := goIn(t, mod, "test", "-count=1", "./...")
	if err != nil || !strings.Contains(got, "ok  \texample.com/shop/shop") {
		t.Fatalf("go test ./... in the module: %v\n%s", err, got)
	}

	writeGuardFile(t, mod, "outside/outside.go", outsideShape)
	got, err = goIn(t, mod, "build", "./outside")
	if err == nil || !strings.Contains(got, "isShape") {
		t.Errorf("a type outside the package should not satisfy rules.Shape; go build said (%v):\n%s", err, got)
	}
}

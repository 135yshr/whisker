package verify_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/checker"
	"github.com/135yshr/whisker-site/pkg/dialect"
	"github.com/135yshr/whisker-site/pkg/lexer"
	"github.com/135yshr/whisker-site/pkg/parser"
	"github.com/135yshr/whisker-site/pkg/verify"
	"github.com/135yshr/whisker-site/pkg/whisker"
)

// run translates a function and puts it to z3, as `whisker verify` does.
func run(t *testing.T, src, fn string) verify.Report {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	v, err := translateIn(t, src, fn)
	if err != nil {
		t.Fatalf("%s: %v", fn, err)
	}
	rep, err := verify.Run(v, z3, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// translateIn is translate with the program's dialect named, as the command
// does, so that a reason and a counterexample are in its words.
func translateIn(t *testing.T, src, fn string) (*verify.Verification, error) {
	t.Helper()
	var (
		prog *ast.Program
		errs []*parser.ParseError
		d    *dialect.Dialect
	)
	if strings.Contains(src, "fn ") {
		prog, errs = whisker.Parse(src, "p.wsk")
		d = dialect.Whisker
	} else {
		prog, errs = parser.New(lexer.New(src, "p.nyan").Tokens()).Parse()
	}
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.NewWithDialect(d).Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == fn {
			return verify.Translate(prog, info, f, verify.WithDialect(d))
		}
	}
	t.Fatalf("no function %s", fn)
	return nil, nil
}

const adtTypes = `type Point struct { x Int, y Int }
type Shape struct {
  Circle(r Int)
  Rect(w Int, h Int)
  Dot
}
`

func TestStructsAndSumTypesAreProved(t *testing.T) {
	cases := []struct {
		name, src, fn string
		want          verify.Status
	}{
		{"the field of a struct", adtTypes + `fn px(p Point) Int
  ensures result == p.x
{
  p.x
}
`, "px", verify.Proved},
		{"a wrong field is disproved", adtTypes + `fn px(p Point) Int
  ensures result == p.y
{
  p.x
}
`, "px", verify.Counterexample},
		{"a constructor and its field", adtTypes + `fn make(a Int, b Int) Point
  ensures result.x == a
  ensures result.y == b
{
  Point(a, b)
}
`, "make", verify.Proved},
		{"a record update keeps the other fields", adtTypes + `fn moveX(p Point, dx Int) Point
  requires dx >= 0 && dx < 1000 && p.x >= 0 && p.x < 1000
  ensures result.x == p.x + dx
  ensures result.y == p.y
{
  { p | x: p.x + dx }
}
`, "moveX", verify.Proved},
		{"a record update that drops a field is disproved", adtTypes + `fn moveX(p Point) Point
  ensures result.y == p.y
{
  Point(p.x, 0)
}
`, "moveX", verify.Counterexample},
		{"a match over a sum type", adtTypes + `fn size(s Shape) Int
  ensures result != 2
{
  match s {
    Circle(r) => 1,
    Rect(w, h) => 2,
    Dot => 0,
  }
}
`, "size", verify.Counterexample},
		{"a match over a sum type, proved", adtTypes + `fn area(s Shape) Int
  requires match s { Circle(r) => r >= 0 && r < 1000, Rect(w, h) => w >= 0 && w < 1000 && h >= 0 && h < 1000, Dot => true }
  ensures result >= 0
{
  match s {
    Circle(r) => r * r,
    Rect(w, h) => w * h,
    Dot => 0,
  }
}
`, "area", verify.Proved},
		{"a guard that is not enough", adtTypes + `fn area(s Shape) Int
  ensures result >= 0
{
  match s {
    Circle(r) => 0 - r,
    Rect(w, h) => 0,
    Dot => 0,
  }
}
`, "area", verify.Counterexample},
		{"an Option taken apart", `fn orZero(o Option[Int]) Int
  ensures result >= 0 || result < 0
  ensures match o { Some(x) => result == x, None => result == 0 }
{
  match o {
    Some(x) => x,
    None => 0,
  }
}
`, "orZero", verify.Proved},
		{"unwrapOr, as in the issue", `fn orZero(x Option[Int]) Int
  ensures result >= 0
{
  unwrapOr(x, 0) * 0
}
`, "orZero", verify.Proved},
		{"unwrapOr without the multiplication is disproved", `fn orZero(x Option[Int]) Int
  ensures result >= 0
{
  unwrapOr(x, 0)
}
`, "orZero", verify.Counterexample},
		{"an Option built from a branch", `fn safeDiv(a Int, b Int) Option[Int]
  ensures match result { Some(q) => b != 0, None => b == 0 }
{
  if b == 0 { None } else { Some(a / b) }
}
`, "safeDiv", verify.Counterexample}, // a / b overflows for the smallest Int and -1
		{"an Option built from a branch, with the overflow ruled out", `fn safeDiv(a Int, b Int) Option[Int]
  requires a > -9223372036854775807
  ensures match result { Some(q) => b != 0, None => b == 0 }
{
  if b == 0 { None } else { Some(a / b) }
}
`, "safeDiv", verify.Proved},
		{"a Result", `fn check(x Int) Result[Int, Bool]
  ensures match result { Ok(v) => v == x && x >= 0, Err(e) => x < 0 }
{
  if x < 0 { Err(true) } else { Ok(x) }
}
`, "check", verify.Proved},
		{"a Result that is wrong", `fn check(x Int) Result[Int, Bool]
  ensures match result { Ok(v) => v == x && x > 0, Err(e) => x < 0 }
{
  if x < 0 { Err(true) } else { Ok(x) }
}
`, "check", verify.Counterexample},
		{"unwrapOr of a Result", `fn orZero(r Result[Int, Bool]) Int
  ensures match r { Ok(v) => result == v, Err(e) => result == 0 }
{
  unwrapOr(r, 0)
}
`, "orZero", verify.Proved},
		{"a struct in a struct", `type Point struct { x Int, y Int }
type Line struct { from Point, to Point }
fn dx(l Line) Int
  requires l.to.x >= 0 && l.from.x >= 0 && l.to.x < 1000 && l.from.x < 1000
  ensures result == l.to.x - l.from.x
{
  l.to.x - l.from.x
}
`, "dx", verify.Proved},
		{"a list in a struct", `type Bag struct { items List[Int], n Int }
fn first(b Bag) Int
  ensures result == match b.items { [x, ..rest] => x, [] => b.n }
{
  match b.items {
    [x, ..rest] => x,
    [] => b.n,
  }
}
`, "first", verify.Proved},
		{"two structs are equal when their fields are", adtTypes + `fn same(p Point, q Point) Bool
  ensures result == (p.x == q.x && p.y == q.y)
{
  p == q
}
`, "same", verify.Proved},
		{"a callee over a struct is replaced by its contract", adtTypes + `fn origin() Point
  ensures result.x == 0
{
  Point(0, 5)
}
fn useIt(p Point) Int
  requires p.x == 0
  ensures result == 0
{
  origin().x
}
`, "useIt", verify.Proved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := run(t, tc.src, tc.fn)
			if rep.Status != tc.want {
				t.Errorf("status %v, want %v (%s, violates %q)", rep.Status, tc.want, rep.Detail, rep.Violates)
			}
		})
	}
}

// A counterexample shows a struct and a variant the way the program prints them.
func TestACounterexampleShowsStructsAndVariantsReadably(t *testing.T) {
	rep := run(t, adtTypes+`fn bad(p Point, s Shape, o Option[Int]) Int
  requires p.x == 3 && p.y == -4
  requires match s { Rect(w, h) => w == 5 && h == 6, Circle(r) => false, Dot => false }
  requires match o { Some(v) => v == 7, None => false }
  ensures false
{
  0
}
`, "bad")
	if rep.Status != verify.Counterexample {
		t.Fatalf("%v: %s", rep.Status, rep.Detail)
	}
	want := "p = Point{x: 3, y: -4}, s = Rect(5, 6), o = caught(7)"
	if !strings.Contains(rep.Detail, "p = Point{x: 3, y: -4}") || !strings.Contains(rep.Detail, "s = Rect(5, 6)") || !strings.Contains(rep.Detail, "o = ") {
		t.Errorf("counterexample %q, want something like %q", rep.Detail, want)
	}
}

func TestACounterexampleShowsNoneAndAnErr(t *testing.T) {
	rep := run(t, `fn bad(o Option[Int], r Result[Int, Bool]) Int
  requires match o { Some(v) => false, None => true }
  requires match r { Err(e) => e, Ok(v) => false }
  ensures false
{
  0
}
`, "bad")
	if rep.Status != verify.Counterexample {
		t.Fatalf("%v: %s", rep.Status, rep.Detail)
	}
	if !strings.Contains(rep.Detail, "o = None") || !strings.Contains(rep.Detail, "r = Err(true)") {
		t.Errorf("counterexample %q", rep.Detail)
	}
}

func TestATypeThatContainsItselfIsRefused(t *testing.T) {
	_, err := translateIn(t, `type Tree struct {
  Leaf
  Node(left Tree, v Int)
}
fn f(t Tree) Int
  ensures result >= 0
{
  1
}
`, "f")
	var u *verify.Unsupported
	if !errors.As(err, &u) {
		t.Fatalf("want Unsupported, got %v", err)
	}
	if !strings.Contains(u.Reason, "Tree") {
		t.Errorf("reason %q should name the type", u.Reason)
	}
}

func TestAFieldOfAnUnsupportedTypeIsRefusedWithTheField(t *testing.T) {
	_, err := translateIn(t, `type User struct { tags Dict[Int], age Int }
fn f(u User) Int
  ensures result >= 0
{
  1
}
`, "f")
	var u *verify.Unsupported
	if !errors.As(err, &u) {
		t.Fatalf("want Unsupported, got %v", err)
	}
	if !strings.Contains(u.Reason, "User") || !strings.Contains(u.Reason, "field tags") || !strings.Contains(u.Reason, "Dict[Int]") {
		t.Errorf("reason %q should name the type, the field and the type of it", u.Reason)
	}
}

func TestOptionOfADictIsRefused(t *testing.T) {
	_, err := translateIn(t, "fn r(o Option[Dict[Int]]) Int\n  ensures result >= 0\n{\n  1\n}\n", "r")
	var u *verify.Unsupported
	if !errors.As(err, &u) || !strings.Contains(u.Reason, "Option[Dict[Int]]") {
		t.Fatalf("got %v", err)
	}
}

// The same program in meow.
func TestMeowStructsAndOptions(t *testing.T) {
	src := `kitty Point { x: int, y: int }
meow px(p Point) int
  vow prey == p.x
{
  p.x
}
meow orZero(x hunt[int]) int
  vow prey >= 0
{
  peek (x) {
    caught(v) => v * 0,
    missed => 0,
  }
}
`
	for _, fn := range []string{"px", "orZero"} {
		rep := run(t, src, fn)
		if rep.Status != verify.Proved {
			t.Errorf("%s: %v %s", fn, rep.Status, rep.Detail)
		}
	}
}

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// deskGo keeps an interface in a field, which the constructor puts there.
const deskGo = `package desk

import (
	"context"
	"errors"
)

var ErrEmpty = errors.New("empty")

type Drawer interface {
	Take(ctx context.Context, n int) (int, error)
	Left() int
}

type Desk struct {
	drawer Drawer
	limit  int
}

func New(d Drawer, limit int) *Desk { return &Desk{drawer: d, limit: limit} }

func (d *Desk) Take(ctx context.Context, n int) (int, error) {
	if n > d.limit {
		return 0, nil
	}
	return d.drawer.Take(ctx, n)
}

func (d *Desk) Left() int { return d.left() }

func (d *Desk) left() int { return d.drawer.Left() }

func (d *Desk) Safe() int {
	if d.drawer == nil {
		return -1
	}
	return left(d.drawer)
}

func left(d Drawer) int { return d.Left() }

func (d *Desk) Limit() int { return d.limit }

// Order and Lazy call the drawer in Go's order, once through a method.
func (d *Desk) Order() int { return d.pull()*100 + d.left()*10 + d.pull() }

func (d *Desk) Lazy() bool { return d.pull() > 5 && d.pull() > 5 }

func (d *Desk) pull() int {
	n, _ := d.drawer.Take(context.Background(), 1)
	return n + d.drawer.Left()
}

func Read(d *Desk) int { return d.drawer.Left() }

func Empty(limit int) *Desk { return &Desk{limit: limit} }

type Fixed struct{}

func (Fixed) Take(context.Context, int) (int, error) { return 1, nil }

func (Fixed) Left() int { return 1 }

func Real(limit int) *Desk { return &Desk{drawer: Fixed{}, limit: limit} }

func ViaReal() int { return New(Fixed{}, 1).Left() }

func (d *Desk) Loop(n int) int {
	sum := 0
	for i := 0; i < n; i++ {
		sum += d.drawer.Left()
	}
	return sum
}

func (d *Desk) Swap() int {
	d.drawer = nil
	return 1
}

type Room struct{ desk *Desk }

func NewRoom(d *Desk) *Room { return &Room{desk: d} }

func (d *Desk) Room() int {
	r := Room{desk: d}
	return r.desk.limit
}

type Open struct {
	Name   string
	Drawer Drawer
}

func NewOpen(d Drawer, name string) Open { return Open{Name: name, Drawer: d} }

func (o Open) Left() int { return o.Drawer.Left() }
`

const deskModel = `import go "example.com/app/desk"

type Pens struct { left Int }

model desk.Drawer for Pens
  take = pensTake
  left = pensLeft

fn pensTake(p Pens, n Int) (Pens, Result[Int, error]) {
  if n >= 0 && n <= p.left { ({ p | left: p.left - n }, Ok(n)) } else { (p, Err(desk.errEmpty)) }
}

fn pensLeft(p Pens) (Pens, Int) { (p, p.left) }
`

func deskApp(t *testing.T, body string) string {
	t.Helper()
	path := goApp(t, deskModel+body)
	writeGuardFile(t, filepath.Dir(path), "desk/desk.go", deskGo)
	return path
}

// The struct a constructor made with the model is called with a state, which a
// proof follows through the calls; what is nil is not the model.
func TestVerifyReadsAModelInAFieldOfAStruct(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	out, errs, code := verifyIn(t, "-strict", deskApp(t, `
fn propTakeTakes(left Int) {
  (st, d) := desk.new(Pens(left), 10)
  (after, r) := d.take(st, 7)
  if left >= 7 {
    assertEq(r, Ok(7))
    assertEq(after, Pens(left - 7))
  } else {
    assertEq(r, Err(desk.errEmpty))
    assertEq(after, st)
  }
  (_, l) := d.left(after)
  assertEq(l, after.left)
}

fn propOverTheLimitTakesNothing(left Int, n Int) {
  (st, d) := desk.new(Pens(left), 10)
  (after, r) := d.take(st, 11)
  assertEq(r, Ok(0))
  assertEq(after, st)
}

fn propAFunctionReadsIt(left Int) {
  (st, d) := desk.new(Pens(left), 10)
  (_, l) := desk.read(d, st)
  assertEq(l, left)
  (_, s) := d.safe(st)
  assertEq(s, left)
  (_, m) := d.limit(st)
  assertEq(m, 10)
}

fn propAnOpenField(left Int) {
  (st, o) := desk.newOpen(Pens(left), "o")
  assertEq(o.name, "o")
  (_, l) := o.left(st)
  assertEq(l, left)
}

fn propInGosOrder(limit Int) {
  (st, d) := desk.new(Pens(5), limit)
  (after, r) := d.order(st)
  assertEq(r, 544)
  assertEq(after, Pens(3))
  (once, l) := d.lazy(st)
  assertEq(l, false)
  assertEq(once, Pens(4))
}

fn propNoDrawerIsSafe(limit Int) {
  d := desk.empty(limit)
  (st, l) := d.safe(Pens(3))
  assertEq(l, -1)
  assertEq(st, Pens(3))
}
`))
	for _, name := range []string{"propTakeTakes", "propOverTheLimitTakesNothing", "propAFunctionReadsIt", "propAnOpenField", "propInGosOrder", "propNoDrawerIsSafe"} {
		if !strings.Contains(out, "proved: property "+name) {
			t.Errorf("%s is not proved", name)
		}
	}
	if code != 0 || !strings.Contains(out, "rests on model: desk.Drawer for Pens (main.wsk:5)") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}

func TestVerifyRefutesThroughAModelInAField(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	out, errs, code := verifyIn(t, deskApp(t, `
fn propTakesAnything(left Int) {
  (st, d) := desk.new(Pens(left), 10)
  (_, r) := d.take(st, 7)
  assertEq(r, Ok(7))
}

fn propNoDrawerHasSome(limit Int) {
  (_, l) := desk.empty(limit).left(Pens(3))
  assertEq(l, 3)
}
`))
	for _, want := range []string{"counterexample: property propTakesAnything", "counterexample: property propNoDrawerHasSome", "the interface desk.Drawer that Left is called on at"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q", want)
		}
	}
	if code != 1 {
		t.Errorf("code %d", code)
	}
	if t.Failed() {
		t.Logf("%s\n%s", out, errs)
	}
}

// A proof is not made where the state would not follow the calls, or where the
// field may hold what is not the model.
func TestVerifyRefusesAModelInAFieldItCannotFollow(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	const made = "(st, d) := desk.new(Pens(1), 10)\n  "
	for _, tc := range []struct{ name, body, want string }{
		{"a loop", made + "(_, l) := d.loop(st, 1)\n  assertEq(l, 1)", "a call through an interface in a loop is not read"},
		{"a write to the field", made + "(_, l) := d.swap(st)\n  assertEq(1, 1)", "writing through a pointer to a struct that holds an interface that has a model is not read"},
		{"a real one in the struct", "(_, l) := desk.real(1).left(Pens(1))\n  assertEq(l, 1)", "holds a desk.Fixed, not the model of desk.Drawer"},
		{"a real one handed over in Go", "assertEq(desk.viaReal(), 1)", "not proved: property propIt (it calls desk.viaReal, Go that is not read"},
		{"a struct in a struct", made + "(_, r) := d.room(st)\n  assertEq(r, 10)", "not inside another value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, errs, code := verifyIn(t, "-strict", deskApp(t, "\nfn propIt(id String) {\n  "+tc.body+"\n}\n"))
			t.Logf("code %d\n%s\n%s", code, out, errs)
			if code == 0 && !strings.Contains(out, "not proved: property propIt") || strings.Contains(out, "\nproved: property propIt") || !strings.Contains(out, tc.want) {
				t.Errorf("want %q", tc.want)
			}
		})
	}
}

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

const ctxGo = `package bank

import "context"

type Counter interface {
	Add(ctx context.Context, n int) error
	Get(ctx context.Context) (int, error)
}

type Rate struct{ Per int }

func NewRate(n int) Rate { return Rate{Per: n} }

func (r Rate) Of(ctx context.Context, n int) int { return over(ctx, n, r.Per) }

func over(_ context.Context, n, d int) int { return n / d }

// Bump hands the context on, through a function of its own.
func Bump(ctx context.Context, c Counter, n int) (int, error) {
	if err := c.Add(ctx, n); err != nil {
		return 0, err
	}
	return get(ctx, c)
}

func get(ctx context.Context, c Counter) (int, error) { return c.Get(ctx) }

func Twice(ctx context.Context, n int) int { return over(ctx, n*4, 2) }
`

const ctxWsk = `import go "example.com/app/bank"

type Tally struct { total Int }

model bank.Counter for Tally
  add = tallyAdd
  get = tallyGet

fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) {
  ({ t | total: n }, Ok(()))
}

fn tallyGet(t Tally) (Tally, Result[Int, error]) {
  (t, Ok(t.total))
}

fn propBump(n Int) {
  (after, r) := bank.bump(Tally(0), n)
  assertEq(r, Ok(n))
  assertEq(after.total, n)
}

fn twice(n Int) Int
  requires n > -1000 && n < 1000
  ensures result == n * 2
{
  bank.twice(n)
}
`

// A context the Go function is given is handed on, to a method of a modeled
// interface and to a function of the module; a function that takes one and no
// interface is compared with Go, which is given one too.
func TestVerifyReadsGoThatHandsItsContextOn(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, ctxWsk)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go", ctxGo)
	out, errs, code := checkIn(t, path)
	for _, want := range []string{"proved: property propBump\n", "proved: twice\n", "rests on model: bank.Counter for Tally"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("want %q, code %d\n%s\n%s", want, code, out, errs)
		}
	}
}

// A method that takes a context after its receiver is compared too, and what
// breaks through it is confirmed by a run.
func TestVerifyFindsACounterexampleThroughAMethodThatTakesAContext(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/bank"

fn each(n Int, d Int) Int
  requires n >= 0 && n < 100 && d >= 0 && d < 10
  ensures result <= n
{
  bank.newRate(d).of(n)
}
`)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go", ctxGo)
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{"counterexample: each", "the divisor at bank/bank.go:16 is not zero", "confirmed by a run"} {
		if code == 0 || !strings.Contains(out, want) {
			t.Errorf("want %q, code %d\n%s\n%s", want, code, out, errs)
		}
	}
}

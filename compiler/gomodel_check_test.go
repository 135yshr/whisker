package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bankGo = `package bank

type Account struct{ Total int }

type Counter interface {
	Get() int
	Add(n int) error
}

type Log interface{ Note(s string) }

type Sink interface {
	Fail(err error)
}

type hidden int

type secret = int

type Public int

type Shown = hidden

type Nested interface {
	Get() int
	Skip([]hidden)
}

type InMap interface {
	Get() int
	Skip() map[string]*hidden
}

type InFunc interface {
	Get() int
	Skip(func(chan [2]hidden))
}

type InStruct interface {
	Get() int
	Skip(struct{ n int })
}

type Aliased interface {
	Get() int
	Skip(secret)
}

type Spelled interface {
	Get() int
	Skip([]Public, Shown)
}

func Bump(c Counter, n int) error { return c.Add(n) }

func Both(a Counter, b Counter) int { return a.Get() + b.Get() }
`

const bankModel = `import go "example.com/app/bank"

type Tally struct { total Int }

fn tallyGet(t Tally) (Tally, Int) { (t, t.total) }
fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) { ({ t | total: t.total + n }, Ok(())) }
`

// A model is held to the interface it names, and a call of a Go function that
// takes the interface to the model.
func TestModelIsCheckedAgainstTheInterface(t *testing.T) {
	t.Parallel()
	const good = "model bank.Counter for Tally\n  get = tallyGet\n  add = tallyAdd\n"
	cases := []struct{ name, src, want string }{
		{"good", good + "effect fn f() { (t, r) := bank.bump(Tally(0), 1)\n  print(t.total) }\n", ""},
		{"unknown interface", "model bank.Gauge for Tally\n  get = tallyGet\n", "model bank.Gauge: Go package \"example.com/app/bank\" has no member for Gauge"},
		{"not an interface", "model bank.Account for Tally\n  get = tallyGet\n", "model bank.Account: it is not an interface"},
		{"a function", "model bank.Bump for Tally\n  get = tallyGet\n", "model bank.Bump: bank.Bump is not an interface"},
		{"not from import go", "model shop.Counter for Tally\n  get = tallyGet\n", "model shop.Counter: shop is not a Go package imported with import go"},
		{"unknown method", "model bank.Counter for Tally\n  reset = tallyGet\n", "bank.Counter has no method reset"},
		{"method twice", "model bank.Counter for Tally\n  get = tallyGet\n  get = tallyGet\n", "get is listed twice"},
		{"model twice", good + good, "the interface already has a model"},
		{"no such function", "model bank.Counter for Tally\n  get = missing\n", "missing is not a function of this program"},
		{"parameters", "model bank.Counter for Tally\n  add = tallyGet\n", "add = tallyGet: tallyGet has to be fn(Tally, Int) (Tally, Result[Unit, error]), but it is fn(Tally) (Tally, Int)"},
		{"no state back", "fn bare(t Tally) Int { t.total }\nmodel bank.Counter for Tally\n  get = bare\n", "bare has to be fn(Tally) (Tally, Int), but it is fn(Tally) Int"},
		{"string for error", "fn texts(t Tally, n Int) (Tally, Result[Unit, String]) { (t, Ok(())) }\nmodel bank.Counter for Tally\n  add = texts\n", "texts has to be"},
		{"untyped", "fn loose(t) (Tally, Int) { (t, 1) }\nmodel bank.Counter for Tally\n  get = loose\n", "loose has to be"},
		{"effect", "effect fn loud(t Tally) (Tally, Int) { print(1)\n  (t, 1) }\nmodel bank.Counter for Tally\n  get = loud\n", "a model function must be pure"},
		{"takes an error", "fn fails(t Tally, e error) (Tally, Unit) { (t, ()) }\nmodel bank.Sink for Tally\n  fail = fails\n", "fail cannot be modeled: it takes an error"},
		{"hidden in a slice", "model bank.Nested for Tally\n  get = tallyGet\n", "its method Skip names the type hidden, which is not exported"},
		{"hidden in a map", "model bank.InMap for Tally\n  get = tallyGet\n", "its method Skip names the type hidden, which is not exported"},
		{"hidden in a func", "model bank.InFunc for Tally\n  get = tallyGet\n", "its method Skip names the type hidden, which is not exported"},
		{"hidden field", "model bank.InStruct for Tally\n  get = tallyGet\n", "its method Skip names the field n, which is not exported"},
		{"hidden alias", "model bank.Aliased for Tally\n  get = tallyGet\n", "its method Skip names the type secret, which is not exported"},
		{"exported names", "model bank.Spelled for Tally\n  get = tallyGet\n", ""},
		{"two modeled", good + "effect fn f() { x := bank.both(Tally(0), Tally(0))\n  print(1) }\n", "takes 2 interfaces that have a model"},
		{"held as a value", good + "effect fn f() { g := bank.bump\n  print(1) }\n", "bank.bump takes bank.Counter, which has a model, so it can only be called, not held as a value"},
		{"wrong state", good + "effect fn f() { x := bank.bump(3, 1)\n  print(1) }\n", "bank.bump argument 1: expected Tally, the state of the model of bank.Counter, but got Int"},
		{"pure caller of Go that is read", good + "fn f() Int { (t, r) := bank.bump(Tally(0), 1)\n  t.total }\n", ""},
		{"without a model", "effect fn f() { x := bank.bump(Tally(0), 1)\n  print(1) }\n", "Unknown type error"},
		{"string as Go error", good + "fn bad(t Tally, n Int) (Tally, Result[Unit, error]) { (t, Err(\"no\")) }\n", "expected (Tally, Result[Unit, error])"},
	}
	env := offlineGo(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "main.wsk")
			writeModTree(t, dir, map[string]string{
				"go.mod":       "module example.com/app\n\ngo 1.27\n",
				"bank/bank.go": bankGo,
				"main.wsk":     bankModel + tc.src,
			})
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = compilerIn(env).CompileToGo(string(src), path)
			switch {
			case tc.want == "" && err != nil:
				t.Fatal(err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("want an error with %q, got %v", tc.want, err)
			}
		})
	}
}

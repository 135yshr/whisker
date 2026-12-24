package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The svc module keeps its store in a field, as Go services do: one struct
// with only fields that are not exported, and one with one that is.
const svcGo = `package svc

import (
	"context"
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("not found")

type Repo interface {
	Get(ctx context.Context, id string) (string, error)
	Put(id, owner string) error
	Purge()
}

type Service struct {
	repo  Repo
	limit int
}

func NewService(r Repo, limit int) *Service { return &Service{repo: r, limit: limit} }

func TryService(r Repo, limit int) (*Service, error) {
	if limit < 0 {
		return nil, errors.New("no limit")
	}
	return &Service{repo: r, limit: limit}, nil
}

func (s *Service) Owner(ctx context.Context, id string) (string, error) { return s.repo.Get(ctx, id) }

func (s *Service) Claim(id, owner string) error { return s.repo.Put(id, owner) }

func (s *Service) Limit() int { return s.limit }

func (s *Service) First(id string) rune {
	o, _ := s.repo.Get(context.Background(), id)
	return []rune(o)[0]
}

func (s *Service) Wipe() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("recovered: %v", r)
		}
	}()
	s.repo.Purge()
	return nil
}

func (s *Service) Many(ids ...string) int { return len(ids) + s.limit }

func OwnerOf(s *Service, id string) (string, error) { return s.repo.Get(context.Background(), id) }

type ServicePtr *Service

func OwnerThrough(p ServicePtr, id string) (string, error) { return p.repo.Get(context.Background(), id) }

func All(s ...*Service) int { return len(s) }

func Same(a, b *Service) bool { return a == b }

func Move(s *Service, r Repo) error { return r.Put("a", "b") }

type real struct{}

func (real) Get(context.Context, string) (string, error) { return "real", nil }
func (real) Put(string, string) error                    { return nil }
func (real) Purge()                                      {}

func Real() *Service { return &Service{repo: real{}} }

func Empty() *Service { return &Service{limit: 7} }

type Open struct {
	Name string
	Repo Repo
}

func NewOpen(r Repo, name string) Open { return Open{Name: name, Repo: r} }

func (o Open) Owner(id string) (string, error) { return o.Repo.Get(context.Background(), id) }

type App struct{ svc *Service }

func NewApp(s *Service) *App { return &App{svc: s} }

func (a *App) Owner(id string) (string, error) { return a.svc.repo.Get(context.Background(), id) }

type Pair struct{ a, b Repo }

func NewPair() *Pair { return &Pair{} }

func (p *Pair) Two() int { return 2 }
`

const svcModel = `import go "example.com/app/svc"

type Shelf struct { owners Dict[String] }

model svc.Repo for Shelf
  get = shelfGet
  put = shelfPut

fn shelfGet(s Shelf, id String) (Shelf, Result[String, error]) {
  match get(s.owners, id) {
    Some(o) => (s, Ok(o)),
    None => (s, Err(svc.errNotFound))
  }
}

fn shelfPut(s Shelf, id String, owner String) (Shelf, Result[Unit, error]) {
  ({ s | owners: put(s.owners, id, owner) }, Ok(()))
}

`

func svcApp(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"svc/svc.go": svcGo,
		"main.wsk":   svcModel + body,
	})
	return filepath.Join(dir, "main.wsk")
}

// The state goes in after the struct that holds the interface and comes back
// beside the answer: a constructor, chained calls of methods, a function given
// the struct, a struct that Whisker reads, and calls at once on one value.
func TestModelInAFieldOfAStruct(t *testing.T) {
	t.Parallel()
	path := svcApp(t, `
(st, s) := svc.newService(Shelf({"a": "kim"}), 3)
(st1, r1) := s.owner(st, "a")
print(r1)
(st2, r2) := s.claim(st1, "b", "lee")
print(match r2 { Ok(_) => "claimed", Err(e) => "refused" })
(st3, r3) := s.owner(st2, "b")
print(r3)
print(st3.owners)
(_, old) := s.owner(st, "b")
print(old)
(_, n) := s.limit(st)
print(n)
(_, c) := s.first(st, "a")
print(c == 'k')
(_, f) := svc.ownerOf(s, st2, "b")
print(f)
(_, through) := svc.ownerThrough(s, st2, "b")
print(through)
(_, piped) := st2 |> s.owner("b")
print(piped)
(_, m) := s.many(st, "x", "y")
print(m)

(stT, tried) := svc.tryService(st, 1)
match tried {
  Ok(t) => {
    (_, r) := t.owner(stT, "a")
    print(r)
  },
  Err(e) => print(e)
}

(_, o) := svc.newOpen(st, "open")
print(o.name)
(_, ro) := o.owner(st2, "b")
print(ro)

e := svc.empty()
(same, l) := e.limit(st2)
print(l)
print(same.owners)

fn ask(i Int) String {
  id := toString(i)
  (_, r) := s.owner(Shelf({"k": "no"} |> put(id, "o" + id)), id)
  match r {
    Ok(x) => x,
    Err(e) => "lost"
  }
}
asked := range(1, 200) |> parMap(ask)
print(len(asked |> filter(fn(x) { x == "lost" })))
`)
	out, err := buildAndRunFile(t, offlineGo(t), path)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := `Ok(kim)
claimed
Ok(lee)
{a: kim, b: lee}
Err(not found)
3
true
Ok(lee)
Ok(lee)
Ok(lee)
5
Ok(kim)
open
Ok(lee)
7
{a: kim, b: lee}
0
`
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

// What has no state to give, or gives one to something that is not the model,
// ends the program, whatever Go recovers.
func TestModelInAFieldEndsTheProgram(t *testing.T) {
	t.Parallel()
	const made = "(st, s) := svc.newService(Shelf({\"a\": \"kim\"}), 3)\n"
	env := offlineGo(t)
	for _, tc := range []struct{ name, body, want string }{
		{"another implementation", "(_, r) := svc.real().owner(Shelf({}), \"a\")\n", "owner was given a state, but the field repo of svc.Service holds a svc.real, not the model of svc.Repo"},
		{"nil", "(_, r) := svc.empty().limit(Shelf({}))\n(_, c) := svc.empty().first(Shelf({}), \"a\")\n", "nil pointer dereference"},
		{"unlisted method", made + "(_, r) := s.wipe(st)\n", "Go called Purge of svc.Repo, which its model does not list"},
		{"a struct inside a struct", made + "(_, a) := svc.newApp(s, st)\nr := a.owner(\"a\")\n", "Go called the model function shelfGet outside a call that was given the state of the model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := buildAndRunFile(t, env, svcApp(t, tc.body+"print(\"went on\")\n"))
			if err == nil || !strings.Contains(out, tc.want) || strings.Contains(out, "went on") {
				t.Errorf("want %q, got %v\n%s", tc.want, err, out)
			}
		})
	}
}

// A call that leaves the state out, gives it another type or has two models is
// refused, as is a method held as a value.
func TestModelInAFieldIsChecked(t *testing.T) {
	t.Parallel()
	const made = "effect fn f() {\n  (st, s) := svc.newService(Shelf({}), 3)\n  "
	env := offlineGo(t)
	for _, tc := range []struct{ name, body, want string }{
		{"no state", made + "x := s.owner(\"a\")\n}\n", "s.owner expects 2 arguments but got 1; it is given a struct that holds svc.Repo, which has a model, so argument 1 is the state of the model, Shelf"},
		{"no state to a function", made + "x := svc.ownerOf(s, \"a\")\n}\n", "svc.ownerOf expects 3 arguments but got 2; it is given a struct that holds svc.Repo, which has a model, so argument 2 is the state of the model, Shelf"},
		{"no state to a function of a defined pointer", made + "x := svc.ownerThrough(s, \"a\")\n}\n", "argument 2 is the state of the model, Shelf"},
		{"wrong state", made + "x := s.owner(3, \"a\")\n}\n", "s.owner argument 1: expected Shelf, the state of the model of svc.Repo, but got Int"},
		{"wrong argument", made + "x := s.owner(st, 3)\n}\n", "Argument 2: expected String but got Int"},
		{"the state is given back", made + "x String := s.limit(st)\n}\n", "(Shelf, Int)"},
		{"two structs", made + "x := svc.same(s, st, s)\n}\n", "svc.same takes 2 interfaces that have a model, counting those in a field of a struct"},
		{"a struct and the interface", made + "x := svc.move(s, st)\n}\n", "svc.move takes 2 interfaces that have a model, counting those in a field of a struct"},
		{"two fields", "effect fn f() {\n  p := svc.newPair()\n  x := p.two()\n}\n", "p.two takes 2 interfaces that have a model, counting those in a field of a struct"},
		{"any number of structs", made + "x := svc.all(s)\n}\n", "svc.all takes any number of a struct that holds an interface that has a model"},
		{"a method as a value", made + "g := s.owner\n}\n", "s.owner is given a struct that holds svc.Repo, which has a model, so it can only be called, with the state of the model among its arguments, not named as a value or after a |>"},
		{"a method in a pipe", made + "x := st |> s.limit\n}\n", "s.limit is given a struct that holds svc.Repo"},
		{"a function as a value", made + "g := svc.ownerOf\n}\n", "svc.ownerOf is given a struct that holds svc.Repo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := svcApp(t, tc.body)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = compilerIn(env).CompileToGo(string(src), path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want an error with %q, got %v", tc.want, err)
			}
		})
	}
}

// Without a model of the interface the struct is what it always was.
func TestAStructWithAnInterfaceFieldAndNoModelIsCalledAsBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"svc/svc.go": svcGo,
		"main.wsk":   "import go \"example.com/app/svc\"\n\nprint(svc.real().owner(\"a\"))\nprint(svc.empty().limit())\n",
	})
	out, err := buildAndRunFile(t, offlineGo(t), filepath.Join(dir, "main.wsk"))
	if err != nil || out != "Ok(real)\n7\n" {
		t.Errorf("%v\n%s", err, out)
	}
}

package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// The shop module has an interface whose methods cover what the Go of a model
// has to write: a struct, a sentinel error, a named type, a slice, a context,
// several results, a rune and a type of another package.
const shopGo = `package shop

import (
	"context"
	"errors"
	"time"
)

type ID string

type Item struct{ Owner string }

func NewItem(owner string) Item { return Item{Owner: owner} }

var ErrNotFound = errors.New("not found")

type Store interface {
	Item(ctx context.Context, id ID) (Item, error)
	Tag(id ID, tags []string) error
	Initial(c rune) rune
	Sizes() (int, string)
	Wait(d time.Duration) time.Duration
	Purge() error
}

func Claim(s Store, user string, id ID) error {
	item, err := s.Item(context.Background(), id)
	if err != nil {
		return err
	}
	if item.Owner != user {
		return errors.New("not yours")
	}
	return s.Tag(id, []string{"claimed", user})
}

func Missing(err error) bool { return errors.Is(err, ErrNotFound) }

func Lookup(s Store, id ID) bool {
	_, err := s.Item(context.Background(), id)
	return errors.Is(err, ErrNotFound)
}

func Describe(s Store) (rune, string, time.Duration) {
	n, unit := s.Sizes()
	for range n {
		unit += "!"
	}
	return s.Initial('a'), unit, s.Wait(2)
}

func Wipe(s Store) error { return s.Purge() }
`

const shopModel = `import go "example.com/app/shop"
import go "time"

type Shelf struct {
  items Dict[shop.Item],
  tags Dict[List[String]]
}

model shop.Store for Shelf
  item = shelfItem
  tag = shelfTag
  initial = shelfInitial
  sizes = shelfSizes
  wait = shelfWait

fn shelfItem(s Shelf, id String) (Shelf, Result[shop.Item, error]) {
  match get(s.items, id) {
    Some(item) => (s, Ok(item)),
    None => (s, Err(shop.errNotFound))
  }
}

fn shelfTag(s Shelf, id String, tags List[String]) (Shelf, Result[Unit, error]) {
  ({ s | tags: put(s.tags, id, tags) }, Ok(()))
}

fn shelfInitial(s Shelf, c Rune) (Shelf, Rune) {
  (s, if c == 'a' { 'z' } else { c })
}

fn shelfSizes(s Shelf) (Shelf, (Int, String)) {
  (s, (2, "items"))
}

fn shelfWait(s Shelf, d Int) (Shelf, Int) {
  (s, d * 3)
}

shelf := Shelf({"a": shop.newItem("kim")}, {})
`

func shopApp(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"shop/shop.go": shopGo,
		"main.wsk":     shopModel + body,
	})
	return filepath.Join(dir, "main.wsk")
}

func TestModelImplementsAGoInterface(t *testing.T) {
	t.Parallel()
	path := shopApp(t, `
(claimed, ok) := shop.claim(shelf, "kim", "a")
print(ok)
print(claimed.tags)
(same, denied) := shop.claim(shelf, "lee", "a")
print(denied)
print(same.tags)
(_, gone) := shop.claim(shelf, "kim", "b")
match gone {
  Ok(_) => print("claimed"),
  Err(e) => print(shop.missing(e))
}
(_, found) := shop.lookup(shelf, "b")
print(found)
(_, described) := shop.describe(shelf)
print(described)

fn told() (Rune, String, time.Duration) {
  (_, r) := shop.describe(shelf)
  r
}

print(told())
`)
	out, err := buildAndRunFile(t, offlineGo(t), path)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "Ok(())\n{a: [claimed, kim]}\nErr(not yours)\n{}\ntrue\ntrue\n(z, items!!, 6)\n(z, items!!, 6)\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

// A method the model does not list ends the program, even where the Go
// function would answer an error for a panic of the code it calls.
func TestModelWithoutTheMethodGoCallsEndsTheProgram(t *testing.T) {
	t.Parallel()
	path := shopApp(t, "(_, r) := shop.wipe(shelf)\nprint(\"went on\")\n")
	out, err := buildAndRunFile(t, offlineGo(t), path)
	want := "Go called Purge of shop.Store, which its model does not list"
	if err == nil || !strings.Contains(out, want) || strings.Contains(out, "went on") {
		t.Fatalf("got %v\n%s", err, out)
	}
}

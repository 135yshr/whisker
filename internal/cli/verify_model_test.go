package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// mediaGo is a store reached through an interface. CHECK stands for what
// AddToList checks of the file before it adds it.
const mediaGo = `package media

import "errors"

type File struct{ Owner string }

func NewFile(owner string) File { return File{Owner: owner} }

var ErrNotFound = errors.New("not found")

var ErrNotYours = errors.New("not yours")

type Store interface {
	File(id string) (File, error)
	Add(list, fileID string) error
}

func AddToList(s Store, user, list, fileID string) error {
	f, err := s.File(fileID)
	if err != nil {
		return err
	}
	_, _ = f, user
	CHECK
	return add(s, list, fileID)
}

// add is handed the store on.
func add(s Store, list, fileID string) error { return s.Add(list, fileID) }

func Missing(s Store, id string) bool {
	_, err := s.File(id)
	return err == ErrNotFound
}
`

const mediaModel = `import go "example.com/app/media"

type Shelf struct {
  owners Dict[String],
  lists Dict[String]
}

model media.Store for Shelf
  file = shelfFile
  add = shelfAdd

fn shelfFile(s Shelf, id String) (Shelf, Result[media.File, error]) {
  match get(s.owners, id) {
    Some(owner) => (s, Ok(media.newFile(owner))),
    None => (s, Err(media.errNotFound))
  }
}

fn shelfAdd(s Shelf, list String, id String) (Shelf, Result[Unit, error]) {
  ({ s | lists: put(s.lists, list, id) }, Ok(()))
}
`

const mediaProp = `
fn propAddsOnlyOwnFile(owner String, user String, list String) {
  (after, r) := media.addToList(Shelf({"a": owner}, {}), user, list, "a")
  match r {
    Ok(_) => assertEq(owner, user),
    Err(_) => assertEq(get(after.lists, list), None)
  }
}
`

const ownerCheck = `if f.Owner != user {
		return ErrNotYours
	}`

const mediaModelLine = "rests on model: media.Store for Shelf (main.wsk:8); no implementation is checked against it"

// mediaApp is a module whose main.wsk models media.Store, with check in
// AddToList and body after the model.
func mediaApp(t *testing.T, check, body string) string {
	t.Helper()
	path := goApp(t, mediaModel+body)
	writeGuardFile(t, filepath.Dir(path), "media/media.go", strings.Replace(mediaGo, "CHECK", check, 1))
	return path
}

func TestVerifyFindsACounterexampleThroughAModel(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	out, errs, code := verifyIn(t, mediaApp(t, "", mediaProp))
	for _, want := range []string{
		"counterexample: property propAddsOnlyOwnFile",
		"breaks: assertEq(owner, user)",
		"confirmed by a run",
		"reads Go: media.AddToList",
		mediaModelLine,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q, code %d\n%s\n%s", want, code, out, errs)
		}
	}
}

func TestCheckPassesAProofThatRestsOnAModel(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// A contract through the model, a caller of its function, and what Go
	// reads of the error the model answers.
	body := mediaProp + `
fn added(owner String, user String) Bool
  ensures !result || owner == user
{
  (_, r) := media.addToList(Shelf({"a": owner}, {}), user, "l", "a")
  match r {
    Ok(_) => true,
    Err(_) => false
  }
}

fn both(owner String, user String) Bool
  ensures !result || owner == user
{
  added(owner, user)
}

fn propMissing(id String) {
  (_, gone) := media.missing(Shelf({"a": "kim"}, {}), id)
  assertEq(gone, id != "a")
}
`
	out, errs, code := checkIn(t, mediaApp(t, ownerCheck, body))
	if code != 0 {
		t.Fatalf("code %d\n%s\n%s", code, out, errs)
	}
	for _, name := range []string{"property propAddsOnlyOwnFile", "property propMissing", "added", "both", "shelfFile"} {
		if !strings.Contains(out, "proved: "+name+"\n") {
			t.Errorf("%s is not proved:\n%s", name, out)
		}
	}
	if got := strings.Count(out, mediaModelLine); got != 4 {
		t.Errorf("the model is named %d times, want 4:\n%s", got, out)
	}
}

func TestVerifyRefusesACallThroughAnInterfaceWithNoModel(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, `import go "example.com/app/bank"

fn read() Int
  ensures result == 0
{
  bank.read(bank.newZero())
}
`)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go", `package bank

type Counter interface{ Get() int }

type Zero struct{}

func (Zero) Get() int { return 0 }

func NewZero() Zero { return Zero{} }

func Read(c Counter) int { return c.Get() }
`)
	out, errs, code := verifyIn(t, path)
	if code == 0 || !strings.Contains(out+errs, "interfaces are not read") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}

// What a model does not say, and what the reader does not follow, is refused
// with its reason.
func TestVerifyRefusesWhatAModelDoesNotCover(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	goSrc := `package bank

type Counter interface {
	Add(n int) error
	Get() int
}

func Read(c Counter) int { return c.Get() }

func Loop(c Counter, n int) int {
	for range n {
		_ = c.Add(1)
	}
	return n
}

func Two(a, b Counter) error { return a.Add(1) }

func Both(c Counter) error { return Two(c, c) }
`
	path := goApp(t, `import go "example.com/app/bank"

type Tally struct { total Int }

model bank.Counter for Tally
  add = tallyAdd

fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) {
  ({ t | total: n }, Ok(()))
}

fn propUnlisted(t Tally) {
  (_, n) := bank.read(t)
  assertEq(n, 0)
}

fn propLoop(t Tally) {
  (_, n) := bank.loop(t, 2)
  assertEq(n, 2)
}

fn propTwo(t Tally) {
  (_, r) := bank.both(t)
  assertEq(r, Ok(()))
}
`)
	writeGuardFile(t, filepath.Dir(path), "bank/bank.go", goSrc)
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 1 {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
	for _, want := range []string{
		"Read calls Get of bank.Counter, which its model does not list",
		"a call through an interface in a loop is not read",
		"a function that takes two interfaces that have a model is not read",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q\n%s\n%s", want, out, errs)
		}
	}
}

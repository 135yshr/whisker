package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const storeWhisker = `type Event struct { owner String, title String }
type Store struct { events Dict[Event] }

`

// put is a store of the value under its key in the solver's array and remove a
// store of none, so what they do to each key is proved for every dict.
func TestVerifyProvesWhatPutAndRemoveDo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := `fn putSame(d Dict[Int], k String, v Int) Bool
  ensures result
{
  get(put(d, k, v), k) == Some(v)
}

fn putOther(d Dict[Int], k String, j String, v Int) Bool
  requires k != j
  ensures result
{
  get(put(d, k, v), j) == get(d, j)
}

fn removed(d Dict[Int], k String) Bool
  ensures result
{
  get(remove(d, k), k) == None
}

fn putAgain(d Dict[Int], k String, v Int) Bool
  ensures result
{
  get(put(remove(d, k), k, v), k) == Some(v)
}
`
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	for _, name := range []string{"putSame", "putOther", "removed", "putAgain"} {
		if code != 0 || !strings.Contains(out, "proved: "+name) {
			t.Errorf("%s: code %d:\n%s", name, code, out)
		}
	}
}

// The store of examples/store.wsk keeps the events of others, and the one that
// does not ask who the owner is does not.
func TestVerifyTheCalendarStore(t *testing.T) {
	t.Parallel()
	needZ3(t)
	b, err := os.ReadFile("../../examples/store.wsk")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	out, code := verifyFile(t, dialect.Whisker, src, "-strict")
	if code != 0 || !strings.Contains(out, "proved: othersKept") {
		t.Errorf("code %d:\n%s", code, out)
	}

	const checked = "Some(e) => if e.owner == actor { { s | events: remove(s.events, id) } } else { s },"
	if !strings.Contains(src, checked) {
		t.Fatalf("the owner check is not where the test looks for it:\n%s", src)
	}
	src = strings.Replace(src, checked, "Some(e) => { { s | events: remove(s.events, id) } },", 1)
	out, code = verifyFile(t, dialect.Whisker, src, "-strict")
	if code != 1 || !strings.Contains(out, "counterexample: othersKept (s = Store{events: {") || !strings.Contains(out, "Event{owner: ") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A counterexample over a record that holds a Dict is one a run of the function
// breaks too, and the record and its dict are printed as a program prints them.
func TestVerifyBreaksAContractOverARecordWithADict(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := storeWhisker + `fn untitled(s Store) Bool
  ensures result
{
  get(s.events, "a") == None
}
`
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, `counterexample: untitled (s = Store{events: {"a": Event{owner: `) || strings.Contains(out, "could not") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A property over a record with a Dict is proved, and a false one is broken.
func TestVerifyAPropertyOverARecordWithADict(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := storeWhisker + `fn propPut(s Store, k String, e Event) {
  assert(get(put(s.events, k, e), k) == Some(e))
}

fn propEmpty(s Store) {
  assert(get(s.events, "a") == None)
}
`
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, "proved: property propPut") || !strings.Contains(out, "counterexample: property propEmpty (s = Store{events: {") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// What the solver's arrays would answer and the program cannot do is refused,
// as is a value that is not of the type the dict holds. The reasons themselves
// are held in pkg/verify, which asks no solver; this is what the command says.
func TestVerifyRefusesWhatItCannotSayOfADict(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, c := range map[string]struct{ src, want string }{
		"records compared": {storeWhisker + "fn f(a Store, b Store) Bool\n  ensures result || !result\n{\n  a == b\n}\n", "comparing a Dict held in a value"},
		"another value":    {"fn f(d Dict[Int], u Dict[String]) Dict[Int]\n  ensures true\n{\n  put(d, \"a\", u[\"a\"])\n}\n", "is not of the type the dict holds"},
		"list of records":  {storeWhisker + "fn f(a List[Store]) Int\n  ensures result >= 0\n{\n  1\n}\n", "a list of values that hold a dict"},
		"dict of records":  {storeWhisker + "fn f(a Dict[Store]) Int\n  ensures result >= 0\n{\n  1\n}\n", "a dict of values that hold a dict"},
		"length":           {storeWhisker + "fn f(s Store) Int\n  ensures result >= 0\n{\n  len(s.events)\n}\n", "the length of a Dict"},
		"keys":             {storeWhisker + "fn f(s Store) List[String]\n  ensures result == result\n{\n  keys(s.events)\n}\n", "keys of a Dict"},
	} {
		out, _ := verifyFile(t, dialect.Whisker, c.src, "-no-try")
		if !strings.Contains(out, c.want) || strings.Contains(out, "proved: f") {
			t.Errorf("%s: want %q:\n%s", name, c.want, out)
		}
	}
}

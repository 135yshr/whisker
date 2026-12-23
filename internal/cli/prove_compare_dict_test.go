package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// The functions read and make dicts, with the keys the generators draw and
// with "", "a" and "é", so that a key is there, is not, and is put twice.
const dictsCompared = `type Event struct {
  actor String
  n Int
}

type Store struct {
  events Dict[Event]
}

fn found(d Dict[Int], k String) (Option[Int], Option[Int], Option[Int])
  ensures true
{
  (get(d, k), get(d, "a"), get(d, ""))
}

fn twice(d Dict[Int], k String, v Int, w Int) (Dict[Int], Option[Int])
  ensures true
{
  x := put(put(d, k, v), k, w)
  (x, get(x, k))
}

fn gone(d Dict[Int], k String) (Dict[Int], Option[Int], Dict[Int])
  ensures true
{
  x := remove(d, k)
  (x, get(x, k), remove(d, "a"))
}

fn fixed(d Dict[String], v String) Dict[String]
  ensures true
{
  put(remove(put(d, "", v), "é"), "a", v)
}

fn lit(v Int) Dict[Int]
  ensures true
{
  {"b": v, "": 1, "é": 2, "a": 3}
}

fn at(d Dict[Int]) Int
  ensures true
{
  d["a"]
}

fn keyed(k String) Int
  ensures true
{
  x := {"a": 1, "": 2, "é": 3}
  x[k]
}

fn nested(d Dict[Dict[Bool]], k String) Dict[Bool]
  ensures true
{
  d[k]
}

fn record(s Store, k String, e Event) (Store, Option[Event], Option[Event])
  ensures true
{
  t := { s | events: put(s.events, k, e) }
  (t, get(t.events, "a"), get(s.events, k))
}

fn all(ks List[String], d Dict[Int]) Dict[Int]
  ensures true
{
  fold(ks, d, fn(acc Dict[Int], k String) { put(acc, k, 1) })
}
`

// The model of get, put, remove, a literal and d[k] does what the program
// does on every input drawn: the dicts are compared entry by entry in the
// order of their keys, and a key that is not there stops both (#245).
func TestProveComparesDicts(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	ai, _ := countingAI("")
	withAI(t, ai)
	setenv(t, "WHISKER_PROP_COUNT", "100")
	_, errOut, _ := proveFile(t, dictsCompared, "-seed=7", "-tries=1", "-no-try")
	if strings.Contains(errOut, "differs from Go") {
		t.Fatalf("a model differs:\n%s", errOut)
	}
	for _, name := range []string{"found", "twice", "gone", "fixed", "lit", "«at»", "keyed", "nested", "record", "all"} {
		if !strings.Contains(errOut, " "+name+" on 100 inputs") {
			t.Fatalf("%s is not compared:\n%s", name, errOut)
		}
	}
}

// A wrong model of an operation on a dict is found: a put that does not
// replace, a remove that keeps the key, a d[k] that answers where the program
// stops, and a literal with another value.
func TestProveStopsOnAWrongModelOfADict(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for _, c := range []struct {
		name, fn, src, old, new, want string
	}{
		{
			"a put that does not replace", "twice",
			"fn twice(d Dict[Int], k String, v Int, w Int) Option[Int]\n  ensures true\n{\n  get(put(put(d, k, v), k, w), k)\n}\n",
			"Whisker.Dict.put (Whisker.Dict.put d k v) k w",
			"({ entries := (Whisker.Dict.put d k v).entries ++ [(k, w)] } : Whisker.Dict Int)",
			"Lean returns ",
		},
		{
			"a remove that keeps the key", "gone",
			"fn gone(d Dict[Int]) Dict[Int]\n  ensures true\n{\n  remove(d, \"a\")\n}\n",
			"Whisker.Dict.remove d ([97] : Whisker.Bytes)", "d",
			`"a": `,
		},
		{
			"an index that does not stop", "at",
			"fn at(d Dict[Int]) Int\n  ensures true\n{\n  d[\"a\"]\n}\n",
			"| none => .error .index", "| none => pure 0",
			"Go stops with .index (key \"a\" not found), Lean returns 0",
		},
		{
			"a literal with another value", "lit",
			"fn lit(v Int) Dict[Int]\n  ensures true\n{\n  {\"b\": v, \"é\": 2}\n}\n",
			"([195, 169] : Whisker.Bytes) 2", "([195, 169] : Whisker.Bytes) 3",
			`Go returns {"b": 0, "é": 2}, Lean returns {"b": 0, "é": 3}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ai, calls := countingAI("")
			withAI(t, ai)
			withPlant(t, replaced(t, c.old, c.new))
			setenv(t, "WHISKER_PROP_COUNT", "100")
			_, errOut, code := proveFile(t, c.src, "-seed=3")
			if code != 1 || *calls != 0 || !strings.Contains(errOut, "  differs from Go: "+c.fn+" (") || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut)
			}
		})
	}
}

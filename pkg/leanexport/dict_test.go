package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

const dictProgram = `type Event struct {
  actor String
  n Int
}

type Store struct {
  events Dict[Event]
}

fn record(s Store, k String, e Event) Store { { s | events: put(s.events, k, e) } }

fn erase(s Store, k String) Store { { s | events: remove(s.events, k) } }

fn find(s Store, k String) Option[Event] { get(s.events, k) }

fn at(d Dict[Int], k String) Int { d[k] }

fn bump(d Dict[Int], k String) Int { d[k] + 1 }

fn both(d Dict[Int]) Int { d["a"] * d["b"] }

fn neg(d Dict[Int]) Int {
  x := d["a"]
  -x
}

fn nested(d Dict[Dict[Int]]) Int { d["a"]["b"] }

fn joined(d Dict[String]) String { d["a"] + "!" }

fn lit() Dict[Int] { {"a": 1, "é": 2, "": 3} }

fn start() Dict[Int] { put({}, "a", 1) }

fn nothing() Dict[Int] { {} }

fn local(k String) Int {
  x := {"a": 1}
  x[k]
}

fn counted(d Dict[Int], w String) Dict[Int] { put(d, w, unwrapOr0(get(d, w)) + 1) }

fn unwrapOr0(o Option[Int]) Int {
  match o {
    Some(v) => v,
    None => 0
  }
}
`

// What is ordinary in a function that uses a dict is written as it is in any
// other: matches, lambdas, constructors and contracts.
func TestTheRestOfAFunctionWithADictIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `type Store struct { n Int, d Dict[Option[Int]] }

fn head(d Dict[Int], xs List[Int]) Int {
  match xs {
    [x, .._] => x + unwrap(get(d, "a")),
    _ => 0
  }
}

fn unwrap(o Option[Int]) Int {
  match o {
    Some(v) => v,
    None => 0
  }
}

fn pick(d Dict[Int]) Int {
  match d["a"] {
    0 => 1,
    _ => d["a"]
  }
}

fn unset(s Store, k String) Store { Store(s.n + 1, put(s.d, k, None)) }

fn each(d Dict[Int], ks List[String]) List[Option[Int]]
  ensures len(result) == len(ks)
{
  map(ks, fn(k String) { get(d, k) })
}

fn some(d Dict[Option[Int]], k String) Dict[Option[Int]] { put(d, k, Some(1)) }
`)
	if len(r.Exported) != 6 {
		t.Errorf("exported %v", r.Exported)
	}
}

// Dict[V] is Whisker.Dict V, of Whisker's Lean library, and get, put, remove,
// d[k] and a literal are its operations (#245).
func TestADictIsTheLibrarysDict(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, dictProgram,
		"structure Store where\n  events : Whisker.Dict Event\n  deriving Repr\n",
		"structure Event where\n  actor : Whisker.Bytes\n  n : Int\n  deriving Repr, DecidableEq\n",
		"def record (s : Store) (k : Whisker.Bytes) (e : Event) : Store := { s with events := Whisker.Dict.put s.events k e }\n",
		"def erase (s : Store) (k : Whisker.Bytes) : Store := { s with events := Whisker.Dict.remove s.events k }\n",
		"def find (s : Store) (k : Whisker.Bytes) : Option Event := Whisker.Dict.get s.events k\n",
		"def «at» (d : Whisker.Dict Int) (k : Whisker.Bytes) : Except Whisker.Defect Int := do\n  match Whisker.Dict.get d k with | some v => pure v | none => .error .index\n",
		"if __v1 + 1 < -2 ^ 63 || __v1 + 1 >= 2 ^ 63 then .error .overflow\n",
		"if __v1 * __v2 < -2 ^ 63 || __v1 * __v2 >= 2 ^ 63 then .error .overflow\n",
		"if x == -2 ^ 63 then .error .overflow\n",
		"Whisker.Dict.put (Whisker.Dict.put (Whisker.Dict.put (Whisker.Dict.empty : Whisker.Dict Int) ([97] : Whisker.Bytes) 1) ([195, 169] : Whisker.Bytes) 2) ([] : Whisker.Bytes) 3",
		"def start : Whisker.Dict Int := Whisker.Dict.put (Whisker.Dict.empty : Whisker.Dict Int) ([97] : Whisker.Bytes) 1\n",
		"def nothing : Whisker.Dict Int := Whisker.Dict.empty\n",
	)
	if len(r.Skipped) != 0 {
		t.Errorf("skipped: %v", r.Skipped)
	}
	leanAccepts(t, r.Source)
}

// A value read out of a dict has a type the checker does not say; a comparison
// of one is still a Bool, a tuple of one still its tuple, and a literal pattern
// of its own type still a pattern.
func TestWhatIsReadOutOfADictKeepsItsType(t *testing.T) {
	t.Parallel()
	r := export(t, `fn equal(d Dict[Int]) Bool { d["a"] == 1 }
fn below(d Dict[UInt]) Bool { d["a"] < 2u }
fn pair(d Dict[Int]) (Int, Int) { (d["a"], 1) }
fn nested(d Dict[Int]) (Int, (Int, Int)) { (1, (d["a"], 1)) }
fn first(d Dict[List[UInt]]) Int {
  match get(d, "a") {
    Some([0u]) => 1,
    _ => 0
  }
}
`, leanexport.Options{})
	if len(r.Skipped) != 0 || len(r.Exported) != 5 {
		t.Errorf("exported %v, skipped %v:\n%s", r.Exported, r.Skipped, r.Source)
	}
	leanAccepts(t, r.Source)
}

// What a Dict does not have in Lean, or what the checker does not tell apart
// and Lean does, skips the function with the reason: never a definition that
// does something else than the program.
func TestWhatADictDoesNotHaveInLeanIsSkippedWithWhy(t *testing.T) {
	t.Parallel()
	r := export(t, `type Store struct { d Dict[Int] }
type Deep struct { s List[Option[Store]] }

fn size(d Dict[Int]) Int { len(d) }
fn names(d Dict[Int]) List[String] { keys(d) }
fn same(d Dict[Int]) Bool { d == {} }
fn sameStore(a Store, b Store) Bool { a != b }
fn sameDeep(a Deep, b Deep) Bool { a == b }
fn sameOption(a Option[Dict[Int]]) Bool { a == None }
fn mixed(u Dict[UInt]) Dict[Int] { {"a": 1, "b": u["a"]} }
fn wrongLiteral(u Dict[UInt]) Int { take({"a": u["a"]}) }
fn take(d Dict[Int]) Int { 1 }
fn twice() Dict[Int] { {"a": 1, "a": 2} }
fn wrongPut(d Dict[Int], u Dict[String]) Dict[Int] { put(d, "k", u["a"]) }
fn floatPut(d Dict[Float], u Dict[Int]) Dict[Float] { put(d, "k", u["a"]) }
fn untyped(d Dict) Int { 1 }
fn uintPut(d Dict[Int], u Dict[UInt]) Dict[Int] { put(d, "k", u["a"]) }
fn inList(d Dict[List[UInt]]) Int {
  match d["a"] {
    [0] => 1,
    _ => 0
  }
}
fn inPair(d Dict[List[(UInt, Int)]]) Int {
  match d["a"] {
    [(0, 1)] => 1,
    _ => 0
  }
}
fn inOption(d Dict[UInt]) Int {
  match get(d, "a") {
    Some(0) => 1,
    _ => 0
  }
}
fn inSigned(d Dict[List[Int]]) Int {
  match get(d, "a") {
    Some([0u]) => 1,
    _ => 0
  }
}
fn runes(d Dict[Rune]) Int { 1 }
fn mixedSum(d Dict[Int]) Bool { d["a"] == 1u }
fn wrongReturn(d Dict[UInt]) Int { d["a"] }
fn wrongArg(d Dict[UInt]) Int { id(d["a"]) }
fn id(n Int) Int { n }
fn wrongList(d Dict[UInt], n Int) List[Int] { [n, d["a"]] }
fn wrongTuple(d Dict[UInt]) (Int, Int) { (d["a"], 1) }
fn wrongBinding(d Dict[UInt]) Int {
  x Int := d["a"]
  x
}
fn wrongArms(d Dict[UInt], b Bool) Int {
  x := match b {
    true => d["a"],
    false => id(1)
  }
  1
}
fn apart(d Dict[List[UInt]]) Int {
  match d["a"] {
    [x, .._] => id(x),
    _ => 0
  }
}
`, leanexport.Options{})
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.Func] = s.Reason
	}
	for name, want := range map[string]string{
		"size":         "len of a Dict",
		"names":        "keys of a Dict",
		"same":         "compares a Dict",
		"sameStore":    "compares a Dict",
		"sameDeep":     "compares a Dict",
		"sameOption":   "compares a Dict",
		"mixed":        "more than one type",
		"wrongLiteral": "Whisker.Dict Int",
		"twice":        "twice",
		"wrongPut":     "Int is wanted",
		"floatPut":     "Float is wanted",
		"untyped":      "value",
		"uintPut":      "Int is wanted",
		"inList":       "whose type is not known",
		"inPair":       "whose type is not known",
		"inOption":     "never matches",
		"inSigned":     "never matches",
		"runes":        "Rune",
		"mixedSum":     "not known to be of one type",
		"wrongReturn":  "Int is wanted",
		"wrongArg":     "Int is wanted",
		"wrongList":    "Int is wanted",
		"wrongTuple":   "Int × Int is wanted",
		"wrongBinding": "Int is wanted",
		"wrongArms":    "of one type",
		"apart":        "takes apart",
	} {
		if !strings.Contains(reasons[name], want) {
			t.Errorf("%s: reason %q should mention %q", name, reasons[name], want)
		}
	}
	for _, n := range r.Exported {
		if n != "take" && n != "id" {
			t.Errorf("%s is written:\n%s", n, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

// A dict is not handed to Go as a map, and a Go map does not come back as
// one.
func TestADictDoesNotCrossToGo(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{"lib/lib.go": "package lib\n\nfunc Size(m map[string]int) int { return len(m) }\n\nfunc Make(n int) map[string]int { return map[string]int{\"a\": n} }\n"},
		"fn size(d Dict[Int]) Int { lib.size(d) }\n\nfn make(n Int) Dict[Int] { lib.make(n) }\n")
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.Func] = s.Reason
	}
	for name, want := range map[string]string{"size": "Dict", "make": "Dict"} {
		if !strings.Contains(reasons[name], want) {
			t.Errorf("%s: reason %q should mention %q:\n%s", name, reasons[name], want, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

const storeTheorems = `type Event struct {
  actor String
  n Int
}

type Store struct {
  events Dict[Event]
}

fn erase(s Store, gone String, other String) Store
  requires gone != other
  ensures get(result.events, other) == get(s.events, other)
{
  { s | events: remove(s.events, gone) }
}

fn record(s Store, k String, e Event) Store
  ensures get(result.events, k) == Some(e)
{
  { s | events: put(s.events, k, e) }
}

fn next(d Dict[Int], k String) Int
  requires get(d, k) == Some(41)
  ensures result == 42
{
  d[k] + 1
}

fn propRemoved(d Dict[Int], k String) {
  assert(get(remove(d, k), k) == None)
}

fn propSame(d Dict[Int]) {
  assertEq(d, d)
}
`

// Theorems about a store are proved in Lean end to end with the tactic and the
// lemmas of the library, on its own axioms: deleting one actor's event leaves
// another key as it was.
func TestTheoremsAboutAStoreAreProved(t *testing.T) {
	t.Parallel()
	r := export(t, storeTheorems, withTheorems)
	skipped := map[string]string{}
	for _, s := range r.Skipped {
		skipped[s.Func] = s.Reason
	}
	if len(r.Theorems) != 4 || !strings.Contains(skipped["propSame"], "compares a Dict") {
		t.Fatalf("theorems %v, skipped %v:\n%s", r.Theorems, r.Skipped, r.Source)
	}
	for _, want := range []string{
		"(s_range : ∀ e ∈ s.events, e.actor.length < 2 ^ 63 ∧ (-2 ^ 63 ≤ e.n ∧ e.n < 2 ^ 63))",
		"(d_range : ∀ e ∈ d, -2 ^ 63 ≤ e ∧ e < 2 ^ 63)",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("no %q:\n%s", want, r.Source)
		}
	}
	proved := r.Source
	for _, p := range []struct{ name, proof string }{
		{"erase_ensures_1", "whisker [erase]"},
		{"record_ensures_1", "whisker [record]"},
		{"next_ensures_1", "have h := eq_of_beq h1; whisker [next, h]"},
		{"propRemoved_holds", "whisker"},
	} {
		i := strings.Index(proved, "theorem "+p.name+" ")
		if i < 0 {
			t.Fatalf("no theorem %s:\n%s", p.name, proved)
		}
		proved = proved[:i] + strings.Replace(proved[i:], "by sorry", "by "+p.proof, 1)
	}
	leanTakesWhole(t, proved)
	leanAxioms(t, proved, "Whisker.erase_ensures_1")
}

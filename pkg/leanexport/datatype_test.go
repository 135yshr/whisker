package leanexport_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// The policy of the guardrail (.claude/guardrail/guard.wsk): its types, and
// decide and strictest with their contracts.
const guardPolicy = `type Area struct {
  Source
  Generated
  Dependencies
  Release
  Guardrail
  Secret
  Outside
  Unresolved
}

type Command struct {
  Plain
  ForcePush
  PushToMain
  SkipHooks
  RewriteHistory
  DeleteTree
  AddDependency
  Publish
}

type Action struct {
  Write(area Area)
  Run(command Command)
}

type Verdict struct {
  Allow
  Ask
  Deny
}

fn decide(a Action) Verdict
  ensures result != Allow || a == Write(Source) || a == Run(Plain)
  ensures a != Write(Generated) || result == Deny
  ensures a != Write(Secret) || result == Deny
  ensures a != Write(Outside) || result == Deny
  ensures a != Run(ForcePush) || result == Deny
  ensures a != Run(PushToMain) || result == Deny
  ensures a != Run(SkipHooks) || result == Deny
  ensures a != Write(Guardrail) || result == Ask
  ensures a != Write(Dependencies) || result == Ask
  ensures a != Write(Release) || result == Ask
  ensures a != Write(Unresolved) || result == Ask
  ensures a != Run(AddDependency) || result == Ask
  ensures a != Run(RewriteHistory) || result == Ask
  ensures a != Run(DeleteTree) || result == Ask
  ensures a != Run(Publish) || result == Ask
{
  match a {
    Write(area) => match area {
      Source => Allow,
      Guardrail => Ask,
      Dependencies => Ask,
      Release => Ask,
      Unresolved => Ask,
      _ => Deny,
    },
    Run(command) => match command {
      Plain => Allow,
      AddDependency => Ask,
      RewriteHistory => Ask,
      DeleteTree => Ask,
      Publish => Ask,
      _ => Deny,
    },
  }
}

fn strictest(a Verdict, b Verdict) Verdict
  ensures !(a == Deny || b == Deny) || result == Deny
  ensures !(a == Ask || b == Ask) || result != Allow
  ensures result != Allow || (a == Allow && b == Allow)
  ensures result == a || result == b
{
  if a == Deny || b == Deny {
    Deny
  } else if a == Ask || b == Ask {
    Ask
  } else {
    Allow
  }
}
`

// skippedFor answers the reason a function was skipped for, or "".
func skippedFor(r *leanexport.Result, fn string) string {
	for _, s := range r.Skipped {
		if s.Func == fn {
			return s.Reason
		}
	}
	return ""
}

// A sum type of variants with no fields is an inductive of constructors with
// none, written ahead of the definitions, which derives DecidableEq.
func TestASumOfNamesIsAnInductive(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "type Verdict struct { Allow, Ask, Deny }\n\nfn ask(v Verdict) Bool { v == Ask }\n",
		"inductive Verdict where\n  | Allow\n  | Ask\n  | Deny\n  deriving Repr, DecidableEq\n",
		"def ask (v : Verdict) : Bool := v == Verdict.Ask\n",
	)
	if strings.Index(r.Source, "inductive Verdict") > strings.Index(r.Source, "def ask") {
		t.Errorf("the type is declared ahead of the definitions:\n%s", r.Source)
	}
}

// A struct is a structure of its fields: a field read is its projection, a
// record update Lean's `with`, and a constructor call the structure's mk.
func TestAStructIsAStructure(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Point struct {
  x Int
  y Int
}

fn moved(p Point) Point { { p | x: 1 } }

fn sum(p Point) Bool { p.x == p.y }

fn origin() Point { Point(0, 0) }

fn shifted(p Point) Int { moved(p).y }
`,
		"structure Point where\n  x : Int\n  y : Int\n  deriving Repr, DecidableEq\n",
		"def moved (p : Point) : Point := { p with x := 1 }\n",
		"def sum (p : Point) : Bool := p.x == p.y\n",
		"def origin : Point := Point.mk 0 0\n",
		"def shifted (p : Point) : Int := (moved p).y\n",
	)
}

// A sum type with fields is an inductive whose constructors take them, and a
// match on it a Lean match with the same arms; a variant with no fields named
// in a pattern is its constructor.
func TestASumWithFieldsIsAnInductiveAndItsMatchALeanMatch(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Area struct { Source, Secret }

type Action struct {
  Write(area Area)
  Run(code Int)
}

fn weight(a Action) Int {
  match a {
    Write(Source) => 0,
    Write(_) => 1,
    Run(code) => code,
  }
}

fn writeSecret() Action { Write(Secret) }
`,
		"inductive Action where\n  | Write (area : Area)\n  | Run (code : Int)\n  deriving Repr, DecidableEq\n",
		"def weight (a : Action) : Int :=\n  match a with\n  | Action.Write Area.Source => 0\n  | Action.Write _ => 1\n  | Action.Run code => code\n",
		"def writeSecret : Action := Action.Write Area.Secret\n",
	)
}

// Option is Lean's Option, and Result an inductive of the file's with Ok and
// Err, not Lean's Except, which says where a program stops.
func TestOptionIsLeansOptionAndResultAnInductiveOfItsOwn(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn parse(s String) Result[Int, String] {
  if s == "" { Err("empty") } else { Ok(1) }
}

fn orZero(o Option[Int]) Int {
  match o {
    Some(n) => n,
    None => 0,
  }
}

fn one() Option[Int] { Some(1) }

fn describe(r Result[Int, String]) Option[Int] {
  match r {
    Ok(n) => Some(n),
    Err(_) => None,
  }
}
`,
		"inductive Result (α : Type) (β : Type) where\n  | Ok (value : α)\n  | Err (error : β)\n  deriving Repr, DecidableEq\n",
		"def parse (s : Whisker.Bytes) : Result Int Whisker.Bytes :=\n  if s == ([] : Whisker.Bytes) then\n    Result.Err ([101, 109, 112, 116, 121] : Whisker.Bytes)\n  else\n    Result.Ok 1\n",
		"def orZero (o : Option Int) : Int :=\n  match o with\n  | Option.some n => n\n  | Option.none => 0\n",
		"def one : Option Int := (Option.some 1 : Option Int)\n",
		"| Result.Ok n => (Option.some n : Option Int)\n  | Result.Err _ => Option.none\n",
	)
	if strings.Contains(r.Source, "Except") {
		t.Errorf("nothing here stops, so nothing is an Except:\n%s", r.Source)
	}
	leanEvals(t, r.Source, [2]string{"parse []", "Whisker.Result.Err [101, 109, 112, 116, 121]"},
		[2]string{"describe (parse [1])", "some 1"})
}

// == on values of a declared type compares them field by field, as the
// program does: DecidableEq, derived.
func TestEqualityOfADeclaredTypeIsFieldByField(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `type User struct {
  name String
  age Int
}

type Shape struct {
  Circle(r Int)
  Dot
}

fn same(a User, b User) Bool { a == b }

fn other(a Shape, b Shape) Bool { a != b }
`,
		"def same (a : User) (b : User) : Bool := a == b\n",
		"def other (a : Shape) (b : Shape) : Bool := a != b\n",
	)
	leanEvals(t, r.Source,
		[2]string{"same (User.mk [116] 1) (User.mk [116] 1)", "true"},
		[2]string{"same (User.mk [116] 1) (User.mk [116] 2)", "false"},
		[2]string{"same (User.mk [116] 1) (User.mk [109] 1)", "false"},
		[2]string{"other (Shape.Circle 1) (Shape.Circle 1)", "false"},
		[2]string{"other (Shape.Circle 1) (Shape.Circle 2)", "true"},
		[2]string{"other (Shape.Circle 1) Shape.Dot", "true"},
	)
}

// The guardrail's decide and strictest are written, with a theorem for each
// ensures; and each theorem has a proof, by going through every action.
func TestTheGuardrailPolicyIsWrittenWithItsTheorems(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, guardPolicy,
		"theorem decide_ensures_1 (a : Action) : decide a != Verdict.Allow || a == Action.Write Area.Source || a == Action.Run Command.Plain := by sorry\n",
		"theorem strictest_ensures_4 (a : Verdict) (b : Verdict) : strictest a b == a || strictest a b == b := by sorry\n",
	)
	if !slices.Equal(r.Exported, []string{"decide", "strictest"}) {
		t.Errorf("exported %v", r.Exported)
	}
	if n, m := strings.Count(r.Source, "theorem decide_ensures_"), strings.Count(r.Source, "theorem strictest_ensures_"); n != 15 || m != 4 {
		t.Errorf("%d theorems of decide and %d of strictest, want 15 and 4:\n%s", n, m, r.Source)
	}
	proved := regexp.MustCompile(`(?m)^(theorem decide_.*):= by sorry$`).ReplaceAllString(r.Source, "$1:= by cases a <;> rename_i x <;> cases x <;> rfl")
	proved = regexp.MustCompile(`(?m)^(theorem strictest_.*):= by sorry$`).ReplaceAllString(proved, "$1:= by cases a <;> cases b <;> rfl")
	leanTakesWhole(t, proved)
}

// A type that contains itself is not written yet: a function that uses one is
// skipped, with the type named.
func TestATypeThatContainsItselfIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, `type Tree struct {
  Leaf
  Node(l Tree, v Int, r Tree)
}

type Expr struct {
  Lit(n Int)
  Neg(s Stmt)
}

type Stmt struct {
  Do(e Expr)
}

type Forest struct { trees List[Tree] }

fn size(t Tree) Int { 0 }

fn eval(e Expr) Int { 0 }

fn count(f Forest) Int { 0 }
`, withTheorems)
	for fn, typ := range map[string]string{"size": "Tree", "eval": "Expr", "count": "Tree"} {
		why := skippedFor(r, fn)
		if !strings.Contains(why, "the type "+typ+" ") || !strings.Contains(why, "contains itself") || !strings.Contains(why, "#187") {
			t.Errorf("%s: reason %q should name %s, say it contains itself and name #187", fn, why, typ)
		}
	}
}

// A type that holds a Float, a Rune, a dict or a function is not written: the
// reason names its field.
func TestATypeThatHoldsWhatLeanCannotSayIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, `type Money struct { amount Float }

type Glyph struct { c Rune }

type Table struct { rows Dict[Int] }

type Handler struct { run fn(Int) Int }

type Deep struct { ps List[(Int, Float)] }

fn a(m Money) Int { 0 }

fn b(g Glyph) Int { 0 }

fn c(t Table) Int { 0 }

fn d(h Handler) Int { 0 }

fn e(d Deep) Int { 0 }

fn f(o Option[Float]) Int { 0 }
`, withTheorems)
	for fn, want := range map[string]string{
		"a": "the type Money is not written: its field amount holds a Float",
		"b": "the type Glyph is not written: its field c holds a Rune",
		"c": "the type Table is not written: its field rows holds a dict",
		"d": "the type Handler is not written: its field run holds a function",
		"e": "the type Deep is not written: its field ps holds a Float",
		"f": "the type Option[Float] is not written: its field value holds a Float",
	} {
		if why := skippedFor(r, fn); !strings.Contains(why, want) {
			t.Errorf("%s: reason %q, want %q", fn, why, want)
		}
	}
	if strings.Contains(r.Source, "structure") {
		t.Errorf("a type that is not written is not declared:\n%s", r.Source)
	}
}

// A new type is a structure of one field, value.
func TestANewTypeIsAStructureOfOneField(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Age Int

fn older(a Age) Age { Age(a.value + 1) }

fn years(a Age) Int {
  match a {
    Age(n) => n,
  }
}
`,
		"structure Age where\n  value : Int\n  deriving Repr, DecidableEq\n",
		"pure (Age.mk (a.value + 1))",
		"  match a with\n  | Age.mk n => n\n",
	)
}

// A theorem assumes each Int and String inside a parameter of a declared type
// is in its range, as one inside a tuple is: a struct field by field, an
// Option by ∀, and a sum by a match on its variants.
func TestATheoremBoundsTheIntsAndStringsOfADeclaredType(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type User struct {
  name String
  age Int
  admin Bool
}

type Shape struct {
  Circle(r Int)
  Label(text String, size UInt)
  Dot
}

type Flag struct { On, Off }

type Code String

fn f(u User, s Shape, o Option[Int], fl Flag, c Code, us List[User]) Bool
  ensures result
{
  true
}
`,
		"(u_range : u.name.length < 2 ^ 63 ∧ (-2 ^ 63 ≤ u.age ∧ u.age < 2 ^ 63))",
		"(s_range : (match s with | Shape.Circle e1 => -2 ^ 63 ≤ e1 ∧ e1 < 2 ^ 63 | Shape.Label e1 e2 => e1.length < 2 ^ 63 ∧ e2 < 2 ^ 64 | Shape.Dot => True))",
		"(o_range : ∀ e ∈ o, -2 ^ 63 ≤ e ∧ e < 2 ^ 63)",
		"(c_lt : c.value.length < 2 ^ 63)",
		"(us_range : us.length < 2 ^ 63 ∧ ∀ e ∈ us, e.name.length < 2 ^ 63 ∧ (-2 ^ 63 ≤ e.age ∧ e.age < 2 ^ 63))",
		"(fl : Flag) (c : Code)",
	)
}

// The names the file declares for itself give way to the program's types: a
// type called Bytes or Defect makes them Bytes_ and Defect_.
func TestTheFilesOwnNamesHideNoTypeOfTheProgram(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Bytes struct { n Int }

type Defect struct { Minor, Major }

fn f(b Bytes, d Defect, s String) Int { b.n + len(s) }
`,
		"abbrev Bytes_ := List UInt8\n",
		"inductive Defect_ where\n",
		"structure Bytes where\n  n : Int\n",
		"def f (b : Bytes) (d : Defect) (s : Whisker.Bytes_) : Except Whisker.Defect_ Int := do\n",
	)
}

// A type of the program with the name of a type of Lean's that the file
// writes would hide Lean's inside the namespace: it is not written.
func TestATypeWithTheNameOfLeansOwnIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, "type Option struct { Yes, No }\n\nfn f(o Option) Bool { o == Yes }\n\ntype Nat struct { n Int }\n\nfn g(n Nat) Int { n.n }\n", withTheorems)
	for _, fn := range []string{"f", "g"} {
		if why := skippedFor(r, fn); !strings.Contains(why, "the name of a type of Lean's") {
			t.Errorf("%s: reason %q", fn, why)
		}
	}
}

// A field read off a sum type, which every variant has, takes it out of each.
func TestAFieldReadOffASumIsAMatch(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Shape struct {
  Circle(r Int)
  Square(side Int, r Int)
}

fn radius(s Shape) Int { s.r }
`,
		"def radius (s : Shape) : Int := (match s with | Shape.Circle __x => __x | Shape.Square _ __x => __x)\n",
	)
}

// A type comes after the types it holds, whatever the order of the program;
// a type only a function left out uses is not declared.
func TestATypeIsDeclaredAfterTheTypesItHolds(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `type Outer struct { inner Inner, n Int }

type Inner struct { Low, High }

type Unused struct { n Int }

fn level(o Outer) Inner { o.inner }
`,
		"structure Outer where\n  inner : Inner\n  n : Int\n",
	)
	if strings.Index(r.Source, "inductive Inner") > strings.Index(r.Source, "structure Outer") {
		t.Errorf("Inner is declared ahead of Outer:\n%s", r.Source)
	}
	if strings.Contains(r.Source, "Unused") {
		t.Errorf("a type nothing written uses is not declared:\n%s", r.Source)
	}
}

// A binding is given the type written on it, which says what a None alone
// does not; a None that its context gives a type, as an operand of == beside
// a field, is written as it is. A binding of a value whose type arguments
// nothing says, with no type written on it, leaves its function out, with a
// reason that names the binding: Lean cannot work them out either.
func TestABindingOfAGenericValueHasItsType(t *testing.T) {
	t.Parallel()
	r := export(t, `type Box[T] struct { item Option[T] }

fn annotated(n Int) Bool {
  f Option[Int] := None
  f == None
}

fn inferred(n Int) Bool {
  g := Some(n)
  g != None
}

fn empty(b Box[Int]) Bool { b.item == None }

fn same(n Int) Bool {
  b := None
  b == None
}
`, withTheorems)
	for _, s := range []string{
		"  let f : Option Int := Option.none\n",
		"  let g : Option Int := (Option.some n : Option Int)\n",
		"def empty (b : Box Int) : Bool := b.item == Option.none\n",
	} {
		if !strings.Contains(r.Source, s) {
			t.Errorf("no %q in:\n%s", s, r.Source)
		}
	}
	for _, fn := range []string{"annotated", "inferred", "empty"} {
		if why := skippedFor(r, fn); why != "" {
			t.Errorf("%s is skipped: %s", fn, why)
		}
	}
	if why := skippedFor(r, "same"); !strings.Contains(why, "the binding b is not known in full, as None does not say it") {
		t.Errorf("same: reason %q", why)
	}
	leanAccepts(t, r.Source)
}

// A generic type is a type of Lean's with parameters, and a value of it is
// given its type, as a numeral in it would be a Nat.
func TestAGenericTypeHasParameters(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Pair[A, B] struct {
  first A
  second B
}

fn swap(p Pair[Int, Bool]) Pair[Bool, Int] { Pair(p.second, p.first) }

fn make() Pair[Int, Int] { Pair(1, 2) }

type Box[T] struct {
  item Option[T]
  rest List[Pair[T, Int]]
}

fn empty(b Box[String]) Bool { b.item == None }
`,
		"structure Pair (α : Type) (β : Type) where\n  first : α\n  second : β\n",
		"structure Box (α : Type) where\n  item : Option α\n  rest : List (Pair α Int)\n",
		"def empty (b : Box Whisker.Bytes) : Bool := b.item == Option.none\n",
		"def swap (p : Pair Int Bool) : Pair Bool Int := (Pair.mk p.second p.first : Pair Bool Int)\n",
		"def make : Pair Int Int := (Pair.mk 1 2 : Pair Int Int)\n",
	)
}

// A constructor pattern goes inside a tuple or a list pattern, and inside
// another constructor pattern.
func TestAConstructorPatternInsideAnother(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `fn f(o Option[Option[Int]], p (Option[Int], Bool), xs List[Option[Int]]) Int {
  match o {
    Some(Some(0)) => 1,
    Some(None) => 2,
    _ => match p {
      (Some(n), true) => n,
      (_, _) => match xs {
        [Some(m), ..rest] => m,
        _ => 0,
      },
    },
  }
}
`,
		"| Option.some (Option.some 0) => 1\n",
		"| Option.some Option.none => 2\n",
		"| (Option.some n, true) => n\n",
		"| Option.some m :: rest => m\n",
	)
}

// An arm with a guard whose body can stop is written with its `if` on a line
// of its own, where Lean reads the `else` as the `if`'s.
func TestAGuardedArmThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Shape struct {
  Rectangle(w Int, h Int)
  Dot
}

fn area(s Shape) Int {
  match s {
    Rectangle(w, h) if w > 0 => w * h,
    _ => 0,
  }
}
`,
		"  | Shape.Rectangle w h =>\n    if w > 0 then\n      do\n",
	)
}

// A field Lean gives a structure itself, mk, cannot be a field of one.
func TestAFieldNamedAsLeansOwnIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, "type Box struct { mk Int }\n\nfn f(b Box) Int { b.mk }\n", withTheorems)
	if why := skippedFor(r, "f"); !strings.Contains(why, "its field mk") {
		t.Errorf("reason %q", why)
	}
}

// A type parameter is given a name of the file's own, which no name a field's
// type is written with can be: a parameter the program calls Nat does not
// capture the Nat a UInt is, nor one called Whisker the Whisker.Bytes a
// String is.
func TestATypeParameterCapturesNoNameOfTheFile(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `type Box[Nat] struct {
  item Nat
  count UInt
}

type Tagged[Whisker, K] struct {
  Named(tag Whisker, label String, key K, n UInt)
  Blank
}

fn size(b Box[Bool]) UInt { b.count }

fn label(x Tagged[Bool, Int]) Bool {
  match x {
    Named(tag, _, _, _) => tag,
    Blank => false,
  }
}
`,
		"structure Box (α : Type) where\n  item : α\n  count : Nat\n",
		"inductive Tagged (α : Type) (β : Type) where\n  | Named (tag : α) (label : Whisker.Bytes) (key : β) (n : Nat)\n",
	)
	if strings.Contains(r.Source, "(Nat : Type)") || strings.Contains(r.Source, "(Whisker : Type)") {
		t.Errorf("a parameter is written with the program's name:\n%s", r.Source)
	}
}

// A letter the program declares a type as is not given to a parameter, which
// would hide the type.
func TestATypeParameterPassesOverALetterTheProgramDeclares(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type α struct { n Int }

type Held[T] struct {
  first α
  second T
}

fn first(h Held[Bool]) Int { h.first.n }
`,
		"structure Held (β : Type) where\n  first : α\n  second : β\n",
	)
}

// Nor is a letter a field of the type has as its name, of any variant, which
// would hide the parameter in the fields after it.
func TestATypeParameterPassesOverALetterAFieldHas(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `type Choice[T] struct {
  Hold(α Int, item T)
  Empty
}

type Pair[T] struct {
  α Int
  second T
}

fn held(c Choice[Bool]) Bool {
  match c {
    Hold(_, item) => item,
    Empty => false,
  }
}

fn second(p Pair[Bool]) Bool { p.second }
`,
		"inductive Choice (β : Type) where\n  | Hold (α : Int) (item : β)\n",
		"structure Pair (β : Type) where\n  α : Int\n  second : β\n",
	)
}

// A generic type is checked once for each set of type arguments it is used
// with, however many ways the types that hold it reach it: G30 holds G29
// twice, which holds G28 twice, and so on to G0, and checking each path again
// would take 2^30 steps. G0[Int] and G0[Float] are still told apart.
//
// So is the bound a theorem puts on a parameter: G30[Bool] holds nothing to
// bound, which is known without going through its 2^30 fields, and the 2^30
// Ints of G30[Int] are more than a theorem is written with, so its contract
// is left out with a reason that names the type. G2[Int] is bounded field by
// field.
func TestAGenericTypeReachedManyWaysIsCheckedOnce(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("type G0[T] struct { v T }\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "\ntype G%d[T] struct {\n  a G%d[T]\n  b G%d[T]\n}\n", i, i-1, i-1)
	}
	b.WriteString("\nfn ints(g G30[Int]) Bool\n  ensures result\n{ g == g }\n\nfn floats(g G30[Float]) Bool { true }\n")
	b.WriteString("\nfn int(g G0[Int]) Int { g.v }\n\nfn float(g G0[Float]) Bool { true }\n")
	b.WriteString("\nfn bools(g G30[Bool]) Bool\n  ensures result\n{ g == g }\n")
	b.WriteString("\nfn few(g G2[Int]) Bool\n  ensures result\n{ g == g }\n")
	done := make(chan *leanexport.Result, 1)
	go func() { done <- export(t, b.String(), withTheorems) }()
	var r *leanexport.Result
	select {
	case r = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the export did not finish in 20 seconds")
	}
	for _, fn := range []string{"ints", "int", "bools", "bools's contract", "few", "few's contract"} {
		if why := skippedFor(r, fn); why != "" {
			t.Errorf("%s is skipped: %s", fn, why)
		}
	}
	if why := skippedFor(r, "ints's contract"); !strings.Contains(why, "G30[Int]") {
		t.Errorf("ints's contract: reason %q", why)
	}
	if !strings.Contains(r.Source, "theorem bools_ensures_1 (g : G30 Bool) :") {
		t.Errorf("no theorem of bools without a bound in:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "(g_range : ((-2 ^ 63 ≤ g.a.a.v ∧ g.a.a.v < 2 ^ 63) ∧ (-2 ^ 63 ≤ g.a.b.v ∧ g.a.b.v < 2 ^ 63)) ∧ ((-2 ^ 63 ≤ g.b.a.v ∧ g.b.a.v < 2 ^ 63) ∧ (-2 ^ 63 ≤ g.b.b.v ∧ g.b.b.v < 2 ^ 63))) : few g") {
		t.Errorf("no bound of few's G2[Int] in:\n%s", r.Source)
	}
	for fn, shown := range map[string]string{"floats": "G30[Float]", "float": "G0[Float]"} {
		if why := skippedFor(r, fn); !strings.Contains(why, "the type "+shown+" is not written") || !strings.Contains(why, "holds a Float") {
			t.Errorf("%s: reason %q", fn, why)
		}
	}
	if !strings.Contains(r.Source, "structure G30 (α : Type) where\n  a : G29 α\n  b : G29 α\n") {
		t.Errorf("no G30 in:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

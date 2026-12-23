package verify_test

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

const treeType = `type Tree struct {
  Leaf
  Node(l Tree, v Int, r Tree)
}
`

const minOrSrc = treeType + `fn minOr(t Tree, d Int) Int
  ensures result <= d
{
  match t {
    Leaf => d,
    Node(l, v, r) => minOr(l, minOr(r, if v < d { v } else { d }))
  }
}
`

const exprType = `type Expr struct {
  Lit(n Int)
  Neg(e Expr)
  Add(a Expr, b Expr)
  Mul(a Expr, b Expr)
}
`

// trees are every binary tree of at most the depth given, with the values -1
// and 2.
func trees(depth int) []string {
	out := []string{"Leaf"}
	if depth == 0 {
		return out
	}
	sub := trees(depth - 1)
	for _, l := range sub {
		for _, r := range sub {
			for _, v := range []string{"-1", "2"} {
				out = append(out, fmt.Sprintf("Node(%s, %s, %s)", l, v, r))
			}
		}
	}
	return out
}

// runsClean runs src with a call of each of calls after it, and fails on the
// first that breaks a contract.
func runsClean(t *testing.T, src string, calls []string) {
	t.Helper()
	for _, c := range calls {
		src += "print(" + c + ")\n"
	}
	if err := runProgram(t, src); err != nil {
		t.Fatalf("a proved contract broke in a run: %v", err)
	}
}

func runProgram(t *testing.T, src string) error {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	var buf bytes.Buffer
	in := interpreter.New(&buf)
	in.SetTypeInfo(info)
	return in.RunSafe(prog)
}

func wantStatus(t *testing.T, rep verify.Report, want verify.Status) {
	t.Helper()
	if rep.Status != want {
		t.Errorf("%s: %v %s (%s), want %v", rep.Func, rep.Status, rep.Detail, rep.Violates, want)
	}
}

func TestABinaryTreeIsProvedByInduction(t *testing.T) {
	t.Parallel()
	wantStatus(t, run(t, minOrSrc, "minOr"), verify.Proved)
	var calls []string
	for _, tr := range trees(2) {
		calls = append(calls, "minOr("+tr+", 0)", "minOr("+tr+", 5)")
	}
	runsClean(t, minOrSrc, calls)
}

func TestRecursiveTypesAreProved(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, fn string
		calls         []string
	}{
		{"an expression of four variants", exprType + `fn sign(e Expr) Int
  ensures result >= 0 && result <= 1
{
  match e {
    Lit(n) => if n < 0 { 1 } else { 0 },
    Neg(x) => 1 - sign(x),
    Add(a, b) => if sign(a) == sign(b) { sign(a) } else { 0 },
    Mul(a, b) => if sign(a) == sign(b) { 0 } else { 1 }
  }
}
`, "sign", []string{"sign(Add(Neg(Lit(1)), Mul(Lit(-2), Lit(3))))", "sign(Neg(Neg(Lit(-1))))"}},
		{"a field of a field", treeType + `fn left(t Tree) Int
  ensures result == 0
{
  match t {
    Node(Node(ll, _, lr), _, _) => if left(ll) == 0 { left(lr) } else { 1 },
    _ => 0
  }
}
`, "left", []string{"left(Node(Node(Leaf, 1, Node(Leaf, 2, Leaf)), 3, Leaf))"}},
		{"a match of a field", treeType + `fn left(t Tree) Int
  ensures result == 0
{
  match t {
    Leaf => 0,
    Node(l, _, _) => match l {
      Leaf => 0,
      Node(_, _, lr) => {
        x := lr
        left(x)
      }
    }
  }
}
`, "left", []string{"left(Node(Node(Leaf, 1, Node(Leaf, 2, Leaf)), 3, Leaf))"}},
		{"through an Option field", `type Chain struct {
  Link(v Int, next Option[Chain])
}
fn last(c Chain) Bool
  ensures result
{
  match c {
    Link(_, next) => match next {
      Some(n) => last(n),
      None => true
    }
  }
}
`, "last", []string{"last(Link(1, Some(Link(2, None))))"}},
		{"a struct that contains itself", `type Node struct { v Int, next Option[Node] }
fn walk(n Node) Int
  ensures result == 0
{
  match n {
    Node(_, Some(m)) => walk(m),
    Node(_, None) => 0
  }
}
`, "walk", []string{"walk(Node(1, Some(Node(2, None))))"}},
		{"through a List field", `type Rose struct {
  Branch(v Int, kids List[Rose])
}
fn deep(t Rose) Bool
  ensures result
{
  match t {
    Branch(_, []) => true,
    Branch(v, [first, ..others]) => deep(first)
  }
}
`, "deep", []string{"deep(Branch(1, [Branch(2, [Branch(3, [])])]))"}},
		{"a list of trees, by its head and its rest", treeType + `fn all(ts List[Tree]) Int
  ensures result == 0
{
  match ts {
    [] => 0,
    [Leaf, ..rest] => all(rest),
    [Node(l, _, r), ..rest] => if all(rest) == 0 { 0 } else { 1 }
  }
}
`, "all", []string{"all([Node(Leaf, 1, Leaf), Leaf])"}},
		{"a generic tree", `type Box[T] struct {
  Empty
  Full(v T, more Box[T])
}
fn count(b Box[Int]) Int
  ensures result == 0
{
  match b {
    Empty => 0,
    Full(_, more) => count(more)
  }
}
`, "count", []string{"count(Full(1, Full(2, Empty)))"}},
		{"the other arguments may be anything", treeType + `fn pass(t Tree, a Tree, n Int) Int
  ensures result == 0
{
  match t {
    Leaf => 0,
    Node(l, v, r) => pass(l, Node(t, v, a), v) + pass(r, t, n)
  }
}
`, "pass", []string{"pass(Node(Leaf, 1, Leaf), Leaf, 3)"}},
		{"a length inside a tree is not negative", `type Rose struct {
  Branch(v Int, kids List[Rose])
}
fn kidCount(t Rose) Int
  ensures result >= 0
{
  match t {
    Branch(_, kids) => len(kids)
  }
}
`, "kidCount", []string{"kidCount(Branch(1, [Branch(2, [])]))"}},
		{"two signednesses of one tree", `type Box[T] struct {
  Empty
  Full(v T, more Box[T])
}
fn both(a Box[Int], b Box[UInt]) Bool
  ensures result
{
  a == a && b == b
}
`, "both", []string{"both(Full(1, Empty), Full(2u, Empty))"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wantStatus(t, run(t, c.src, c.fn), verify.Proved)
			runsClean(t, c.src, c.calls)
		})
	}
}

// A self-call that is not on a part of the parameter in its place is no
// induction: every one of these would be a proof of something from itself.
func TestACallOnSomethingNotSmallerIsNotAnInduction(t *testing.T) {
	t.Parallel()
	body := func(sig, arm string) string {
		return treeType + "fn f(" + sig + ") Int\n  ensures result == 0\n{\n" + arm + "\n}\n"
	}
	cases := []struct{ name, src string }{
		{"the parameter itself", body("t Tree", "match t { Leaf => 0, Node(_, _, _) => f(t) }")},
		{"a tree built again", body("t Tree", "match t { Leaf => 0, Node(l, v, r) => f(Node(l, v, r)) }")},
		{"a tree built from a part", body("t Tree", "match t { Leaf => 0, Node(l, v, _) => f(Node(l, v, Leaf)) }")},
		{"a part of another parameter", body("t Tree, u Tree", "match u { Leaf => 0, Node(l, _, _) => f(l, u) }")},
		{"a part of another in its own place", body("t Tree, u Tree", "match u { Leaf => 0, Node(l, _, _) => f(l, t) }")},
		{"a part of something computed", body("t Tree", "match Node(t, 1, t) { Leaf => 0, Node(l, _, _) => f(l) }")},
		{"a name that hides the parameter", body("t Tree, u Tree", "match u { Leaf => 0, Node(t, _, _) => f(t, u) }")},
		{"a part or the parameter", body("t Tree", "match t { Leaf => 0, Node(l, v, _) => f(if v > 0 { l } else { t }) }")},
		{"a match that may give the parameter", body("t Tree", "x := match t { Node(l, _, _) => l, Leaf => t }\n f(x)")},
		{"a tree and an integer", treeType + `fn f(t Tree, n Int) Int
  requires n >= 0
  ensures result == 0
{
  match t {
    Leaf => 0,
    Node(l, _, _) => f(l, n) + if n > 0 { f(t, n - 1) } else { 0 }
  }
}
`},
		{"two parameters take turns", body("t Tree, u Tree", "match (t, u) { (Node(l, _, _), Node(r, _, _)) => f(l, u) + f(t, r), _ => 0 }")},
		{"given to map", `type Rose struct { Branch(v Int, kids List[Rose]) }
fn f(t Rose) Int
  ensures result == 0
{
  match t {
    Branch(v, kids) => len(map([t], f))
  }
}
`},
		{"a list built again in a tree", `type Rose struct { Branch(v Int, kids List[Rose]) }
fn f(t Rose) Int
  ensures result == 0
{
  match t {
    Branch(v, _) => f(Branch(v, []))
  }
}
`},
		{"the fallback of unwrapOr", `type Chain struct { Link(next Option[Chain]) }
fn f(c Chain) Int
  ensures result == 0
{
  match c {
    Link(next) => f(unwrapOr(next, c))
  }
}
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := translateIn(t, c.src, "f")
			if err == nil {
				if _, lerr := exec.LookPath("z3"); lerr != nil {
					t.Skip("z3 is not installed")
				}
				t.Fatalf("translated, and %+v", solveWith(t, v))
			}
			if !strings.Contains(err.Error(), "recursion") {
				t.Errorf("want a refusal of the recursion, got %v", err)
			}
		})
	}
}

// What a contract says of a tree is not taken on trust: a false one is not
// proved, and a counterexample writes the tree as a value prints and breaks
// the contract when it is run.
func TestACounterexampleIsATreeThatARunBreaksOn(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, fn string }{
		{"a wrong bound", strings.Replace(minOrSrc, "result <= d", "result < d", 1), "minOr"},
		{"a count that is not zero", treeType + `fn count(t Tree) Int
  ensures result == 0
{
  match t {
    Leaf => 0,
    Node(l, _, _) => if count(l) == 0 { 1 } else { 0 }
  }
}
`, "count"},
		{"false of everything", treeType + `fn never(t Tree) Bool
  ensures false
{
  match t {
    Leaf => true,
    Node(l, _, r) => never(l) && never(r)
  }
}
`, "never"},
		{"a field may be any Int", treeType + `fn root(t Tree) Bool
  ensures result
{
  match t {
    Leaf => true,
    Node(_, v, _) => v < 100
  }
}
`, "root"},
		{"only a deep tree", treeType + `fn deep(t Tree) Bool
  ensures result
{
  match t {
    Node(Node(Node(_, v, _), _, _), _, _) => v != 7,
    _ => true
  }
}
`, "deep"},
		{"through a callee that calls itself", treeType + `fn size(t Tree) UInt
  ensures result >= 0u
{
  match t {
    Leaf => 0u,
    Node(l, _, _) => if size(l) == 0u { 1u } else { 2u }
  }
}
fn small(t Tree) Bool
  ensures result
{
  match t {
    Leaf => true,
    Node(_, _, _) => size(t) == 0u
  }
}
`, "small"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, c.src, c.fn)
			wantStatus(t, rep, verify.Counterexample)
			if rep.Status != verify.Counterexample {
				return
			}
			if !strings.Contains(rep.Detail, "t = ") {
				t.Errorf("no tree in %q", rep.Detail)
			}
			err := runProgram(t, c.src+"print("+c.fn+"("+strings.Join(rep.Args, ", ")+"))\n")
			if err == nil {
				t.Errorf("a run of %s(%s) breaks nothing", c.fn, strings.Join(rep.Args, ", "))
			}
		})
	}
}

// A contract that is true but too weak to be its own induction hypothesis is
// left unknown, not reported as broken by a tree that does not break it.
func TestAWeakHypothesisIsNotACounterexample(t *testing.T) {
	t.Parallel()
	rep := run(t, treeType+`fn zero(t Tree) Int
  ensures result >= 0
{
  match t {
    Leaf => 0,
    Node(l, _, _) => if zero(l) > 5 { -1 } else { 0 }
  }
}
`, "zero")
	wantStatus(t, rep, verify.Unknown)
}

// A type no value of which is finite has no datatype in the solver.
func TestATypeWithNoFiniteValueIsRefused(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a variant of itself": "type Bad struct { More(b Bad) }\nfn f(x Bad) Bool\n  ensures result\n{\n  true\n}\n",
		"two of each other":   "type A struct { b B }\ntype B struct { a A }\nfn f(x A) Bool\n  ensures result\n{\n  true\n}\n",
		"behind a list":       "type A struct { b List[B] }\ntype B struct { b B, a A }\nfn f(x A) Bool\n  ensures result\n{\n  true\n}\n",
		"in an argument only": "type Bad struct { b Bad }\ntype Phantom[T] struct { n Int }\ntype Outer struct { p Phantom[Bad] }\nfn f(o Outer, b Bad) Bool\n  ensures result\n{\n  true\n}\n",
		"arguments that grow": "type Nest[T] struct {\n  Done(v T)\n  More(n Nest[List[T]])\n}\nfn f(x Nest[Int]) Bool\n  ensures result\n{\n  true\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := translateIn(t, src, "f")
			if err == nil || !strings.Contains(err.Error(), "contains itself") {
				t.Fatalf("want a refusal of the type, got %v", err)
			}
		})
	}
}

// A recursive type with a field that is not translated is refused, and so is
// every type of the cycle, however it is reached.
func TestARecursiveTypeWithAFieldThatIsNotTranslatedIsRefused(t *testing.T) {
	t.Parallel()
	src := `type A struct {
  End
  More(b B, x Float)
}
type B struct {
  Stop
  Back(a A)
}
fn f(a A, b B) Bool
  ensures result
{
  true
}
fn g(b B) Bool
  ensures result
{
  true
}
`
	for _, fn := range []string{"f", "g"} {
		_, err := translateIn(t, src, fn)
		if err == nil || !strings.Contains(err.Error(), "a Float is not") {
			t.Errorf("%s: want a refusal of the Float, got %v", fn, err)
		}
	}
}

func groupOf(t *testing.T, src string) ([]*verify.Verification, error) {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatal(cerrs)
	}
	var fns []*ast.FuncStmt
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok {
			fns = append(fns, f)
		}
	}
	return verify.TranslateGroup(prog, info, fns)
}

const stmtTypes = `type Expr struct {
  Num(n Int)
  Block(s Stmt, e Expr)
}
type Stmt struct {
  Skip
  Eval(e Expr)
  Seq(a Stmt, b Stmt)
}
`

func TestMutualTypesAreProvedAsAGroup(t *testing.T) {
	t.Parallel()
	src := stmtTypes + `fn expr(e Expr) Int
  ensures result == 0
{
  match e {
    Num(_) => 0,
    Block(s, x) => stmt(s) + expr(x)
  }
}
fn stmt(s Stmt) Int
  ensures result == 0
{
  match s {
    Skip => 0,
    Eval(e) => expr(e),
    Seq(a, b) => stmt(a) + stmt(b)
  }
}
`
	vs, err := groupOf(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		wantStatus(t, solveWith(t, v), verify.Proved)
	}
	runsClean(t, src, []string{"expr(Block(Seq(Eval(Num(1)), Skip), Num(2)))", "stmt(Seq(Eval(Block(Skip, Num(1))), Skip))"})
}

// A tree with a list of trees is walked by a group: a function of the node and
// one of the list, each call on a part.
func TestATreeAndItsListOfTreesAreProvedAsAGroup(t *testing.T) {
	t.Parallel()
	src := `type Rose struct {
  Branch(v Int, kids List[Rose])
}
fn node(t Rose) Int
  ensures result == 0
{
  match t {
    Branch(_, kids) => nodes(kids)
  }
}
fn nodes(ts List[Rose]) Int
  ensures result == 0
{
  match ts {
    [] => 0,
    [first, ..rest] => node(first) + nodes(rest)
  }
}
`
	vs, err := groupOf(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		wantStatus(t, solveWith(t, v), verify.Proved)
	}
	runsClean(t, src, []string{"node(Branch(1, [Branch(2, [Branch(3, [])]), Branch(4, [])]))"})
}

// Every call round a group takes a field off.
func TestAGroupThatPassesTheSameTreeRoundIsNotProved(t *testing.T) {
	t.Parallel()
	group := func(first, second string) string {
		return treeType + "fn a(t Tree) Int\n  ensures result == 0\n{\n  " + first + "\n}\nfn b(t Tree) Int\n  ensures result == 0\n{\n  " + second + "\n}\n"
	}
	for name, src := range map[string]string{
		"round and round": group("b(t)", "a(t)"),
		"one falls":       group("match t { Leaf => 0, Node(l, _, _) => b(l) }", "a(t)"),
		"one grows":       group("match t { Leaf => 0, Node(l, _, _) => b(l) }", "a(Node(t, 0, t))"),
		"itself":          group("match t { Leaf => 0, Node(l, _, _) => b(l) + a(t) }", "match t { Leaf => 0, Node(l, _, _) => a(l) }"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := groupOf(t, src); err == nil || !strings.Contains(err.Error(), "call each other") {
				t.Errorf("want a refusal of the group, got %v", err)
			}
		})
	}
}

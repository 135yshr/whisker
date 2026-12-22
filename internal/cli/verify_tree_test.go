package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const exprStmt = `type Expr struct {
  Num(n Int)
  Block(s Stmt, e Expr)
}
type Stmt struct {
  Skip
  Eval(e Expr)
}
fn expr(e Expr) Int
  ensures result == 0
{
  match e {
    Num(_) => 0,
    Block(s, x) => if stmt(s) == 0 { expr(x) } else { 1 }
  }
}
fn stmt(s Stmt) Int
  ensures result == 0
{
  match s {
    Skip => 0,
    Eval(e) => expr(e)
  }
}
`

// Functions over types that contain each other are proved as a group.
func TestMutualRecursionOverMutualTypesIsProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, exprStmt)
	if !strings.Contains(out, "proved: expr") || !strings.Contains(out, "proved: stmt") || code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// Ways round the induction: a tree passed on as it is, one given to map, and a
// false contract that only a deeper value breaks. None of them is proved, and
// what is true beside them is.
func TestNothingFalseIsProvedOfATree(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, _ := verifyFile(t, dialect.Whisker, `type Tree struct {
  Leaf
  Node(l Tree, v Int, r Tree)
}
type Rose struct {
  Branch(v Int, kids List[Rose])
}
fn viaMap(t Rose) Int
  ensures result == 0
{
  match t {
    Branch(_, kids) => if len(map(kids, viaMap)) == len(kids) { 0 } else { 1 }
  }
}
fn pingA(t Tree) Bool
  ensures result
{
  pingB(t)
}
fn pingB(t Tree) Bool
  ensures result
{
  match t {
    Leaf => true,
    Node(l, _, _) => pingA(t) && pingA(l)
  }
}
fn head(ts List[Tree]) Int
  ensures result == 0
{
  match ts {
    [] => 0,
    [first, ..rest] => match first {
      Leaf => head(rest),
      Node(_, v, _) => v
    }
  }
}
fn mirror(t Tree) Tree
  ensures match t { Leaf => result == Leaf, Node(_, v, _) => match result { Leaf => false, Node(_, w, _) => w == v } }
{
  match t {
    Leaf => Leaf,
    Node(l, v, r) => Node(mirror(r), v, mirror(l))
  }
}
`, "-no-try")
	for _, fn := range []string{"viaMap", "pingA", "pingB", "head"} {
		if strings.Contains(out, "proved: "+fn) {
			t.Errorf("%s is proved:\n%s", fn, out)
		}
	}
	for _, want := range []string{"proved: mirror", "counterexample: head (ts = [Node("} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
}

// A member of such a group that is wrong is shown with the tree that breaks
// it, which a run confirms.
func TestACounterexampleInAGroupOverTreesIsRun(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, strings.Replace(exprStmt, "Num(_) => 0", "Num(n) => if n == 7 { 1 } else { 0 }", 1))
	if !strings.Contains(out, "counterexample: expr (e = ") || !strings.Contains(out, "Num(7)") || strings.Contains(out, "proved: ") || code == 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

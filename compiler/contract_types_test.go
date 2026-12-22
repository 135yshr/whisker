package compiler_test

import (
	"strings"
	"testing"
)

// orderTypes declares what the contracts below take: a record holding a list
// of records, a sum, a recursive sum, and a record that cannot be generated.
const orderTypes = `
type Line struct {
  qty Int
  price Int
}

type Order struct {
  id Int
  lines List[Line]
}

type Shape struct {
  Circle(r Float)
  Rect(w Float, h Float)
  Dot
}

type Tree struct {
  Leaf
  Node(left Tree, value Int, right Tree)
}

type Box struct {
  run fn(Int) Int
}
`

// The contract of a function that takes a record, a sum, a recursive sum, an
// Option, a Result, a tuple or a Dict is tried, as one of an Int is.
func TestContractsOfTheNewKindsAreTried(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, orderTypes+`
fn lineCount(o Order) Int
  ensures result >= 0
{
  len(o.lines)
}

fn corners(s Shape) Int
  ensures result >= 0
{
  match s {
    Circle(r) => 0,
    Rect(w, h) => 4,
    Dot => 0
  }
}

fn size(t Tree) Int
  ensures result >= 0
{
  match t {
    Leaf => 0,
    Node(l, v, r) => 1 + size(l) + size(r)
  }
}

fn orZero(o Option[String]) Int
  ensures result >= 0
{
  match o {
    Some(s) => len(s),
    None => 0
  }
}

fn okLen(r Result[String, Int]) Int
  ensures result >= 0
{
  match r {
    Ok(s) => len(s),
    Err(n) => 0
  }
}

fn firstLen(p (String, Int)) Int
  ensures result >= 0
{
  (s, n) := p
  len(s)
}

fn keyCount(d Dict[Int]) Int
  ensures result >= 0
{
  len(keys(d))
}
`, anyTest)
	if failed {
		t.Fatalf("failed:\n%s", out)
	}
	for _, name := range []string{"lineCount", "corners", "size", "orZero", "okLen", "firstLen", "keyCount"} {
		if !strings.Contains(out, "PASS: contract of "+name+" (100 cases)") {
			t.Errorf("contract of %s not passed:\n%s", name, out)
		}
	}
}

// A broken contract over a record is shrunk field by field, and the
// counterexample is written as Whisker writes the value.
func TestABrokenContractOverARecordIsShrunk(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, orderTypes+`
fn few(o Order) Int
  ensures result < 3
{
  len(o.lines)
}
`, anyTest, "WHISKER_PROP_SEED=7")
	if !failed {
		t.Fatalf("should fail:\n%s", out)
	}
	if !strings.Contains(out, "o = Order(0, [Line(0, 0), Line(0, 0), Line(0, 0)])") {
		t.Errorf("not shrunk to the smallest order:\n%s", out)
	}
}

// Some(x) shrinks toward None and a smaller x: the counterexample is the
// smallest Option that breaks the contract.
func TestABrokenContractOverAnOptionIsShrunk(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, `
fn orZero(o Option[Int]) Int
  ensures result >= 0
{
  match o {
    Some(n) => n,
    None => 0
  }
}
`, anyTest, "WHISKER_PROP_SEED=7")
	if !failed || !strings.Contains(out, "o = Some(-1)") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

// A function whose parameters cannot be generated is reported as skipped,
// saying which type, rather than left out without a word.
func TestAContractThatCannotBeTriedIsSkipped(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, orderTypes+`
fn runIt(b Box) Int
  ensures result >= 0
{
  0
}
`, anyTest)
	if failed || !strings.Contains(out, "SKIP: contract of runIt - cannot generate a value of type Box, which holds fn(Int) Int") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

// A contract over a type with no value that ends is skipped, saying so, rather
// than failed for want of an input; a property over one is not built.
func TestAContractOverATypeWithNoEndIsSkipped(t *testing.T) {
	t.Parallel()
	const loop = "\ntype Loop struct {\n  next Loop\n}\n"
	out, failed := runWithCompanion(t, loop+`
fn follow(l Loop) Int
  ensures result >= 0
{
  0
}
`, anyTest)
	if failed || !strings.Contains(out, "SKIP: contract of follow - cannot generate a value of type Loop, a type with no value that ends") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
	_, err := whiskerCompiler().CompileTestToGo(loop+"fn propLoop(l Loop) {\n  assert(true)\n}\n", "p_test.wsk")
	if err == nil || !strings.Contains(err.Error(), "parameter l has a type (Loop, a type with no value that ends) that cannot be generated") {
		t.Errorf("want a cannot-be-generated error, got %v", err)
	}
}

// A property takes the new kinds as its parameters too.
func TestAPropertyTakesARecordAndASum(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, orderTypes, `
fn propOrder(o Order, s Shape, t Tree) {
  assert(o == o && s == s && t == t)
}
`)
	if failed || !strings.Contains(out, "PASS: propOrder (100 cases)") {
		t.Errorf("failed=%v:\n%s", failed, out)
	}
}

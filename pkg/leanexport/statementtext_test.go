package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A proof file records the text of the statements it proves: one that Lean
// reads as it should is not written another way, as its proof would have to
// be made again.
func TestAStatementLeanReadsKeepsItsText(t *testing.T) {
	t.Parallel()
	res := export(t, `fn inOption(a Int, b Int) Option[(Bool, Int)]
  ensures result == Some((a < b, a))
{
  Some((a < b, a))
}

fn guarded(a Int, b Int, p Bool) Int
  ensures result == (match a < b { true if p => 1, _ => 0 })
{
  if (a < b) && p { 1 } else { 0 }
}

fn onLines(xs List[Int], n Int) Bool
  requires len(xs) > 1
  ensures (match n { 0 => xs[0], _ => xs[1] }) == xs[0]
{
  true
}

fn inBranch(ys List[Int], n Int, xs List[Int], p Bool) Int
  requires len(xs) > 1
  ensures result == (match ys { [y] if p => match n { 0 => n, _ => xs[1] }, _ => 3 })
{
  match ys { [y] if p => match n { 0 => n, _ => xs[1] }, _ => 3 }
}

fn numeral(a Int, p Bool) Int
  requires a > 0
  ensures result == (if p { 1 } else { 10 / a })
{
  if p { 1 } else { 10 / a }
}

fn oneNumeral(a Int) Int
  requires a > 0 && a < 9
  ensures result == (match (1, a) { (x, y) => x - y })
{
  1 - a
}

fn nested(xs List[Int], n Int, a Int) Int
  requires len(xs) > 1
  ensures result == (match n { 0 => match a { 1 => 4, _ => a }, _ => xs[1] })
{
  match n { 0 => match a { 1 => 4, _ => a }, _ => xs[1] }
}

fn tuples(xs List[Int], n Int, a Int, q Bool) (Bool, Int)
  requires len(xs) > 1
  ensures result == (match n { 0 => (q, a), _ => (a < 3, xs[0]) })
{
  match n { 0 => (q, a), _ => (a < 3, xs[0]) }
}
`, leanexport.Options{Theorems: true})
	for _, want := range []string{
		"inOption a b == (Option.some (a < b, a) : Option (Bool × Int))",
		"(let __s := a < b; if (__s == true) && p then 1 else 0)",
		"(((match n with\n| 0 => match xs[0]? with | some v => pure v | none => .error .index\n| _ => match xs[1]? with",
		"| [y] => if p then match n with | 0 => pure n | _ => match xs[1]? with | some v => pure v | none => .error .index else (match ys with | _ => pure 3) | _ => pure 3) >>= fun",
		"((((if p then (pure 1) else (if a == 0 then .error .divByZero else pure (Int.tdiv 10 a))) >>= fun",
		"let __s := (1, a); match __s with",
		"| .ok result => ((((match n with | 0 => pure (match a with | 1 => 4 | _ => a) | _ =>",
		"pure (result == __v2)) : Except Whisker.Defect Bool) = .ok true) | .error _ => False := by sorry",
	} {
		if !strings.Contains(res.Source, want) {
			t.Errorf("no statement has %q:\n%s", want, res.Source)
		}
	}
}

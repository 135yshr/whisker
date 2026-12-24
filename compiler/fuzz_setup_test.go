package compiler_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// Every program that builds with `whisker run` builds as a fuzz target too:
// the built-in constructors, the program's own types and the bindings of the
// top level are all there (#301).
func TestAFuzzTargetMayUseWhatAProgramMayUse(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := `type Shape struct {
  Circle(r Int)
  Rect(w Int, h Int)
}

type Even struct { n Int }
  requires n % 2 == 0

type Point struct { x Int, y Int }

limit := 10
origin := Point(0, 0)
testing := 1
assert(limit == 0)

fn half(n Int) Result[Int, String] {
  if n % 2 != 0 { Err("odd") } else { Ok(n / 2) }
}

fn small(n Int) Option[Int] {
  if n > limit { None } else { Some(n) }
}

fn area(s Shape) Int {
  match s { Circle(r) => 3 * r * r, Rect(w, h) => w * h }
}

fn positive(n Int) Int
  requires n > 0
{
  n
}

fn fuzzAll(func Int) {
  seed(3)
  seed(4)

  assert(match half(func) { Ok(q) => q * 2 == func, Err(e) => e == "odd" })
  assert(match small(func) { Some(v) => v <= limit, None => func > limit })
  assertEq(area(Circle(1)) + area(Rect(2, 3)), 9)
  assertEq(Point(1, 2).x + origin.x, 1)
  assertEq(Even(4).n, 4)
  assertEq(positive(testing), 1)
}
`
	path := filepath.Join(t.TempDir(), "fuzz_all.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := fuzzOutput(whiskerCompiler(), path, fuzzTime)

	if err != nil {
		t.Fatalf("fuzz run failed: %v\n%s", err, out)
	}
}

// A binding no target reaches is not made, so one that could not be made here,
// as a file that is not there cannot be read, does not fail the fuzz run.
func TestAFuzzRunMakesOnlyTheBindingsItsTargetsReach(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := `import go "os"

limit := 10
(low, high) := (0, limit)
text := os.readFile("no/such/file")?

fn inRange(n Int) Bool { n >= low && n <= high }

fn size() Int { len(text) }

fn fuzzRange(n Int) {
  seed(3)

  assert(inRange(n) || n < low || n > high)
}
`
	path := filepath.Join(t.TempDir(), "fuzz_unread.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := fuzzOutput(whiskerCompiler(), path, fuzzTime)

	if err != nil {
		t.Fatalf("fuzz run failed: %v\n%s", err, out)
	}
}

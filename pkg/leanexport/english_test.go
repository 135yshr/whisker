package leanexport_test

import (
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// commentAbove is the line above the theorem whose name follows `theorem `
// in the file, without its comment mark.
func commentAbove(t *testing.T, src, theorem string) string {
	t.Helper()
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		rest, ok := strings.CutPrefix(strings.TrimPrefix(l, "protected "), "theorem "+theorem+" ")
		if !ok || rest == "" || i == 0 {
			continue
		}
		c, ok := strings.CutPrefix(lines[i-1], "-- ")
		if !ok {
			t.Fatalf("no comment above %s in:\n%s", theorem, src)
		}
		return c
	}
	t.Fatalf("no theorem %s in:\n%s", theorem, src)
	return ""
}

// [AC1] The theorem of password2 says, in the language's words, what its
// clauses say: every s its requires hold of, and that password2 returns
// without stopping, with a result that is true. [AC2] The comment starts with
// the clause's requirement ID, after "requirement ID:".
func TestATheoremIsSaidInEnglishAboveIt(t *testing.T) {
	t.Parallel()
	r := export(t, `fn allUsable(s String) Bool { filter(toBytes(s), fn(b) { b < 0x21 || b > 0x7e }) == [] }

fn password2(s String) Bool
  requires allUsable(s)
  requires len(s) < 12 || len(s) > 64
  ensures "PASSWORD-2": result
{
  len(s) < 12 || len(s) > 64
}
`, withTheorems)
	want := "requirement ID: PASSWORD-2: For every s such that allUsable(s), and len(s) is less than 12 or greater than 64: password2(s) returns without stopping, and its result is true."
	if got := commentAbove(t, r.Source, "PASSWORD_2"); got != want {
		t.Errorf("comment\n got %q\nwant %q", got, want)
	}
	leanAccepts(t, r.Source)
}

// [AC3] Each operator, a call, a match and a literal has one fixed form, and
// what has none is written as the program wrote it.
func TestEachOperatorHasOneForm(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, params, ret, clause, want string
	}{
		{"compare", "a Int, b Int", "Bool", "a == b && a != 1 && a < 2 && a <= 3 && a > 4 && a >= 5",
			"a is equal to b and not equal to 1 and less than 2 and at most 3 and greater than 4 and at least 5"},
		{"orOfAnd", "a Int, b Int", "Bool", "a > 0 || b > 0 && a < b",
			"a is greater than 0 or (b is greater than 0 and a is less than b)"},
		{"andOfOr", "a Int, b Int", "Bool", "(a > 0 || b > 0) && a < b",
			"(a is greater than 0 or b is greater than 0) and a is less than b"},
		{"noCollapseAcrossValues", "a Int, b Int", "Bool", "a > 0 || b > 0 || b < -5",
			"a is greater than 0 or b is greater than 0 or less than -5"},
		{"boolName", "a Bool, b Bool", "Bool", "a && !b",
			"a is true and b is false"},
		{"notCall", "a Int", "Bool", "!isSmall(a)",
			"not isSmall(a)"},
		{"notCompound", "a Int", "Bool", "!(a > 0 && a < 9)",
			"not (a is greater than 0 and less than 9)"},
		{"arith", "a Int, b Int", "Int", "a + b - 1 == a * b / 2",
			"a plus b minus 1 is equal to a times b divided by 2"},
		{"arithGroups", "a Int, b Int", "Int", "a - (b - 1) == a * (b + 1)",
			"a minus (b minus 1) is equal to a times (b plus 1)"},
		{"remainder", "a Int, b Int", "Int", "a % 2 == 0 && (a + 1) % b * 2 > 0",
			"the remainder of a divided by 2 is equal to 0 and (the remainder of (a plus 1) divided by b) times 2 is greater than 0"},
		{"minus", "a Int, b Int", "Int", "-a <= -1",
			"minus a is at most -1"},
		{"result", "a Int, b Int", "Int", "result >= len([a, b])",
			"its result is at least len([a, b])"},
		{"literals", "a Int, b Int", "Int", `a != 0x7e && b != 100 && "x\n" == "x\n" && true`,
			`a is not equal to 0x7e and b is not equal to 100 and "x\n" is equal to "x\n" and true`},
		{"lambda", "a Int, b Int", "Int", "len(filter([a, b], fn(x Int) { x > 0 })) <= 2",
			"len(filter([a, b], fn(x Int) { x > 0 })) is at most 2"},
		{"compareInEquality", "a Int, b Int", "Bool", "result == (a < b)",
			"its result is equal to (a is less than b)"},
		{"matchWhole", "a Int, b Int", "Int", "match a { 0 => b == 0, 1..9 if b > 0 || b < -1 => true, _ if b == 2 => false, _ => result != a }",
			"when a is 0, b is equal to 0; when a is 1..9 and (b is greater than 0 or less than -1), true; when b is equal to 2, false; otherwise, its result is not equal to a"},
		{"matchOperand", "a Int, b Int", "Int", "b > 0 || match a { 0 => true, _ => false }",
			"b is greater than 0 or (when a is 0, true; otherwise, false)"},
		{"matchValue", "a Int, b Int", "Int", "match a { 0 => 1, _ => 2 } <= 2",
			"(when a is 0, 1; otherwise, 2) is at most 2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "fn isSmall(n Int) Bool { n < 10 }\n\nfn f(" + c.params + ") " + c.ret + "\n  ensures " + c.clause + "\n{\n  " + map[string]string{"Bool": "true", "Int": "a"}[c.ret] + "\n}\n"
			r := export(t, src, withTheorems)
			got := commentAbove(t, r.Source, "f_ensures_1")
			_, said, _ := strings.Cut(got, "returns without stopping, and ")
			if said != c.want+"." {
				t.Errorf("clause %s\n got %q\nwant %q", c.clause, said, c.want+".")
			}
		})
	}
}

// A match on the result reads each arm, with the pattern as it is written.
func TestAMatchOnTheResultIsSaidArmByArm(t *testing.T) {
	t.Parallel()
	r := export(t, `fn firstPos(a Int) Option[Int]
  ensures match result { Some(v) => v > 0, None => a <= 0 }
{
  if a > 0 { Some(a) } else { None }
}
`, withTheorems)
	want := "For every a: firstPos(a) returns without stopping, and when its result is Some(v), v is greater than 0; when its result is None, a is at most 0."
	if got := commentAbove(t, r.Source, "firstPos_ensures_1"); got != want {
		t.Errorf("comment\n got %q\nwant %q", got, want)
	}
}

// A function of no parameters is said of its call alone, and when it has a
// requires, the requires opens the sentence; a field is written as it is, and
// parameters are listed as English lists them.
func TestTheSentenceFollowsTheParameters(t *testing.T) {
	t.Parallel()
	r := export(t, `type Point struct { x Int, y Int }

fn zero() Int
  ensures result == 0
{
  0
}

fn one() Int
  requires zero() == 0
  ensures result > zero()
{
  1
}

fn sum(p Point, a Int, b Int) Int
  requires a >= 0
  requires b >= 0
  requires p.x == 0
  ensures result >= p.x
{
  p.x
}
`, withTheorems)
	for thm, want := range map[string]string{
		"zero_ensures_1": "zero() returns without stopping, and its result is equal to 0.",
		"one_ensures_1":  "When zero() is equal to 0: one() returns without stopping, and its result is greater than zero().",
		"sum_ensures_1":  "For every p, a and b such that a is at least 0, and b is at least 0, and p.x is equal to 0: sum(p, a, b) returns without stopping, and its result is at least p.x.",
	} {
		if got := commentAbove(t, r.Source, thm); got != want {
			t.Errorf("%s\n got %q\nwant %q", thm, got, want)
		}
	}
	leanAccepts(t, r.Source)
}

// [AC4] The comment is a plain line comment: Lean passes over it, and prove
// reads the theorems and definitions of the file and puts each proof in place
// as it did without it. No line of it starts as a marker of whisker's own.
func TestTheCommentIsNotWhatLeanOrProveReads(t *testing.T) {
	t.Parallel()
	r := export(t, `fn double(n Int) Int
  requires n >= 0 && n < 1000
  ensures "DOUBLE-1": result == n + n
  ensures result >= n
{
  n * 2
}
`, withTheorems)
	for _, l := range strings.Split(r.Source, "\n") {
		if strings.HasPrefix(l, "-- whisker:") {
			t.Errorf("a line starts with -- whisker: %q", l)
		}
	}
	f, err := leanprove.Read(r.Source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.Theorems, " ") != "DOUBLE_1 double_ensures_2" || strings.Join(f.Defs, " ") != "double" {
		t.Errorf("theorems %v, definitions %v", f.Theorems, f.Defs)
	}
	got := f.Assemble(leanprove.Proofs{Theorems: map[string]string{"DOUBLE_1": "simp [double]\nomega", "double_ensures_2": "simp [double]\nomega"}})
	want := "-- requirement ID: DOUBLE-1: For every n such that n is at least 0 and less than 1000: double(n) returns without stopping, and its result is equal to n plus n.\nprotected theorem DOUBLE_1 "
	if !strings.Contains(got, want) || strings.Contains(got, ":= by sorry") {
		t.Errorf("want %q and no sorry in:\n%s", want, got)
	}
	leanAccepts(t, r.Source)
}

// A match whose arms are matches, each under a !, is said in time linear in
// its size: each arm's body is said once, in the one form its place wants.
func TestANestedMatchIsSaidOnce(t *testing.T) {
	t.Parallel()
	e := "true"
	for range 30 {
		e = "match b { true => !(" + e + "), _ => false }"
	}
	src := "fn nested(b Bool) Bool\n  ensures " + e + "\n{\n  true\n}\n"
	done := make(chan string, 1)
	go func() {
		r := export(t, src, withTheorems)
		done <- commentAbove(t, r.Source, "nested_ensures_1")
	}()
	select {
	case got := <-done:
		if n := strings.Count(got, "when b is true"); n != 30 {
			t.Errorf("comment says %d arms, want 30:\n%s", n, got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the comment of a match nested 30 deep took over 20s")
	}
}

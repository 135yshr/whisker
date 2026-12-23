package leanexport_test

import (
	"strings"
	"testing"
)

// A continue in a fold ends the iteration: it is written as the end of the
// body is, the call of the loop's definition at the next index with what the
// loop carries there, and the statements after the if run in its other branch
// only.
func TestAGoContinueInAFoldCallsTheNextIteration(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func SumPos(xs []int) int {\n\ts := 0\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tcontinue\n\t\t}\n\t\ts += x\n\t}\n\treturn s\n}\n",
		"fn sumPos(xs List[Int]) Int { lib.sumPos(xs) }\n")
	wants(t, r,
		"    if x < 0 then\n"+
			"      lib.SumPos.loop1 «range#1» hi (k + 1) s\n"+
			"    else\n"+
			"      let s : Int64 := s + x\n"+
			"      lib.SumPos.loop1 «range#1» hi (k + 1) s\n",
		"termination_by (hi - k).toNat\ndecreasing_by all_goals omega\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.SumPos [1, -2, 3]", "4"},
		[2]string{"lib.SumPos [-1, -2]", "0"},
		[2]string{"lib.SumPos []", "0"},
	)
}

// A break in a fold ends the loop: the definition gives what the loop carries
// there, all of it, and does not call itself again.
func TestAGoBreakInAFoldGivesWhatItCarries(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func SumUntil(xs []int) int {\n\ts, n := 0, 0\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak\n\t\t}\n\t\ts += x\n\t\tn++\n\t}\n\treturn s*100 + n\n}\n",
		"fn sumUntil(xs List[Int]) Int { lib.sumUntil(xs) }\n")
	wants(t, r,
		"    if x < 0 then\n"+
			"      (s, n)\n"+
			"    else\n"+
			"      let s : Int64 := s + x\n",
		"      lib.SumUntil.loop1 «range#1» hi (k + 1) s n\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.SumUntil [1, 2, -3, 4]", "302"},
		[2]string{"lib.SumUntil [5, 6]", "1102"},
		[2]string{"lib.SumUntil [-1, 9]", "0"},
		[2]string{"lib.SumUntil []", "0"},
	)
}

// A break in a search ends the loop with none, as if it had run to its end
// without returning, and the function goes on after the loop.
func TestAGoBreakInASearchGivesNone(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func FirstEven(xs []int) int {\n\tfor i, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak\n\t\t}\n\t\tif x%2 == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}\n",
		"fn firstEven(xs List[Int]) Int { lib.firstEven(xs) }\n")
	wants(t, r,
		"    if x < 0 then\n"+
			"      none\n"+
			"    else\n",
		"        lib.FirstEven.loop1 «range#1» hi (k + 1)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.FirstEven [1, 3, 4]", "2"},
		[2]string{"lib.FirstEven [1, -1, 2]", "-1"},
		[2]string{"lib.FirstEven [2]", "0"},
		[2]string{"lib.FirstEven []", "-1"},
	)
}

// A continue in a search goes on to the next index, past what the body would
// return there.
func TestAGoContinueInASearchCallsTheNextIteration(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func FirstOddFrom(xs []int, start int) int {\n\tfor i, x := range xs {\n\t\tif i < start {\n\t\t\tcontinue\n\t\t}\n\t\tif x%2 != 0 {\n\t\t\treturn x\n\t\t}\n\t}\n\treturn 0\n}\n",
		"fn firstOddFrom(xs List[Int], start Int) Int { lib.firstOddFrom(xs, start) }\n")
	wants(t, r,
		"    if i < start then\n"+
			"      lib.FirstOddFrom.loop1 start «range#1» hi (k + 1)\n"+
			"    else\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.FirstOddFrom [1, 2, 3, 5] 1", "3"},
		[2]string{"lib.FirstOddFrom [1, 2, 3, 5] 0", "1"},
		[2]string{"lib.FirstOddFrom [1, 2, 3, 5] 4", "0"},
		[2]string{"lib.FirstOddFrom [2, 4] 0", "0"},
	)
}

// A break and a continue in an inner loop are of the inner loop: they end its
// iteration or itself, written in its own definition, and the outer loop goes
// on from what the inner one leaves; a break after the inner loop ends the
// outer one.
func TestAGoBreakAndContinueInAnInnerLoopAreOfThatLoop(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Rows(m int, xs []int) int {\n\tt := 0\n\tfor i := 0; i < m; i++ {\n\t\tfor _, x := range xs {\n\t\t\tif x == i {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tif x > i+2 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\tt += x\n\t\t}\n\t\tif t > 10 {\n\t\t\tbreak\n\t\t}\n\t}\n\treturn t\n}\n",
		"fn rows(m Int, xs List[Int]) Int { lib.rows(m, xs) }\n")
	wants(t, r,
		"    if x == i then\n"+
			"      lib.Rows.loop2 i «range#1» hi (k + 1) t\n"+
			"    else\n"+
			"      if x > i + 2 then\n"+
			"        t\n"+
			"      else\n",
		"    if t > 10 then\n"+
			"      t\n"+
			"    else\n"+
			"      lib.Rows.loop1 xs hi (k + 1) t\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Rows 3 [1, 2, 3, 9, 1]", "12"},
		[2]string{"lib.Rows 5 [1, 2, 3, 9, 1]", "12"},
		[2]string{"lib.Rows 1 [0, 2, 1]", "3"},
		[2]string{"lib.Rows 0 [1]", "0"},
		[2]string{"lib.Rows 2 []", "0"},
	)
}

// A break in a search inside a search ends the inner one with none: the outer
// one goes on to its next index, and does not return.
func TestAGoBreakInAnInnerSearchGoesOnInTheOuterOne(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Pair(xs []int, t int) int {\n\tfor i := 0; i < len(xs); i++ {\n\t\tfor j := i + 1; j < len(xs); j++ {\n\t\t\tif xs[j] < 0 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\tif xs[i]+xs[j] == t {\n\t\t\t\treturn i*10 + j\n\t\t\t}\n\t\t}\n\t}\n\treturn -1\n}\n",
		"fn pair(xs List[Int], t Int) Int { lib.pair(xs, t) }\n")
	wants(t, r,
		"      pure none\n",
		"    | none =>\n      lib.Pair.loop1 xs t hi (k + 1)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Pair [1, -1, 2, 3] 5", "Except.ok 23"},
		[2]string{"lib.Pair [1, -1, 2, 3] 3", "Except.ok (-1)"},
		[2]string{"lib.Pair [1, -1, 2, 3] 1", "Except.ok 12"},
		[2]string{"lib.Pair [] 0", "Except.ok (-1)"},
	)
}

// A loop whose body breaks on every path never calls itself again: its
// definition is not recursive, and carries no termination proof.
func TestAGoLoopThatAlwaysBreaksIsNotRecursive(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func First(xs []int) int {\n\tf := -1\n\tfor _, x := range xs {\n\t\tf = x\n\t\tbreak\n\t}\n\treturn f\n}\n",
		"fn first(xs List[Int]) Int { lib.first(xs) }\n")
	wants(t, r,
		"    let f : Int64 := x\n"+
			"    f\n"+
			"  else\n"+
			"    f\n\n",
	)
	if strings.Contains(r.Source, "termination_by") {
		t.Errorf("a loop that always breaks has a termination proof:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.First [4, 5]", "4"},
		[2]string{"lib.First []", "-1"},
	)
}

package leanexport_test

import "testing"

// A loop inside a fold is a definition of its own, numbered after the loop it
// is in, with its own termination proof. It takes the outer loop's index as
// its bound reads it (the outer index is a variable of the outer body), and
// carries what both carry: the outer loop binds it again to what the inner one
// leaves.
func TestAGoFoldInsideAFoldIsADefinitionOfItsOwn(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Pairs(n int) int {\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\tfor j := i; j < n; j++ {\n\t\t\ts += j\n\t\t}\n\t}\n\treturn s\n}\n",
		"fn pairs(n Int) Int { lib.pairs(n) }\n")
	wants(t, r,
		"def lib.Pairs.loop2 (hi : Int) (k : Int) (s : Int64) : Int64 :=\n"+
			"  if k < hi then\n"+
			"    let j : Int64 := Int64.ofInt k\n"+
			"    let s : Int64 := s + j\n"+
			"    lib.Pairs.loop2 hi (k + 1) s\n"+
			"  else\n"+
			"    s\n"+
			"termination_by (hi - k).toNat\n"+
			"decreasing_by all_goals omega\n\n"+
			"def lib.Pairs.loop1 (n : Int64) (hi : Int) (k : Int) (s : Int64) : Int64 :=\n"+
			"  if k < hi then\n"+
			"    let i : Int64 := Int64.ofInt k\n"+
			"    let s := lib.Pairs.loop2 n.toInt i.toInt s\n"+
			"    lib.Pairs.loop1 n hi (k + 1) s\n"+
			"  else\n"+
			"    s\n"+
			"termination_by (hi - k).toNat\n"+
			"decreasing_by all_goals omega\n",
		"  let s := lib.Pairs.loop1 n n.toInt 0 s\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Pairs 3", "8"},
		[2]string{"lib.Pairs 0", "0"},
		[2]string{"lib.Pairs (-2)", "0"},
	)
}

// A loop inside a loop may carry a variable declared in the outer body, and
// range over a slice: the outer body holds the slice and hands it, the outer
// index and what it carries to the inner loop's definition.
func TestAGoRangeInsideALoopCarriesALocalOfTheOuterBody(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Rows(n int, xs []int) int {\n\tbest := 0\n\tfor i := 0; i < n; i++ {\n\t\tc := 0\n\t\tfor _, x := range xs {\n\t\t\tc += x * i\n\t\t}\n\t\tif c > best {\n\t\t\tbest = c\n\t\t}\n\t}\n\treturn best\n}\n",
		"fn rows(n Int, xs List[Int]) Int { lib.rows(n, xs) }\n")
	wants(t, r,
		"def lib.Rows.loop2 (i : Int64) («range#1» : List Int64) (hi : Int) (k : Int) (c : Int64) : Int64 :=\n",
		"    let c : Int64 := c + x * i\n    lib.Rows.loop2 i «range#1» hi (k + 1) c\n",
		"def lib.Rows.loop1 (xs : List Int64) (hi : Int) (k : Int) (best : Int64) : Int64 :=\n",
		"    let c : Int64 := 0\n"+
			"    let «range#1» : List Int64 := xs\n"+
			"    let c := lib.Rows.loop2 i «range#1» (Int64.ofNat «range#1».length).toInt 0 c\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Rows 3 [1, 2]", "6"},
		[2]string{"lib.Rows 2 [-1]", "0"},
		[2]string{"lib.Rows 2 []", "0"},
	)
}

// A search inside a search returns from both: where the inner one gives some
// value, the outer one gives it too, and the function returns it.
func TestAGoSearchInsideASearchReturnsFromBoth(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Find(xs []int, t int) int {\n\tfor i := 0; i < len(xs); i++ {\n\t\tfor j := i + 1; j < len(xs); j++ {\n\t\t\tif xs[i]+xs[j] == t {\n\t\t\t\treturn i*1000 + j\n\t\t\t}\n\t\t}\n\t}\n\treturn -1\n}\n",
		"fn find(xs List[Int], t Int) Int { lib.find(xs, t) }\n")
	wants(t, r,
		"def lib.Find.loop2 (xs : List Int64) (t : Int64) (i : Int64) (hi : Int) (k : Int) : Except Whisker.Defect (Option Int64) := do\n",
		"      pure (some (i * 1000 + j))\n    else\n      lib.Find.loop2 xs t i hi (k + 1)\n",
		"def lib.Find.loop1 (xs : List Int64) (t : Int64) (hi : Int) (k : Int) : Except Whisker.Defect (Option Int64) := do\n"+
			"  if k < hi then\n"+
			"    let i : Int64 := Int64.ofInt k\n"+
			"    let __v1 : Option Int64 ← lib.Find.loop2 xs t i (Int64.ofNat xs.length).toInt (i + 1).toInt\n"+
			"    match __v1 with\n"+
			"    | some r => pure (some r)\n"+
			"    | none =>\n"+
			"      lib.Find.loop1 xs t hi (k + 1)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Find [1, 2, 3] 5", "Except.ok 1002"},
		[2]string{"lib.Find [1, 2] 9", "Except.ok (-1)"},
		[2]string{"lib.Find.loop2 [1, 2] 3 5 2 1", "Except.error (Whisker.Defect.index)"},
	)
}

// A fold inside a search runs to its end in each iteration of the search, and
// the search goes on from what it leaves.
func TestAGoFoldInsideASearchRunsInEachIteration(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Over(xs []int, lim int) int {\n\tfor i := 0; i < len(xs); i++ {\n\t\tc := 0\n\t\tfor j := 0; j < i; j++ {\n\t\t\tc += xs[j]\n\t\t}\n\t\tif c > lim {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}\n",
		"fn over(xs List[Int], lim Int) Int { lib.over(xs, lim) }\n")
	wants(t, r,
		"def lib.Over.loop2 (xs : List Int64) (hi : Int) (k : Int) (c : Int64) : Except Whisker.Defect Int64 := do\n",
		"    let c : Int64 := 0\n"+
			"    let c ← lib.Over.loop2 xs i.toInt 0 c\n"+
			"    if c > lim then\n"+
			"      pure (some i)\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Over [5, 1, 7] 5", "Except.ok 2"},
		[2]string{"lib.Over [1] 3", "Except.ok (-1)"},
	)
}

// Loops nest to any depth: each is a definition of its own, and takes the
// indexes of the loops it is in that it reads.
func TestAGoLoopNestsToAnyDepth(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Triples(n int) int {\n\tc := 0\n\tfor i := 0; i < n; i++ {\n\t\tfor j := i + 1; j < n; j++ {\n\t\t\tfor k := j + 1; k < n; k++ {\n\t\t\t\tc++\n\t\t\t}\n\t\t}\n\t}\n\treturn c\n}\n",
		"fn triples(n Int) Int { lib.triples(n) }\n")
	wants(t, r,
		"def lib.Triples.loop3 (hi : Int) (k2 : Int) (c : Int64) : Int64 :=\n",
		"    let j : Int64 := Int64.ofInt k2\n    let c := lib.Triples.loop3 n.toInt (j + 1).toInt c\n",
		"    let i : Int64 := Int64.ofInt k2\n    let c := lib.Triples.loop2 n n.toInt (i + 1).toInt c\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Triples 4", "4"},
		[2]string{"lib.Triples 5", "10"},
	)
}

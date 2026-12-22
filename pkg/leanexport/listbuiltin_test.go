package leanexport_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// [AC1] len of a list is its length, an Int, as len of a string is.
func TestLenOfAListIsItsLength(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn size(xs List[Int]) Int { len(xs) }\n\nfn rows(xss List[List[Bool]]) Int { len(xss) + 0 }\n",
		"def size (xs : List Int) : Int := (xs.length : Int)\n",
		"(xss.length : Int) + 0",
	)
	leanEvals(t, r.Source, [2]string{"size [1, 2, 3]", "3"}, [2]string{"size []", "0"})
}

// [AC2] [AC6] map, parMap and filter are List.map and List.filter, the
// lambda a fun whose parameter has the type the checker gave it, and the
// list the type the checker gave it, so that a numeral the lambda gives is
// an Int.
func TestMapAndFilterAreListMapAndListFilter(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn halves(xs List[Int]) List[Int] { map(xs, fn(x) { x / 2 }) }\n\n"+
		"fn zeros(xs List[Int]) List[Int] { parMap(xs, fn(x) { 0 }) }\n\n"+
		"fn above(xs List[Int], k Int) List[Int] { filter(xs, fn(x) { x > k }) }\n",
		"def halves (xs : List Int) : List Int := (List.map (fun (x : Int) => Int.tdiv x 2) xs : List Int)\n",
		"def zeros (xs : List Int) : List Int := (List.map (fun (x : Int) => 0) xs : List Int)\n",
		"def above (xs : List Int) (k : Int) : List Int := List.filter (fun (x : Int) => x > k) xs\n",
	)
	leanEvals(t, r.Source,
		[2]string{"halves [-7, 4]", "[-3, 2]"},
		[2]string{"zeros [5, 6]", "[0, 0]"},
		[2]string{"above [1, 5, 2, 7] 2", "[5, 7]"},
	)
}

// [AC2] A lambda that can stop makes map List.mapM and filter List.filterM,
// which go through the list in order and give the first .error, where the
// program stops at the first element it stops on: [0, 2^62] stops on the
// division by zero, and [2^62, 0] on the overflow.
func TestALambdaThatCanStopGoesThroughMapM(t *testing.T) {
	t.Parallel()
	const pred = "fn(x) { x * 2 / x > 0 }"
	r := wantsWhisker(t, "fn doubled(xs List[Int]) List[Int] { map(xs, fn(x) { x * 2 / x }) }\n\n"+
		"fn kept(xs List[Int]) List[Int] { filter(xs, "+pred+") }\n\n"+
		"fn par(xs List[Int]) List[Int] { parMap(xs, fn(x) { x * 2 / x }) }\n",
		"def doubled (xs : List Int) : Except Whisker.Defect (List Int) := do\n  List.mapM (fun (x : Int) => do\n    if x * 2 < -2 ^ 63 || x * 2 >= 2 ^ 63 then .error .overflow\n    if x == 0 then .error .divByZero\n",
		"def kept (xs : List Int) : Except Whisker.Defect (List Int) := do\n  List.filterM (fun (x : Int) => do\n",
		"def par (xs : List Int) : Except Whisker.Defect (List Int) := do\n  List.mapM (fun (x : Int) => do\n",
	)
	big := "4611686018427387904"
	leanEvals(t, r.Source,
		[2]string{"doubled [1, 3]", "Except.ok [2, 2]"},
		[2]string{"doubled [0, " + big + "]", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"doubled [" + big + ", 0]", "Except.error (Whisker.Defect.overflow)"},
		[2]string{"kept [1, 3]", "Except.ok [1, 3]"},
		[2]string{"kept [0, " + big + "]", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"kept [" + big + ", 0]", "Except.error (Whisker.Defect.overflow)"},
		[2]string{"par [" + big + ", 0]", "Except.error (Whisker.Defect.overflow)"},
	)
}

// [AC3] fold folds from the left, the function taking what was folded so
// far and then the element, as the runtime does: putting each string in front
// of what was folded reverses them. A numeral init is an Int, and a function
// that can stop makes it List.foldlM.
func TestFoldFoldsFromTheLeft(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn rev(xs List[String]) String { fold(xs, \"\", fn(acc, x) { x + acc }) }\n\n"+
		"fn digits(xs List[Int]) Int { fold(xs, 0, fn(acc, x) { acc * 10 + x }) }\n",
		"def rev (xs : List Whisker.Bytes) : Whisker.Bytes := List.foldl (fun (acc : Whisker.Bytes) (x : Whisker.Bytes) => x ++ acc) ([] : Whisker.Bytes) xs\n",
		"def digits (xs : List Int) : Except Whisker.Defect Int := do\n  List.foldlM (fun (acc : Int) (x : Int) => do\n",
		") (0 : Int) xs\n",
	)
	leanEvals(t, r.Source,
		[2]string{"rev [[97], [98], [99]]", "[99, 98, 97]"},
		[2]string{"digits [1, 2, 3]", "Except.ok 123"},
		[2]string{"digits [9223372036854775807, 1]", "Except.error (Whisker.Defect.overflow)"},
	)
}

// [AC4] toBytes is the list of the bytes of the string, each an Int from 0 to
// 255, as the checker types it: a byte that is not valid UTF-8 too.
func TestToBytesIsTheBytesAsInts(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn bytes(s String) List[Int] { toBytes(s) }\n\nfn accent() List[Int] { toBytes(\"é\") }\n",
		"def bytes (s : Whisker.Bytes) : List Int := List.map (fun (b : UInt8) => (b.toNat : Int)) s\n",
	)
	leanEvals(t, r.Source,
		[2]string{"bytes [0, 255, 33]", "[0, 255, 33]"},
		[2]string{"accent", "[195, 169]"},
	)
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n",
		"\nexample (s : Whisker.Bytes) : ∀ b ∈ bytes s, 0 ≤ b ∧ b < 256 := by\n"+
			"  intro b hb\n  simp only [bytes, List.mem_map] at hb\n  obtain ⟨c, _, rfl⟩ := hb\n  have := c.toNat_lt\n  omega\n\nend Whisker\n", 1))
}

// [AC5] xs[i] is the element at i, and .error .index where i is negative or
// past the end, as the program stops there; a literal index that is not
// negative asks only whether it is past the end. A contract that indexes is
// written into Except too.
func TestAnIndexOutOfRangeGivesErrorIndex(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn at(xs List[Int], i Int) Int\n  requires i >= 0 && i < len(xs)\n  ensures result == xs[i]\n{\n  xs[i]\n}\n\n"+
		"fn first(xs List[String]) String { xs[0] }\n",
		"def «at» (xs : List Int) (i : Int) : Except Whisker.Defect Int := do\n  if i < 0 then .error .index\n  match xs[i.toNat]? with | some v => pure v | none => .error .index\n",
		"def first (xs : List Whisker.Bytes) : Except Whisker.Defect Whisker.Bytes := do\n  match xs[0]? with | some v => pure v | none => .error .index\n",
	)
	leanEvals(t, r.Source,
		[2]string{"«at» [4, 5] 1", "Except.ok 5"},
		[2]string{"«at» [4, 5] 2", "Except.error (Whisker.Defect.index)"},
		[2]string{"«at» [4, 5] (-1)", "Except.error (Whisker.Defect.index)"},
		[2]string{"first []", "Except.error (Whisker.Defect.index)"},
	)
}

// [AC5] An index that is a UInt, a literal or not, skips the function: the
// runtime takes only an Int as a list's index and stops on a UInt one whatever
// its value, so the element at it is never what the program gives. A function
// beside it that indexes with an Int is still written, and runs in Lean.
func TestAUIntIndexSkipsTheFunction(t *testing.T) {
	t.Parallel()
	r := export(t, "fn at(xs List[Int], u UInt) Int { xs[u] }\n\n"+
		"fn second(xs List[Int]) Int { xs[1u] }\n\n"+
		"fn first(xs List[Int]) Int { xs[0] }\n", leanexport.Options{Theorems: true})
	for fn, want := range map[string]string{
		"at":     "the index in xs[u] is a UInt, on which the program stops, as a list's index is an Int",
		"second": "the index in xs[1u] is a UInt, on which the program stops, as a list's index is an Int",
	} {
		if got := reasonFor(r, fn); got != want {
			t.Errorf("%s: skipped for %q, want %q", fn, got, want)
		}
	}
	if got := reasonFor(r, "first"); got != "" {
		t.Errorf("first: skipped for %q", got)
	}
	leanEvals(t, r.Source,
		[2]string{"first [4, 5]", "Except.ok 4"},
		[2]string{"first []", "Except.error (Whisker.Defect.index)"},
	)
}

// [AC6] A lambda's parameters have the types the checker gave them, a lambda
// of a block is written as a function's body is, a lambda may use the
// function's parameters, and a function of the program may be handed as it
// is, by its name.
func TestALambdaIsAFunOfTheCheckersTypes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn twice(x Int) Int { x * 2 }\n\n"+
		"fn doubled(xs List[Int]) List[Int] { map(xs, twice) }\n\n"+
		"fn sums(xss List[List[Int]], k Int) List[Int] {\n  map(xss, fn(xs) {\n    s := fold(xs, k, fn(acc, x) { acc + x })\n    s - k\n  })\n}\n\n"+
		"fn lens(xss List[List[Bool]]) List[Int] { map(xss, fn(xs) { len(xs) }) }\n",
		"def doubled (xs : List Int) : Except Whisker.Defect (List Int) := do\n  List.mapM twice xs\n",
		"List.mapM (fun (xs : List Int) => do\n",
		": Int ← do\n      List.foldlM (fun (acc : Int) (x : Int) => do\n",
		"def lens (xss : List (List Bool)) : List Int := (List.map (fun (xs : List Bool) => (xs.length : Int)) xss : List Int)\n",
	)
	leanEvals(t, r.Source,
		[2]string{"doubled [1, 2]", "Except.ok [2, 4]"},
		[2]string{"sums [[1, 2], [3]] 10", "Except.ok [3, 3]"},
		[2]string{"lens [[true], []]", "[1, 0]"},
	)
}

// [AC6] A lambda in a contract is written on the theorem's one line, into
// Except where it can stop.
func TestALambdaInAContractIsOnOneLine(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn inc(xs List[Int]) List[Int]\n  ensures len(map(xs, fn(x) { x + 1 })) == len(result)\n  ensures len(filter(result, fn(y) { y > 0 })) >= 0\n{\n  map(xs, fn(x) { x + 1 })\n}\n",
		"(List.mapM (fun (x : Int) => if x + 1 < -2 ^ 63 || x + 1 >= 2 ^ 63 then .error .overflow else pure (x + 1)) xs) >>= fun (__v1 : List Int) => pure ((__v1.length : Int) == (result.length : Int))",
		"(((List.filter (fun (y : Int) => y > 0) result).length : Int) >= 0)",
	)
}

// A lambda's parameter, or a name a pattern binds, in an ensures clause may
// be called as the function or one of its parameters: `result` written there
// is still the value the function returns, named before the clause, and not
// an application that the name bound there would take for its own. Each
// clause here is false, and Lean proves it so: with the application written
// in the lambda, the first would hold of every x, the second would not be
// well-typed, and the third would hold of x = 1. A function that can stop
// names its value in the .ok arm after a lambda's parameter called result.
func TestResultInsideALambdaIsNotTakenByItsParameter(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn same(x Int) Int\n  ensures map([0], fn(x) { result }) == [0]\n{ x }\n\n"+
		"fn kept(x Int) Int\n  ensures filter([1], fn(kept) { kept > result }) == []\n{ x }\n\n"+
		"fn first(x Int) Int\n  ensures match (0, x) { (x, _) => x == result }\n{ x }\n\n"+
		"fn half(x Int, y Int) Int\n  requires y != 0\n  ensures map([0], fn(result) { result + 1 }) == [result]\n{ x / y }\n",
		"theorem same_ensures_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : let result := same x; (List.map (fun (x : Int) => result) ([0] : List Int) : List Int) == ([0] : List Int) := by sorry\n",
		": let result := kept x; List.filter (fun (kept : Int) => kept > result) ([1] : List Int) == [] := by sorry\n",
		": let result := first x; ",
		"match half x y with | .ok result_ => ((((List.mapM (fun (result : Int) => if result_ + 1 < -2 ^ 63",
	)
	leanRefutes(t, r.Source, "same_ensures_1", "have h1 := h 1 (by decide)", "revert h1", "decide")
	leanRefutes(t, r.Source, "kept_ensures_1", "have h1 := h 0 (by decide)", "revert h1", "decide")
	leanRefutes(t, r.Source, "first_ensures_1", "have h1 := h 1 (by decide)", "revert h1", "decide")
	leanRefutes(t, r.Source, "half_ensures_1", "have h1 := h 1 1 (by decide) (by decide) (by decide)",
		"have hg : half 1 1 = .ok 1 := rfl", "rw [hg] at h1", "cases h1")
}

// leanRefutes has Lean prove, when lean is on the PATH, that the theorem thm
// of the file is false: it is replaced by one that states the negation of its
// statement, over its parameters and hypotheses, and proves it by the
// tactics, after `intro h` takes the statement as h.
func leanRefutes(t *testing.T, src, thm string, tactics ...string) {
	t.Helper()
	head := "theorem " + thm + " "
	start := strings.Index(src, head)
	if start < 0 {
		t.Fatalf("no theorem %s in:\n%s", thm, src)
	}
	rest := src[start+len(head):]
	end := strings.Index(rest, " := by sorry\n")
	if end < 0 {
		t.Fatalf("theorem %s is not left to sorry:\n%s", thm, src)
	}
	line := rest[:end]
	// The binders end at the first " : " outside parentheses.
	depth, cut := 0, -1
	for i := 0; i < len(line)-1 && cut < 0; i++ {
		switch line[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ':':
			if depth == 0 && i > 0 && line[i-1] == ' ' && line[i+1] == ' ' {
				cut = i
			}
		}
	}
	if cut < 0 {
		t.Fatalf("no statement in theorem %s: %s", thm, line)
	}
	refuted := fmt.Sprintf("theorem %s_refuted : ¬ ∀%s, (%s) := by\n  intro h\n  %s\n",
		thm, line[:cut-1], line[cut+2:], strings.Join(tactics, "\n  "))
	leanTakesWhole(t, src[:start]+refuted+rest[end+len(" := by sorry\n"):])
}

// [AC8] Any other builtin skips the function, with the builtin named, and so
// does a builtin handed to map as a function.
func TestAnotherBuiltinIsNamed(t *testing.T) {
	t.Parallel()
	r := export(t, "fn flat(xs List[Int]) List[Int] { flatMap(xs, fn(x) { [x, x] }) }\n\n"+
		"fn shown(x Int) String { toString(x) }\n\n"+
		"fn names(xs List[Int]) List[String] { map(xs, toString) }\n\n"+
		"fn sorted(xs List[Int]) List[Int] { sort(xs) }\n", leanexport.Options{})
	for fn, want := range map[string]string{
		"flat":   "it calls the builtin flatMap, which is not written yet",
		"shown":  "it calls the builtin toString, which is not written yet",
		"names":  "it hands the builtin toString to map, which is not written yet",
		"sorted": "it calls the builtin sort, which is not written yet",
	} {
		if got := reasonFor(r, fn); got != want {
			t.Errorf("%s: skipped for %q, want %q", fn, got, want)
		}
	}
}

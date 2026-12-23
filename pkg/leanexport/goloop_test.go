package leanexport_test

import (
	"os"
	"strings"
	"testing"
)

// noteRecursion is the note of a file with a definition whose termination
// is left for the proof to show.
const noteRecursion = "Some functions are recursive"

// [AC1] [AC3] A loop whose body returns and assigns nothing declared outside
// it, a search, is a definition of its own, recursive on a counter from the
// loop's start up to its bound: it gives some of what the first iteration that
// returns returns, or none, and the function goes on after the loop. It
// writes its own termination proof, which Lean takes as it stands, and the
// file asks for none. A byte read out of range stops it with .error .index,
// once though the condition reads it twice.
func TestAGoSearchLoopIsARecursiveDefinition(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Printable(s string) bool {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] < 0x21 || s[i] > 0x7e {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}\n",
		"fn printable(s String) Bool\n  ensures len(s) == 0 || result || !result\n{\n  lib.printable(s)\n}\n")
	wants(t, r,
		"def lib.Printable.loop1 (s : Whisker.Bytes) (hi : Int) (k : Int) : Except Whisker.Defect (Option Bool) := do\n"+
			"  if k < hi then\n"+
			"    let i : Int64 := Int64.ofInt k\n"+
			"    if i.toInt < 0 || i.toInt >= s.length then .error .index\n"+
			"    if s[i.toInt.toNat]! < 33 || s[i.toInt.toNat]! > 126 then\n"+
			"      pure (some false)\n"+
			"    else\n"+
			"      lib.Printable.loop1 s hi (k + 1)\n"+
			"  else\n"+
			"    pure none\n"+
			"termination_by (hi - k).toNat\n"+
			"decreasing_by all_goals omega\n\n"+
			"def lib.Printable (s : Whisker.Bytes) : Except Whisker.Defect Bool := do\n"+
			"  let __v1 : Option Bool ← lib.Printable.loop1 s (Int64.ofNat s.length).toInt 0\n"+
			"  match __v1 with\n"+
			"  | some r => pure r\n"+
			"  | none =>\n"+
			"    pure true\n",
		"theorem printable_ensures_1",
	)
	if strings.Contains(r.Source, noteRecursion) {
		t.Errorf("the file asks for a termination proof of the loop:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Printable ([104, 105] : Whisker.Bytes)", "Except.ok true"},
		[2]string{"lib.Printable ([104, 32, 105] : Whisker.Bytes)", "Except.ok false"},
		[2]string{"lib.Printable ([] : Whisker.Bytes)", "Except.ok true"},
		[2]string{"lib.Printable.loop1 ([104, 105] : Whisker.Bytes) 3 (-1)", "Except.error (Whisker.Defect.index)"},
	)
}

// [AC1] `for i := range n` runs i from 0 up to n, and what the body returns
// is the function's; a loop whose body never returns is still written, and
// gives none.
func TestAGoRangeOverAnIntegerIsASearch(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Find(s string, b byte) int {\n\tfor i := range len(s) {\n\t\tif s[i] == b {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}\n\n"+
			"func Check(n, d int) int {\n\tfor range n {\n\t\t_ = 100 / d\n\t}\n\treturn n\n}\n",
		"fn find(s String, b Int) Int { lib.find(s, b) }\n\nfn check(n Int, d Int) Int { lib.check(n, d) }\n")
	wants(t, r,
		"def lib.Find.loop1 (s : Whisker.Bytes) (b : UInt8) (hi : Int) (k : Int) : Except Whisker.Defect (Option Int64) := do\n",
		"    if s[i.toInt.toNat]! == b then\n      pure (some i)\n    else\n      lib.Find.loop1 s b hi (k + 1)\n",
		"  match __v1 with\n  | some r => pure r\n  | none =>\n    pure (-1)\n",
		"def lib.Check.loop1 (d : Int64) (hi : Int) (k : Int) : Except Whisker.Defect (Option Int64) := do\n"+
			"  if k < hi then\n    if d == 0 then .error .divByZero\n    lib.Check.loop1 d hi (k + 1)\n  else\n    pure none\n",
		"  let __v1 : Option Int64 ← lib.Check.loop1 d n.toInt 0\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Find ([1, 2, 3, 2] : Whisker.Bytes) 2", "Except.ok 1"},
		[2]string{"lib.Find ([1, 2, 3] : Whisker.Bytes) 9", "Except.ok (-1)"},
		[2]string{"lib.Check 3 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"lib.Check 0 0", "Except.ok 0"},
		[2]string{"lib.Check 3 7", "Except.ok 3"},
	)
}

// [AC2] [AC3] A loop whose body assigns variables declared outside it, a
// fold, carries them from one iteration to the next: they are parameters of
// its definition after the counter, given back as the loop leaves them, and
// bound again after it. A counter of an unsigned index is a Nat. A
// definition that cannot stop returns its value as it is.
func TestAGoFoldLoopCarriesItsVariables(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Sum(n uint8) uint32 {\n\tvar acc uint32\n\tc := int32(0)\n\tfor i := range n {\n\t\tacc += uint32(i)\n\t\tif i > 3 {\n\t\t\tc++\n\t\t}\n\t}\n\treturn acc + uint32(c)\n}\n\n"+
			"func Count(s string, b byte) int {\n\tn := 0\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] == b {\n\t\t\tn++\n\t\t}\n\t}\n\treturn n\n}\n",
		"fn sum(n Int) Int { lib.sum(n) }\n\nfn count(s String, b Int) Int { lib.count(s, b) }\n")
	wants(t, r,
		"def lib.Sum.loop1 (hi : Nat) (k : Nat) (acc : UInt32) (c : Int32) : UInt32 × Int32 :=\n"+
			"  if k < hi then\n"+
			"    let i : UInt8 := UInt8.ofNat k\n"+
			"    let acc : UInt32 := acc + UInt32.ofNat i.toNat\n"+
			"    if i > 3 then\n"+
			"      let c : Int32 := c + 1\n"+
			"      lib.Sum.loop1 hi (k + 1) acc c\n"+
			"    else\n"+
			"      lib.Sum.loop1 hi (k + 1) acc c\n"+
			"  else\n"+
			"    (acc, c)\n"+
			"termination_by hi - k\n"+
			"decreasing_by all_goals omega\n\n"+
			"def lib.Sum (n : UInt8) : UInt32 :=\n"+
			"  let acc : UInt32 := 0\n"+
			"  let c : Int32 := 0\n"+
			"  let (acc, c) := lib.Sum.loop1 n.toNat 0 acc c\n"+
			"  acc + UInt32.ofInt c.toInt\n",
		"def lib.Count.loop1 (s : Whisker.Bytes) (b : UInt8) (hi : Int) (k : Int) (n : Int64) : Except Whisker.Defect Int64 := do\n",
		"      let n : Int64 := n + 1\n      lib.Count.loop1 s b hi (k + 1) n\n    else\n      lib.Count.loop1 s b hi (k + 1) n\n  else\n    pure n\n",
		"def lib.Count (s : Whisker.Bytes) (b : UInt8) : Except Whisker.Defect Int64 := do\n"+
			"  let n : Int64 := 0\n"+
			"  let n ← lib.Count.loop1 s b (Int64.ofNat s.length).toInt 0 n\n"+
			"  pure n\n",
	)
	if strings.Contains(r.Source, noteRecursion) {
		t.Errorf("the file asks for a termination proof of the loop:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Sum 10", "51"},
		[2]string{"lib.Sum 0", "0"},
		[2]string{"lib.Count ([1, 2, 1, 1] : Whisker.Bytes) 1", "Except.ok 3"},
	)
}

// A loop after an if is written in each branch, and both call one
// definition; it takes the variables it reads, in the order they were bound.
func TestAGoLoopAfterAnIfHasOneDefinition(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func F(n int) int {\n\ts := 0\n\tif n > 3 {\n\t\ts = 1\n\t}\n\tlim := n / 2\n\tfor i := range n {\n\t\tif i == lim {\n\t\t\treturn i * s\n\t\t}\n\t}\n\treturn s\n}\n",
		"fn f(n Int) Int { lib.f(n) }\n")
	wants(t, r,
		"def lib.F.loop1 (s : Int64) (lim : Int64) (hi : Int) (k : Int) : Option Int64 :=\n",
		"    match lib.F.loop1 s lim n.toInt 0 with\n    | some r => r\n    | none =>\n      s\n",
	)
	if strings.Count(r.Source, "def lib.F.loop") != 1 || strings.Count(r.Source, "match lib.F.loop1 s lim n.toInt 0 with") != 2 {
		t.Errorf("the loop is not one definition called in both branches:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.F 10", "5"},
		[2]string{"lib.F 2", "0"},
		[2]string{"lib.F 0", "0"},
	)
}

// Two loops are two definitions, numbered in the order of the function; the
// second reads what the first left.
func TestTwoGoLoopsAreTwoDefinitions(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func F(s string) int {\n\tn := 0\n\tfor i := 0; i < len(s); i++ {\n\t\tn += int(s[i])\n\t}\n\tfor j := range 3 {\n\t\tif n == j {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn n\n}\n",
		"fn f(s String) Int { lib.f(s) }\n")
	wants(t, r,
		"def lib.F.loop1 (s : Whisker.Bytes) (hi : Int) (k : Int) (n : Int64) : Except Whisker.Defect Int64 := do\n",
		"def lib.F.loop2 (n : Int64) (hi : Int) (k : Int) : Option Int64 :=\n",
		"def lib.F (s : Whisker.Bytes) : Except Whisker.Defect Int64 := do\n"+
			"  let n : Int64 := 0\n"+
			"  let n ← lib.F.loop1 s (Int64.ofNat s.length).toInt 0 n\n"+
			"  match lib.F.loop2 n 3 0 with\n"+
			"  | some r => pure r\n"+
			"  | none =>\n"+
			"    pure n\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.F ([1, 1] : Whisker.Bytes)", "Except.ok 1"},
		[2]string{"lib.F ([7] : Whisker.Bytes)", "Except.ok 7"},
	)
}

// [AC5] s[i] of a Go string is its byte at i, a UInt8, after .error .index
// where i is out of range, negative included; an unsigned index cannot be
// negative, and a constant is written as it is.
func TestAByteOfAGoString(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func At(s string, i int) byte { return s[i] }\n\nfunc AtU(s string, i uint8) byte { return s[i] }\n\nfunc Third(s string) byte { return s[2] }\n",
		"fn at(s String, i Int) Int { lib.at(s, i) }\n\nfn atU(s String, i Int) Int { lib.atU(s, i) }\n\nfn third(s String) Int { lib.third(s) }\n")
	wants(t, r,
		"def lib.At (s : Whisker.Bytes) (i : Int64) : Except Whisker.Defect UInt8 := do\n  if i.toInt < 0 || i.toInt >= s.length then .error .index\n  pure s[i.toInt.toNat]!\n",
		"def lib.AtU (s : Whisker.Bytes) (i : UInt8) : Except Whisker.Defect UInt8 := do\n  if i.toNat >= s.length then .error .index\n  pure s[i.toNat]!\n",
		"def lib.Third (s : Whisker.Bytes) : Except Whisker.Defect UInt8 := do\n  if 2 >= s.length then .error .index\n  pure s[2]!\n",
	)
	leanEvals(t, r.Source,
		[2]string{"lib.At ([7, 8, 9] : Whisker.Bytes) 1", "Except.ok 8"},
		[2]string{"lib.At ([7, 8, 9] : Whisker.Bytes) 3", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.At ([7, 8, 9] : Whisker.Bytes) (-1)", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.AtU ([7, 8, 9] : Whisker.Bytes) 255", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Third ([7, 8, 9] : Whisker.Bytes)", "Except.ok 9"},
		[2]string{"lib.Third ([7, 8] : Whisker.Bytes)", "Except.error (Whisker.Defect.index)"},
	)
}

// [AC6] s[i:j], s[i:] and s[:j] of a Go string are its bytes from i up to
// j, after .error .index where a bound is negative or past the end, or i is
// past j; the bounds can be of different types, and s[0:j] is s[:j].
func TestAPartOfAGoString(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Mid(s string, i int, j uint8) string { return s[i:j] }\n\nfunc From(s string, i int) string { return s[i:] }\n\nfunc To(s string, j int32) string { return s[0:j] }\n\nfunc Tail(s string) string { return s[1:] + s[:] }\n",
		"fn mid(s String, i Int, j Int) String { lib.mid(s, i, j) }\n\nfn from(s String, i Int) String { lib.from(s, i) }\n\nfn to(s String, j Int) String { lib.to(s, j) }\n\nfn tail(s String) String { lib.tail(s) }\n")
	wants(t, r,
		"def lib.Mid (s : Whisker.Bytes) (i : Int64) (j : UInt8) : Except Whisker.Defect Whisker.Bytes := do\n  if i.toInt < 0 || j.toNat < i.toInt || j.toNat > s.length then .error .index\n  pure ((s.take j.toNat).drop i.toInt.toNat)\n",
		"def lib.From (s : Whisker.Bytes) (i : Int64) : Except Whisker.Defect Whisker.Bytes := do\n  if i.toInt < 0 || i.toInt > s.length then .error .index\n  pure (s.drop i.toInt.toNat)\n",
		"def lib.To (s : Whisker.Bytes) (j : Int32) : Except Whisker.Defect Whisker.Bytes := do\n  if j.toInt < 0 || j.toInt > s.length then .error .index\n  pure (s.take j.toInt.toNat)\n",
		"def lib.Tail (s : Whisker.Bytes) : Except Whisker.Defect Whisker.Bytes := do\n  if 1 > s.length then .error .index\n  pure (s.drop 1 ++ s)\n",
	)
	leanEvals(t, r.Source,
		[2]string{"lib.Mid ([1, 2, 3, 4] : Whisker.Bytes) 1 3", "Except.ok [2, 3]"},
		[2]string{"lib.Mid ([1, 2, 3, 4] : Whisker.Bytes) 2 2", "Except.ok []"},
		[2]string{"lib.Mid ([1, 2, 3, 4] : Whisker.Bytes) 3 2", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Mid ([1, 2, 3, 4] : Whisker.Bytes) (-1) 2", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Mid ([1, 2, 3, 4] : Whisker.Bytes) 0 5", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.From ([1, 2, 3] : Whisker.Bytes) 3", "Except.ok []"},
		[2]string{"lib.From ([1, 2, 3] : Whisker.Bytes) 4", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.To ([1, 2, 3] : Whisker.Bytes) 2", "Except.ok [1, 2]"},
		[2]string{"lib.To ([1, 2, 3] : Whisker.Bytes) (-1)", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Tail ([1, 2] : Whisker.Bytes)", "Except.ok [2, 1, 2]"},
		[2]string{"lib.Tail ([] : Whisker.Bytes)", "Except.error (Whisker.Defect.index)"},
	)
}

// Where Go's int is 32 bits, as on GOARCH=386, the index and its bounds are
// Int32s, and the counter still an Int: the loop keeps Go's widths.
func TestAGoLoopKeepsTheWidthOfA32BitInt(t *testing.T) {
	t.Parallel()
	r := exportGoIn(t, append(os.Environ(), "GOOS=linux", "GOARCH=386"),
		"func Zeros(s string) int {\n\tn := 0\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] == 0 {\n\t\t\tn++\n\t\t}\n\t}\n\treturn n\n}\n",
		"fn zeros(s String) Int\n  ensures result >= 0 || result < 0\n{\n  lib.zeros(s)\n}\n")
	wants(t, r,
		"def lib.Zeros.loop1 (s : Whisker.Bytes) (hi : Int) (k : Int) (n : Int32) : Except Whisker.Defect Int32 := do\n  if k < hi then\n    let i : Int32 := Int32.ofInt k\n    if i.toInt < 0 || i.toInt >= s.length then .error .index\n",
		"  let n ← lib.Zeros.loop1 s (Int32.ofNat s.length).toInt 0 n\n",
		"(s : Whisker.Bytes) (s_lt : s.length < 2 ^ 31)",
	)
	leanTakesWhole(t, r.Source)
}

// [AC7] A range over the runes of a string is not written until runes are:
// the Go function is skipped, and so is the function that calls it.
func TestAGoRangeOverTheRunesOfAStringIsSkipped(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "func F(s string) int {\n\tn := 0\n\tfor _, r := range s {\n\t\tn += int(r)\n\t}\n\treturn n\n}\n",
		"fn f(s String) Int { lib.f(s) }\n")
	if len(r.Skipped) != 2 || r.Skipped[0].Func != "lib.F" || !strings.Contains(r.Skipped[0].Reason, "the runes of a string are not supported") ||
		r.Skipped[1].Func != "f" || r.Skipped[1].Reason != "it calls lib.F, which cannot be exported" {
		t.Errorf("skipped %v", r.Skipped)
	}
}

// [AC8] A loop verify does not read is not read at all: the Go function is
// not pure to the checker, which says why in verify's words, so no pure
// function calls it and the file is not written. So is a function with a
// loop that calls itself, which a loop's definition would be defined with.
func TestAGoLoopVerifyDoesNotReadIsRefusedWithItsReason(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ goSrc, why string }{
		"a loop without a condition and an index": {"func F(n int) int {\n\tfor i := 0; ; i++ {\n\t\tif i >= n {\n\t\t\treturn i\n\t\t}\n\t}\n}\n", "a loop without a condition is not read"},
		"recursion": {"func F(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\tfor i := range n {\n\t\tif i > 5 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn F(n - 1)\n}\n", "a function that calls itself, directly or through others, is not read when it has a loop"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, errs := checkGoFiles(t, map[string]string{"lib/lib.go": "package lib\n\n" + tc.goSrc}, "fn f(n Int) Int { lib.f(n) }\n")
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), tc.why) {
				t.Errorf("check: %v", errs)
			}
		})
	}
}

// A fold whose body also returns is not written, as verify does not read it:
// nor is one whose body holds a search, which returns from the fold.
func TestAGoLoopVerifyDoesNotWriteIsSkipped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ goSrc, why string }{
		"a search in a fold": {"func F(n int) int {\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\tfor j := 0; j < n; j++ {\n\t\t\tif j > i {\n\t\t\t\treturn s\n\t\t\t}\n\t\t}\n\t\ts += i\n\t}\n\treturn s\n}\n",
			"lib/lib.go:6: the loop assigns s, declared outside it, and also returns, which is not supported yet"},
		"a loop with no effect in a fold": {"func F(n int) int {\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\tfor j := 0; j < n; j++ {\n\t\t\t_ = j\n\t\t}\n\t\ts += i\n\t}\n\treturn s\n}\n",
			"lib/lib.go:6: a loop that neither assigns a variable declared outside it nor returns, inside a loop that assigns s, is not supported yet"},
		"a fold that returns": {"func F(n int) int {\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\tif i > 3 {\n\t\t\treturn s\n\t\t}\n\t\ts += i\n\t}\n\treturn s\n}\n",
			"lib/lib.go:7: the loop assigns s, declared outside it, and also returns, which is not supported yet"},
		"a loop inside a loop with only a condition": {"func F(n int) int {\n\tc := 0\n\tfor n > 0 {\n\t\tfor i := range n {\n\t\t\tc += i\n\t\t}\n\t\tn /= 2\n\t}\n\treturn c\n}\n",
			"lib/lib.go:5: a loop inside a loop with only a condition is not written yet"},
		"a loop inside a loop without a condition": {"func F(n int) int {\n\tc := 0\n\tfor {\n\t\tif n <= 0 {\n\t\t\treturn c\n\t\t}\n\t\tfor i := range n {\n\t\t\tc += i\n\t\t}\n\t\tn /= 2\n\t}\n}\n",
			"lib/lib.go:5: a loop inside a loop without a condition is not written yet"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := exportGo(t, tc.goSrc, "fn f(n Int) Int { lib.f(n) }\n")
			if len(r.Skipped) != 2 || r.Skipped[0].Func != "lib.F" || !strings.Contains(r.Skipped[0].Reason, tc.why) ||
				r.Skipped[1].Reason != "it calls lib.F, which cannot be exported" {
				t.Errorf("skipped %v", r.Skipped)
			}
			if strings.Contains(r.Source, "def lib.F") {
				t.Errorf("the loop is written:\n%s", r.Source)
			}
		})
	}
}

// A loop whose body calls a Go function that cannot be written leaves the
// function out with that reason, and its loop's definition goes with it.
func TestAGoLoopThatCallsWhatCannotBeWrittenGoesWithItsFunction(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func F(n int) int {\n\tfor i := range n {\n\t\tif G(i) {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn n\n}\n\nfunc G(i int) bool { return len([]rune(\"ab\")) > i }\n",
		"fn f(n Int) Int { lib.f(n) }\n")
	var got []string
	for _, s := range r.Skipped {
		got = append(got, s.Func+": "+s.Reason)
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "lib.F: it calls lib.G, which cannot be exported") || strings.Contains(all, "loop1") {
		t.Errorf("skipped:\n%s", all)
	}
	if strings.Contains(r.Source, "def lib.F") {
		t.Errorf("the loop is written:\n%s", r.Source)
	}
}

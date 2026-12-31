package leanexport_test

import (
	"fmt"
	"strings"
	"testing"
)

// [AC1] A slice parameter is a List of its elements: len(xs) is its length,
// xs[i] its element at i and xs[i:j] its elements from i up to j, after
// .error .index where an index is out of range, a bound negative or past the
// length, or i > j, as for the bytes of a string. A Whisker List[Int] is
// handed to a []int64 as it is; a Go result that is a slice is not read back,
// as verify does not read it: the Whisker function is skipped, while the Go
// function is written.
func TestAGoSliceParameterIsAList(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func At(xs []int64, i int) int64 { return xs[i] }\n\n"+
			"func Mid(xs []int64, i int, j uint8) []int64 { return xs[i:j] }\n\n"+
			"func Size(xs []bool) int { return len(xs[1:]) + len(xs[:0]) }\n",
		"fn at(xs List[Int], i Int) Int { lib.at(xs, i) }\n\nfn mid(xs List[Int]) List[Int] { lib.mid(xs, 1, 2) }\n\nfn size(xs List[Bool]) Int { lib.size(xs) }\n")
	if len(r.Skipped) != 1 || r.Skipped[0].Func != "mid" || !strings.Contains(r.Skipped[0].Reason, "holds a slice, which is not supported: a nil slice comes back to Whisker as ()") {
		t.Errorf("skipped %v", r.Skipped)
	}
	for _, s := range []string{
		"def lib.At (xs : List Int64) (i : Int64) : Except Whisker.Defect Int64 := do\n  if i.toInt < 0 || i.toInt >= xs.length then .error .index\n  pure xs[i.toInt.toNat]!\n",
		"def lib.Mid (xs : List Int64) (i : Int64) (j : UInt8) : Except Whisker.Defect (List Int64) := do\n  if i.toInt < 0 || j.toNat < i.toInt || j.toNat > xs.length then .error .index\n  pure ((xs.take j.toNat).drop i.toInt.toNat)\n",
		"def lib.Size (xs : List Bool) : Except Whisker.Defect Int64 := do\n  if 1 > xs.length then .error .index\n  if 0 > xs.length then .error .index\n  pure (Int64.ofNat (xs.drop 1).length + Int64.ofNat (xs.take 0).length)\n",
		"  let __v1 : Int64 ← lib.At (xs.map Int64.ofInt) (Int64.ofInt i)\n",
		"def size (xs : List Bool) : Except Whisker.Defect Int := do\n  let __v1 : Int64 ← lib.Size xs\n",
	} {
		if !strings.Contains(r.Source, s) {
			t.Errorf("no %q in:\n%s", s, r.Source)
		}
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.At [7, 8, 9] 2", "Except.ok 9"},
		[2]string{"lib.At [7, 8, 9] 3", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.At [7, 8, 9] (-1)", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Mid [1, 2, 3, 4] 1 3", "Except.ok [2, 3]"},
		[2]string{"lib.Mid [1, 2, 3, 4] 3 2", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Mid [1, 2, 3, 4] 0 5", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Size [true, false, true]", "Except.ok 2"},
		[2]string{"lib.Size []", "Except.error (Whisker.Defect.index)"},
		[2]string{"«at» [4, 5] 1", "Except.ok 5"},
	)
}

// [AC2] A slice the function makes, written out, with make or nil, may be
// written to and appended to: the local is bound to the new list, xs.set i v
// or xs ++ [a, b], after .error .index where i is out of range, or where make
// is asked for a negative length or for more than Go makes on the target,
// 2^48 bytes of memory on a 64-bit one.
func TestAGoSliceTheFunctionMakesIsWrittenTo(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Build(n int, i int) int64 {\n\tys := make([]int64, n)\n\tys[i] = 7\n\tys = append(ys, 1, 2)\n\tzs := []int64{3, 4}\n\tzs[1] += 5\n\tvar ws []int64\n\tws = append(ws, zs[1])\n\treturn ys[len(ys)-1] + ws[0] + int64(len(ys))\n}\n",
		"fn build(n Int, i Int) Int { lib.build(n, i) }\n")
	wants(t, r,
		"def lib.Build (n : Int64) (i : Int64) : Except Whisker.Defect Int64 := do\n"+
			"  if n.toInt < 0 || n.toInt > 35184372088832 then .error .index\n"+
			"  let ys : List Int64 := (List.replicate n.toInt.toNat 0 : List Int64)\n"+
			"  if i.toInt < 0 || i.toInt >= ys.length then .error .index\n"+
			"  let ys : List Int64 := ys.set i.toInt.toNat 7\n"+
			"  let ys : List Int64 := ys ++ [1, 2]\n"+
			"  let zs : List Int64 := ([3, 4] : List Int64)\n",
		"  if 1 >= zs.length then .error .index\n  let zs : List Int64 := zs.set 1 (zs[1]! + 5)\n  let ws : List Int64 := ([] : List Int64)\n",
		"  let ws : List Int64 := ws ++ [zs[1]!]\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Build 3 0", "Except.ok 16"},
		[2]string{"lib.Build 0 0", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Build (-1) 0", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Build 2 2", "Except.error (Whisker.Defect.index)"},
	)
}

// A slice of elements that take no memory is as long as Go lets an int be for
// nothing, and append then wraps its length or panics, so no append to one is
// written, and a make of one stops past 2^32.
func TestAGoSliceOfElementsThatTakeNoMemoryDoesNotGrow(t *testing.T) {
	t.Parallel()
	const lib = "type E struct{ A [0]int64 }\n\n" +
		"func One(n int) int {\n\tvar e E\n\txs := make([]E, n)\n\txs = append(xs, e)\n\treturn len(xs)\n}\n\n" +
		"func grown(xs []E) int {\n\tvar e E\n\txs = append(xs, e)\n\treturn len(xs)\n}\n\n" +
		"func Handed(n int) int { return grown(make([]E, n)) }\n\n" +
		"func Arrays(n int) int {\n\txs := make([][0]int, 0)\n\tfor i := 0; i < n; i++ {\n\t\txs = append(xs, [0]int{})\n\t}\n\treturn len(xs)\n}\n\n" +
		"func Long(n int) int { return len(make([]E, n)) }\n"
	skipped := exportGo(t, lib, "fn one(n Int) Int { lib.one(n) }\n\nfn handed(n Int) Int { lib.handed(n) }\n\nfn arrays(n Int) Int { lib.arrays(n) }\n")
	why := fmt.Sprint(skipped.Skipped)
	for _, fn := range []string{"lib.One", "lib.grown", "lib.Arrays"} {
		if !strings.Contains(why, fn) {
			t.Errorf("%s is written: %s", fn, why)
		}
	}
	if n := strings.Count(why, "append to a slice of elements that take no memory"); n != 3 {
		t.Errorf("%d of 3 appends skipped: %s", n, why)
	}
	r := exportGo(t, lib, "fn long(n Int) Int { lib.long(n) }\n")
	wants(t, r, "n.toInt > 4294967296 then .error .index")
	leanEvals(t, r.Source, [2]string{"lib.Long 4294967297", "Except.error (Whisker.Defect.index)"})
}

// Past 2^32 elements Go still makes a slice, and so does the model: up to what
// Go refuses, which the size of an element divides.
func TestAGoMakePast32BitsIsWhatGoMakes(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Room(n int) int {\n\tbs := make([]bool, 0, n)\n\treturn len(bs)\n}\n\nfunc Wide(n int) int { return len(make([]int32, n)) }\n",
		"fn room(n Int) Int { lib.room(n) }\n\nfn wide(n Int) Int { lib.wide(n) }\n")
	wants(t, r,
		"n.toInt > 281474976710656 then .error .index",
		"n.toInt > 70368744177664 then .error .index",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Room 4294967297", "Except.ok 0"},
		[2]string{"lib.Room 281474976710657", "Except.error (Whisker.Defect.index)"},
	)
}

// A range over a slice reads each element at its own index, which is in
// range, so the loop checks none and cannot stop.
func TestARangeOverAGoSliceReadsItsElements(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Sum(xs []int64) int64 {\n\ts := int64(0)\n\tfor _, x := range xs {\n\t\ts += x\n\t}\n\treturn s\n}\n",
		"fn sum(xs List[Int]) Int { lib.sum(xs) }\n")
	wants(t, r,
		"def lib.Sum.loop1 («range#1» : List Int64) (hi : Int) (k : Int) (s : Int64) : Int64 :=\n"+
			"  if k < hi then\n"+
			"    let «range#1.i» : Int64 := Int64.ofInt k\n"+
			"    let x : Int64 := «range#1»[«range#1.i».toInt.toNat]!\n",
		"  let «range#1» : List Int64 := xs\n  let s := lib.Sum.loop1 «range#1» (Int64.ofNat «range#1».length).toInt 0 s\n",
		"def sum (xs : List Int) : Int := (lib.Sum (xs.map Int64.ofInt)).toInt\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Sum [1, 2, 3]", "6"},
		[2]string{"lib.Sum []", "0"},
	)
}

// An array of integers narrower than 64 bits comes back to Whisker as a list
// of Ints too, each the same number, as the bridge makes it.
func TestANarrowGoArrayComesBackAsAList(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Signed(x int32) [2]int32 { return [2]int32{x, -x} }\n\n"+
			"func Unsigned(x uint16) [2]uint16 { return [2]uint16{x, x + 1} }\n",
		"fn signed(x Int) List[Int] { lib.signed(x) }\n\nfn unsigned(x Int) List[Int] { lib.unsigned(x) }\n")
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"signed 5", "Except.ok [5, -5]"},
		[2]string{"unsigned 65535", "Except.ok [65535, 0]"},
	)
}

// [AC3] An array is a List of its length: an index is checked against the
// length of its type, a constant one not at all, len is that length, and
// assigning one copies it, as a Lean value is, so writing to the copy leaves
// the array as it was. An array crosses to Whisker as a list; a list handed
// to an array parameter is not written, as the bridge refuses one of another
// length.
func TestAGoArrayIsAListOfItsLength(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Arr(a [3]int32, i int) int32 {\n\tb := a\n\tb[1] = 9\n\treturn a[1] + b[i] + b[1]\n}\n\n"+
			"func Make(x int64) [2]int64 {\n\tvar a [2]int64\n\ta[1] = x\n\treturn a\n}\n\n"+
			"func Len(a [4]bool) int {\n\tn := 0\n\tfor _, b := range a {\n\t\tif b {\n\t\t\tn++\n\t\t}\n\t}\n\treturn n\n}\n",
		"fn arr(xs List[Int]) Int { lib.arr(xs, 1) }\n\nfn make(x Int) List[Int] { lib.make(x) }\n")
	if len(r.Skipped) != 1 || r.Skipped[0].Func != "arr" || !strings.Contains(r.Skipped[0].Reason, "a list handed to the Go array [3]int32 has to be of its length") {
		t.Errorf("skipped %v", r.Skipped)
	}
	for _, s := range []string{
		"def lib.Arr (a : List Int32) (i : Int64) : Except Whisker.Defect Int32 := do\n" +
			"  let b : List Int32 := a\n" +
			"  let b : List Int32 := b.set 1 9\n" +
			"  if i.toInt < 0 || i.toInt >= 3 then .error .index\n" +
			"  pure (a[1]! + b[i.toInt.toNat]! + b[1]!)\n",
		"def lib.Make (x : Int64) : List Int64 :=\n  let a : List Int64 := ([0, 0] : List Int64)\n  let a : List Int64 := a.set 1 x\n  a\n",
		"def make (x : Int) : List Int := (lib.Make (Int64.ofInt x)).map (·.toInt)\n",
	} {
		if !strings.Contains(r.Source, s) {
			t.Errorf("no %q in:\n%s", s, r.Source)
		}
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Arr [1, 2, 3] 0", "Except.ok 12"},
		[2]string{"lib.Arr [1, 2, 3] 3", "Except.error (Whisker.Defect.index)"},
		[2]string{"«make» 5", "[0, 5]"},
	)
}

// [AC4] [AC5] [AC6] A map from strings is none (nil) or its entries sorted by
// key with no key twice, so a map written out with constant keys is sorted
// as it is written. m[k] is the value under k or the zero
// value, `v, ok := m[k]` both, len(m) the number of entries; a write puts
// the entry in its place, a delete takes it out, and a map the function made
// is known not to be nil, so a write to it does not stop.
func TestAGoMapIsItsSortedEntries(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Count(k string) int {\n\tm := map[string]int{\"z\": 1, \"a\": 2}\n\tm[\"q\"] = 3\n\tdelete(m, \"z\")\n\tv, ok := m[k]\n\tif ok {\n\t\treturn v + m[\"nope\"] + len(m)\n\t}\n\treturn -len(m)\n}\n",
		"fn count(k String) Int { lib.count(k) }\n")
	wants(t, r,
		"def lib.Count (k : Whisker.Bytes) : Int64 :=\n"+
			"  let m : Option (List (Whisker.Bytes × Int64)) := (some [(([97] : Whisker.Bytes), 2), (([122] : Whisker.Bytes), 1)] : Option (List (Whisker.Bytes × Int64)))\n"+
			"  let m : Option (List (Whisker.Bytes × Int64)) := some ((m.getD []).filter (fun p => p.1 < ([113] : Whisker.Bytes)) ++ (([113] : Whisker.Bytes), 3) :: (m.getD []).filter (fun p => ([113] : Whisker.Bytes) < p.1))\n"+
			"  let m : Option (List (Whisker.Bytes × Int64)) := Option.map (List.filter (fun p => p.1 != ([122] : Whisker.Bytes))) m\n"+
			"  let (v, ok) : Int64 × Bool := ((List.lookup k (m.getD [])).getD (0 : Int64), (List.lookup k (m.getD [])).isSome)\n"+
			"  if ok then\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Count [97]", "4"},
		[2]string{"lib.Count [113]", "5"},
		[2]string{"lib.Count [122]", "-2"},
	)
}

// [AC4] [AC7] Two maps with the same entries are the same value, whatever the
// order they were put in, keys that are not constants included, a key put
// twice holding its last value; a map can be compared and printed.
func TestTwoGoMapsWithTheSameEntriesAreEqual(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Up(a, b string) map[string]bool {\n\tm := map[string]bool{a: true}\n\tm[b] = false\n\tm[\"\"] = true\n\treturn m\n}\n\n"+
			"func Down(a, b string) map[string]bool {\n\tm := make(map[string]bool)\n\tm[\"\"] = true\n\tm[b] = false\n\tif _, ok := m[a]; !ok {\n\t\tm[a] = true\n\t}\n\treturn m\n}\n\n"+
			"func Dup(a, b string) int {\n\tm := map[string]int{a: 1, b: 2}\n\treturn m[a]\n}\n\n"+
			"func Same(a, b string) bool { return len(Up(a, b)) == len(Down(a, b)) }\n",
		"fn same(a String, b String) Bool { lib.same(a, b) }\n\nfn dup(a String, b String) Int { lib.dup(a, b) }\n")
	wants(t, r,
		"def lib.Up (a : Whisker.Bytes) (b : Whisker.Bytes) : Option (List (Whisker.Bytes × Bool)) :=\n"+
			"  let m : Option (List (Whisker.Bytes × Bool)) := (some ([(a, true)].foldl (fun l q => l.filter (fun p => p.1 < q.1) ++ q :: l.filter (fun p => q.1 < p.1)) []) : Option (List (Whisker.Bytes × Bool)))\n",
		"  let m : Option (List (Whisker.Bytes × Bool)) := (some [] : Option (List (Whisker.Bytes × Bool)))\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Up [98] [97]", "some [([], true), ([97], false), ([98], true)]"},
		[2]string{"decide (lib.Up [98] [97] = lib.Down [98] [97])", "true"},
		[2]string{"decide (lib.Up [97] [98] = lib.Down [98] [97])", "false"},
		[2]string{"lib.Down [97] [97]", "some [([], true), ([97], false)]"},
		[2]string{"lib.Dup [97] [97]", "2"},
		[2]string{"lib.Dup [97] [98]", "1"},
	)
}

// [AC5] Writing to a nil map stops the function with .error .nil, as Go
// panics there; reading one gives the zero value, its length is 0, and a
// delete from it leaves it nil. Where a condition has seen it is not nil, the
// write does not stop.
func TestWritingToANilGoMapStops(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Put(n int) int {\n\tvar m map[string]int\n\tdelete(m, \"a\")\n\tif n > 0 {\n\t\tm = map[string]int{}\n\t}\n\tm[\"a\"] = n\n\treturn m[\"a\"] + len(m)\n}\n\n"+
			"func Safe(n int) int {\n\tvar m map[string]int\n\tif n > 0 {\n\t\tm = map[string]int{}\n\t}\n\tif m != nil {\n\t\tm[\"a\"] = n\n\t}\n\treturn m[\"a\"]\n}\n",
		"fn put(n Int) Int { lib.put(n) }\n\nfn safe(n Int) Int { lib.safe(n) }\n")
	wants(t, r,
		"  let m : Option (List (Whisker.Bytes × Int64)) := none\n  let m : Option (List (Whisker.Bytes × Int64)) := Option.map (List.filter (fun p => p.1 != ([97] : Whisker.Bytes))) m\n",
		"    if m.isNone then .error .nil\n",
		"def lib.Safe (n : Int64) : Int64 :=\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Put 3", "Except.ok 4"},
		[2]string{"lib.Put 0", "Except.error (Whisker.Defect.nil)"},
		[2]string{"lib.Safe 3", "3"},
		[2]string{"lib.Safe 0", "0"},
	)
}

// A theorem assumes of a Go struct parameter what Go holds of each slice,
// array and map in it: a slice and a map are shorter than the largest int,
// as is each string in them, an array is of its length, and the entries of a
// map are sorted by key with no key twice. Integers keep their Go width.
func TestATheoremBoundsTheSlicesAndMapsOfAGoStruct(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Bag struct {\n\tNs   []int64\n\tTags []string\n\tPair [2]string\n\tM    map[string]string\n}\n\nfunc Tags(b Bag) int { return len(b.Tags) + len(b.M) + len(b.Pair) }\n",
		"fn tags(b lib.Bag) Int\n  ensures result >= 0 || result < 0\n{\n  lib.tags(b)\n}\n")
	wants(t, r,
		"structure lib.Bag where\n  Ns : List Int64\n  Tags : List Whisker.Bytes\n  Pair : List Whisker.Bytes\n  M : Option (List (Whisker.Bytes × Whisker.Bytes))\n  deriving Repr, Inhabited, DecidableEq\n",
		"(b : lib.Bag) (b_lt : b.Ns.length < 2 ^ 63 ∧ (b.Tags.length < 2 ^ 63 ∧ ∀ e ∈ b.Tags, e.length < 2 ^ 63) ∧ (b.Pair.length = 2 ∧ ∀ e ∈ b.Pair, e.length < 2 ^ 63) ∧ "+
			"(∀ e ∈ b.M, e.length < 2 ^ 63 ∧ e.Pairwise (fun a b => a.1 < b.1) ∧ ∀ e' ∈ e, e'.1.length < 2 ^ 63 ∧ e'.2.length < 2 ^ 63))",
	)
	leanTakesWhole(t, r.Source)
}

// An append to a parameter is the list with the elements at its end, and a cut
// from its start stops past the length.
func TestAnAppendToAParameterIsWritten(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Rest(xs []int, n int) int {\n\txs = append(xs, 7)\n\txs = xs[n:]\n\treturn len(xs)\n}\n",
		"fn rest(xs List[Int], n Int) Int { lib.rest(xs, n) }\n")
	if len(r.Skipped) > 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	wants(t, r, "xs ++ [7]")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Rest [1, 2] 1", "Except.ok 2"},
		[2]string{"lib.Rest [1, 2] 4", "Except.error (Whisker.Defect.index)"},
	)
}

// [AC8] What verify does not read of slices and maps is not read at all: the
// checker refuses a pure function that calls the Go function, or, when it has
// no side effects, the function is left out. Either says why in verify's words.
func TestAGoSliceOrMapVerifyDoesNotReadIsRefusedWithItsReason(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ goSrc, why string }{
		"a parameter written to": {"func F(xs []int) int {\n\txs[0] = 1\n\treturn xs[0]\n}\n", "xs is a parameter or a result, so it is only read"},
		"a slice shared":         {"func F(xs []int) int {\n\tys := []int{1}\n\tzs := ys\n\tys[0] = len(xs)\n\treturn zs[0]\n}\n", "ys is written to, and here it could share its elements"},
		"a map shared":           {"func F(xs []int) int {\n\tm := map[string]int{}\n\tk := m\n\tm[\"a\"] = len(xs)\n\treturn k[\"a\"]\n}\n", "m is written to, and here it could be shared"},
		"a range over a map":     {"func F(xs []int) int {\n\tm := map[string]int{}\n\ts := 0\n\tfor _, v := range m {\n\t\ts += v\n\t}\n\treturn s + len(xs)\n}\n", "a range over a map is not read"},
		"append to another":      {"func F(xs []int) int {\n\tys := append(xs, 1)\n\treturn len(ys)\n}\n", "append is read only as xs = append(xs, a, ...)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := notWritten(t, map[string]string{"lib/lib.go": "package lib\n\n" + tc.goSrc}, "fn g(xs List[Int]) Int { lib.f(xs) }\n", "g"); !strings.Contains(got, tc.why) {
				t.Errorf("got %q", got)
			}
		})
	}
}

// A slice field of a Go struct that Whisker reads is not written: a nil
// slice crosses as (), which a List does not tell from an empty one.
func TestAGoSliceFieldReadInWhiskerIsSkipped(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Bag struct {\n\tNs []int64\n}\n\nfunc New() Bag { return Bag{Ns: []int64{1}} }\n",
		"fn ns() List[Int] { lib.new().ns }\n")
	if len(r.Skipped) != 1 || r.Skipped[0].Func != "ns" || !strings.Contains(r.Skipped[0].Reason, "is a Go slice: a nil one crosses to Whisker as ()") {
		t.Errorf("skipped %v", r.Skipped)
	}
	if !strings.Contains(r.Source, "def lib.New : lib.Bag := { Ns := ([1] : List Int64) : lib.Bag }\n") {
		t.Errorf("the Go function is not written:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
}

// A write evaluates its operands in the order gc does, which each case here
// has been seen Go to do: the calls of the left side, with what they need,
// and its slice expressions, in the order they are written; then the value;
// then what is left of the left side; and last the index is checked, or the
// map against nil. Where two can stop, the one Go stops at is the one named:
// in m[Key(s, i)] = Val(n) the key, in m[xs[i]] = 10 / n the division. Each
// entry of a map written out is put as such a write.
func TestAGoWriteStopsWhereGoStops(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Key(s string, i int) string { return s[i:] }\n\n"+
			"func Val(n int) int { return 10 / n }\n\n"+
			"func PutCalls(s string, i, n int) int {\n\tm := map[string]int{}\n\tm[Key(s, i)] = Val(n)\n\treturn len(m)\n}\n\n"+
			"func PutSlice(s string, i, n int) int {\n\tm := map[string]int{}\n\tm[s[i:i+1]+\"x\"] = 10 / n\n\treturn len(m)\n}\n\n"+
			"func PutLeft(xs []string, i, n int) int {\n\tm := map[string]int{}\n\tm[xs[i]] = 10 / n\n\treturn len(m)\n}\n\n"+
			"func PutLeftCall(xs []string, i, n int) int {\n\tm := map[string]int{}\n\tm[xs[i]] = Val(n)\n\treturn len(m)\n}\n\n"+
			"func PutNil(s string, i, n int) int {\n\tvar m map[string]int\n\tif n > 5 {\n\t\tm = map[string]int{}\n\t}\n\tm[Key(s, i)] = 10 / n\n\treturn len(m)\n}\n\n"+
			"func LitCalls(s string, i, n int) int {\n\tm := map[string]int{\"a\": 1, Key(s, i): Val(n)}\n\treturn len(m)\n}\n\n"+
			"func LitLeft(xs []string, i, n int) int {\n\tm := map[string]int{xs[i]: 10 / n}\n\treturn len(m)\n}\n\n"+
			"func SetLeft(zs []int, i, n int) int {\n\tys := make([]int, 2)\n\tys[zs[i]] = 10 / n\n\treturn ys[0]\n}\n\n"+
			"func SetCall(zs []int, i, n int) int {\n\tys := make([]int, 2)\n\tys[zs[i]] = Val(n)\n\treturn ys[0]\n}\n\n"+
			"func SetBound(i, n int) int {\n\tys := make([]int, 2)\n\tys[i] = Val(n)\n\treturn ys[0]\n}\n",
		"fn putCalls(s String, i Int, n Int) Int { lib.putCalls(s, i, n) }\n\n"+
			"fn putSlice(s String, i Int, n Int) Int { lib.putSlice(s, i, n) }\n\n"+
			"fn putLeft(xs List[String], i Int, n Int) Int { lib.putLeft(xs, i, n) }\n\n"+
			"fn putLeftCall(xs List[String], i Int, n Int) Int { lib.putLeftCall(xs, i, n) }\n\n"+
			"fn putNil(s String, i Int, n Int) Int { lib.putNil(s, i, n) }\n\n"+
			"fn litCalls(s String, i Int, n Int) Int { lib.litCalls(s, i, n) }\n\n"+
			"fn litLeft(xs List[String], i Int, n Int) Int { lib.litLeft(xs, i, n) }\n\n"+
			"fn setLeft(zs List[Int], i Int, n Int) Int { lib.setLeft(zs, i, n) }\n\n"+
			"fn setCall(zs List[Int], i Int, n Int) Int { lib.setCall(zs, i, n) }\n\n"+
			"fn setBound(i Int, n Int) Int { lib.setBound(i, n) }\n")
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	leanTakesWhole(t, r.Source)
	index, div, isNil := "Except.error (Whisker.Defect.index)", "Except.error (Whisker.Defect.divByZero)", "Except.error (Whisker.Defect.nil)"
	ab := "[97, 98]"
	leanEvals(t, r.Source,
		[2]string{"lib.PutCalls " + ab + " 5 0", index},
		[2]string{"lib.PutCalls " + ab + " 0 2", "Except.ok 1"},
		[2]string{"lib.PutSlice " + ab + " 5 0", index},
		[2]string{"lib.PutLeft [[97]] 5 0", div},
		[2]string{"lib.PutLeftCall [[97]] 5 0", div},
		[2]string{"lib.PutLeftCall [[97]] 5 1", index},
		[2]string{"lib.PutNil " + ab + " 5 0", index},
		[2]string{"lib.PutNil " + ab + " 0 0", div},
		[2]string{"lib.PutNil " + ab + " 0 1", isNil},
		[2]string{"lib.PutNil " + ab + " 0 6", "Except.ok 1"},
		[2]string{"lib.LitCalls " + ab + " 5 0", index},
		[2]string{"lib.LitLeft [[97]] 5 0", div},
		[2]string{"lib.SetLeft [0] 5 0", div},
		[2]string{"lib.SetLeft [7] 0 2", index},
		[2]string{"lib.SetCall [0] 5 0", div},
		[2]string{"lib.SetBound 5 0", div},
		[2]string{"lib.SetBound 0 2", "Except.ok 5"},
	)
}

// A program with types of its own and a Go function of slices and maps has
// both written in one file: the Go function, and the struct and the Option
// the Whisker function uses, which hands the struct's list to it.
func TestAGoSliceAndATypeOfTheProgramAreWrittenTogether(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Pick(xs []int64, k string) int64 {\n\tm := map[string]int64{\"a\": 1}\n\tif len(xs) == 0 {\n\t\treturn m[k]\n\t}\n\treturn xs[0] + m[k]\n}\n",
		"type Bag struct {\n  items List[Int]\n  key Option[String]\n}\n\n"+
			"fn pick(b Bag) Int {\n  match b.key {\n    Some(k) => lib.pick(b.items, k)\n    None => 0\n  }\n}\n")
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	wants(t, r,
		"def lib.Pick (xs : List Int64) (k : Whisker.Bytes) : Except Whisker.Defect Int64 := do\n",
		"structure Bag where\n",
		"def pick (b : Bag) : Except Whisker.Defect Int := do\n",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"pick (Bag.mk [5] (some [97]))", "Except.ok 6"},
		[2]string{"pick (Bag.mk [] (some [97]))", "Except.ok 1"},
		[2]string{"pick (Bag.mk [5] none)", "Except.ok 0"},
	)
}

// The parts of the left side of a write that gc moves out are found however
// they are written, the right side of + included, and a check made once
// before one of them is made again inside it, where the order puts that part
// first: in ys[zs[i]+Fail(zs[i])] = 1 Go stops at the index, inside the call.
func TestAGoWriteChecksWhatItsCallsRead(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Val(n int) int { return 10 / n }\n\n"+
			"func Fail(n int) int { panic(\"no\") }\n\n"+
			"func FailS(xs []int) int { panic(\"no\") }\n\n"+
			"func Twice(n int) int {\n\tys := make([]int, 2)\n\tys[Val(n)+Val(n)] = 1\n\treturn ys[0]\n}\n\n"+
			"func Reuse(zs []int, i int) int {\n\tys := make([]int, 2)\n\tys[zs[i]+Fail(zs[i])] = 1\n\treturn ys[0]\n}\n\n"+
			"func Nested(zs [][]int, i int) int {\n\tys := make([]int, 2)\n\tys[zs[i][FailS(zs[i])]] = 1\n\treturn ys[0]\n}\n\n"+
			"func Key(zs []string, i int) int {\n\tm := map[string]int{}\n\tm[zs[i]+Name(zs[i])] = 1\n\treturn len(m)\n}\n\n"+
			"func Name(s string) string { panic(\"no\") }\n",
		"fn twice(n Int) Int { lib.twice(n) }\n\n"+
			"fn reuse(zs List[Int], i Int) Int { lib.reuse(zs, i) }\n\n"+
			"fn nested(zs List[List[Int]], i Int) Int { lib.nested(zs, i) }\n\n"+
			"fn key(zs List[String], i Int) Int { lib.key(zs, i) }\n")
	// A List[List[Int]] is not handed to Go; the Go function is written.
	if len(r.Skipped) != 1 || r.Skipped[0].Func != "nested" {
		t.Errorf("skipped %v", r.Skipped)
	}
	leanTakesWhole(t, r.Source)
	index := "Except.error (Whisker.Defect.index)"
	leanEvals(t, r.Source,
		[2]string{"lib.Twice 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"lib.Twice 20", "Except.ok 1"},
		[2]string{"lib.Reuse [1] 5", index},
		[2]string{"lib.Reuse [1] 0", "Except.error (Whisker.Defect.panic)"},
		[2]string{"lib.Nested [[0]] 5", index},
		[2]string{"lib.Key [[97]] 5", index},
	)
}

// Go does not evaluate an array that len reads, or that a range that reads no
// element ranges over, where it holds no call: len(xs[k]) and `for i := range
// xs[k]` of a [][3]int do not look at k. Where it holds one, gc evaluates all
// of it, its index too.
func TestLenOfAGoArrayEvaluatesItOnlyForItsCalls(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Val(n int) int { return 10 / n }\n\n"+
			"func LenArr(xs [][3]int64, k int) int { return len(xs[k]) }\n\n"+
			"func LenCall(xs [][3]int64, k int, n int) int { return len(xs[k+Val(n)]) }\n\n"+
			"func RangeArr(xs [][3]int64, k int) int {\n\ts := 0\n\tfor i := range xs[k] {\n\t\ts += i\n\t}\n\treturn s\n}\n\n"+
			"func RangeCall(xs [][3]int64, k int, n int) int {\n\ts := 0\n\tfor i := range xs[k+Val(n)] {\n\t\ts += i\n\t}\n\treturn s\n}\n\n"+
			"func RangeVal(xs [][3]int64, k int) int64 {\n\ts := int64(0)\n\tfor _, v := range xs[k] {\n\t\ts += v\n\t}\n\treturn s\n}\n",
		"fn lenArr(k Int) Int { lib.lenArr([], k) }\n\n"+
			"fn lenCall(k Int, n Int) Int { lib.lenCall([], k, n) }\n\n"+
			"fn rangeArr(k Int) Int { lib.rangeArr([], k) }\n\n"+
			"fn rangeCall(k Int, n Int) Int { lib.rangeCall([], k, n) }\n\n"+
			"fn rangeVal(k Int) Int { lib.rangeVal([], k) }\n")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.LenArr [] 5", "3"},
		[2]string{"lib.LenCall [] 5 1", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.LenCall [] 5 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"lib.RangeArr [] 5", "3"},
		[2]string{"lib.RangeCall [] 5 1", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.RangeCall [] 5 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"lib.RangeVal [] 5", "Except.error (Whisker.Defect.index)"},
	)
}

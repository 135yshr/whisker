package leanexport_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

const bytesDecl = "abbrev Bytes := List UInt8\n"

// [AC1] A String parameter, result and local is Whisker.Bytes, a list of
// bytes, which Whisker's Lean library declares and the file imports (#209).
func TestAStringIsItsBytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn greet(name String) String {\n  s := \"hi \" + name\n  s\n}\n",
		"import Whisker\n\nnamespace Whisker\n\ndef greet",
		"def greet (name : Whisker.Bytes) : Whisker.Bytes :=\n  let s : Whisker.Bytes := ([104, 105, 32] : Whisker.Bytes) ++ name\n  s\n",
	)
	if strings.Contains(r.Source, bytesDecl) {
		t.Errorf("Bytes is declared by the file:\n%s", r.Source)
	}
}

// [AC1] A file with no string in it declares no Bytes.
func TestAFileWithNoStringDeclaresNoBytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn same(x Bool) Bool { x }\n")
	if strings.Contains(r.Source, "Bytes") {
		t.Errorf("Bytes is declared:\n%s", r.Source)
	}
}

// [AC1] A string inside a list or a tuple is Whisker.Bytes too.
func TestAStringInsideAListOrATupleIsItsBytes(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn first(p (String, Int), xs List[String]) (String, Int) { p }\n",
		"def first (p : Whisker.Bytes × Int) (xs : List Whisker.Bytes) : Whisker.Bytes × Int := p\n",
	)
}

// [AC2] A string literal is the list of its UTF-8 bytes: "é" is two bytes,
// [195, 169], and the empty string the empty list. Any byte is written, so
// one that is not valid UTF-8 is too, and so are the characters a Lean
// string would need escaped.
func TestAStringLiteralIsItsUTF8Bytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn accent() String { \"é\" }\n\nfn empty() String { \"\" }\n\nfn escaped() String { \"a\\tb\\\"c\\\\\" }\n",
		"def accent : Whisker.Bytes := ([195, 169] : Whisker.Bytes)\n",
		"def empty : Whisker.Bytes := ([] : Whisker.Bytes)\n",
		"def escaped : Whisker.Bytes := ([97, 9, 98, 34, 99, 92] : Whisker.Bytes)\n",
	)
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n",
		"\nexample : accent.length = 2 := by decide\n\nend Whisker\n", 1))
}

// [AC2] [AC3] Whisker's len of a string is the number of its bytes, an Int:
// len("é") is 2, as the program gives, and Lean shows it.
func TestLenOfAStringIsTheNumberOfItsBytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn size(s String) Int { len(s) }\n\nfn accent() Int { len(\"é\") }\n\nfn joined(a String, b String) Int { len(a + b) }\n",
		"def size (s : Whisker.Bytes) : Int := (s.length : Int)\n",
		"def accent : Int := (([195, 169] : Whisker.Bytes).length : Int)\n",
		"def joined (a : Whisker.Bytes) (b : Whisker.Bytes) : Int := ((a ++ b).length : Int)\n",
	)
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n",
		"\nexample : accent = 2 := by decide\n\nend Whisker\n", 1))
}

// [AC4] == and != of strings are the lists' equality, and + their ++.
func TestStringEqualityAndJoiningAreTheLists(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn same(a String, b String) Bool { a == b && a != b + \"x\" }\n",
		"def same (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a == b && a != b ++ ([120] : Whisker.Bytes)\n",
	)
}

// [AC2] A string literal in a match pattern is its bytes too, and the arm is
// taken on exactly those bytes.
func TestAStringPatternIsItsBytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn code(s String) Int {\n  match s {\n    \"a\" => 1,\n    \"\" => 2,\n    _ => 3,\n  }\n}\n",
		"| ([97] : Whisker.Bytes) => 1\n",
		"| ([] : Whisker.Bytes) => 2\n",
	)
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n",
		"\nexample : code [97] = 1 ∧ code [] = 2 ∧ code [255] = 3 := by decide\n\nend Whisker\n", 1))
}

// [AC1] Bytes is declared in the namespace of the language the file is
// written from.
func TestBytesIsNamedInTheFilesNamespace(t *testing.T) {
	t.Parallel()
	r := export(t, "fn id(s String) String { s }\n", leanexport.Options{Language: "Tabby"})
	if !strings.Contains(r.Source, "namespace Tabby\n\n"+bytesDecl) || !strings.Contains(r.Source, "def id (s : Tabby.Bytes) : Tabby.Bytes := s\n") {
		t.Errorf("got:\n%s", r.Source)
	}
}

// [AC5] Go's <, <=, > and >= of strings compare the bytes in order, as Go
// does: a prefix comes first, and a byte above 0x7f, which is not valid
// UTF-8 alone, is greater than any ASCII one. Lean decides each comparison
// the way Go answers it.
func TestGoStringOrderIsGos(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Lt(a, b string) bool { return a < b }\n\nfunc Le(a, b string) bool { return a <= b }\n\nfunc Gt(a, b string) bool { return a > b }\n\nfunc Ge(a, b string) bool { return a >= b }\n",
		"fn lt(a String, b String) Bool { lib.lt(a, b) }\n\nfn le(a String, b String) Bool { lib.le(a, b) }\n\nfn gt(a String, b String) Bool { lib.gt(a, b) }\n\nfn ge(a String, b String) Bool { lib.ge(a, b) }\n")
	wants(t, r,
		"def lib.Lt (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a < b\n",
		"def lib.Le (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a <= b\n",
		"def lib.Gt (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a > b\n",
		"def lib.Ge (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool := a >= b\n",
	)
	pairs := [][2]string{{"a", "a\x00"}, {"a\x00", "a"}, {"ab", "b"}, {"\xff", "z"}, {"z", "\xff"}, {"", ""}, {"é", "e"}, {"abc", "abc"}}
	var ex strings.Builder
	for _, p := range pairs {
		a, b := leanBytes(p[0]), leanBytes(p[1])
		fmt.Fprintf(&ex, "example : lib.Lt %s %s = %t := by decide\n", a, b, p[0] < p[1])
		fmt.Fprintf(&ex, "example : lib.Le %s %s = %t := by decide\n", a, b, p[0] <= p[1])
		fmt.Fprintf(&ex, "example : lib.Gt %s %s = %t := by decide\n", a, b, p[0] > p[1])
		fmt.Fprintf(&ex, "example : lib.Ge %s %s = %t := by decide\n", a, b, p[0] >= p[1])
	}
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n", "\n"+ex.String()+"\nend Whisker\n", 1))
}

// leanBytes writes the bytes of s as a Lean list.
func leanBytes(s string) string {
	parts := make([]string, len(s))
	for i := range len(s) {
		parts[i] = fmt.Sprint(s[i])
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// [AC7] A Go struct's field of type string and a pointer to a string are
// Whisker.Bytes too.
func TestAGoStringFieldAndPointerAreBytes(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type User struct {\n\tName string\n\tNick *string\n}\n\nfunc NameOf(u User) string { return u.Name }\n\nfunc NickOr(u User, d string) string {\n\tif u.Nick == nil {\n\t\treturn d\n\t}\n\treturn *u.Nick\n}\n",
		"fn nameOf(u lib.User) String { lib.nameOf(u) }\n\nfn nickOr(u lib.User, d String) String { lib.nickOr(u, d) }\n")
	wants(t, r,
		"structure lib.User where\n  Name : Whisker.Bytes\n  Nick : Option Whisker.Bytes\n  deriving Repr, Inhabited, DecidableEq\n",
		"def lib.NameOf (u : lib.User) : Whisker.Bytes := u.Name\n",
		"def lib.NickOr (u : lib.User) (d : Whisker.Bytes) : Whisker.Bytes :=",
		"def nickOr (u : lib.User) (d : Whisker.Bytes) : Whisker.Bytes := lib.NickOr u d\n",
	)
}

// A Go package called Bytes would put its functions inside the type of a
// string, where s.length in a theorem's bound would be its function length:
// the type takes a name nothing else in the file has, as the defects do.
func TestBytesHidesNoGoPackage(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{"lib/lib.go": "package Bytes\n\nfunc Size(s string) int { return length(s) }\n\nfunc length(s string) int { return len(s) + 1 }\n"},
		"fn size(s String) Int\n  ensures result >= 0\n{\n  lib.size(s)\n}\n")
	wants(t, r,
		"namespace Whisker\n\nabbrev Bytes_ := List UInt8\n",
		"def Bytes.length (s : Whisker.Bytes_) : Int64 := Int64.ofNat s.length + 1\n",
		"(s : Whisker.Bytes_) (s_lt : s.length < 2 ^ 63)",
	)
	if strings.Contains(r.Source, "Whisker.Bytes ") || strings.Contains(r.Source, "abbrev Bytes :=") {
		t.Errorf("a string is Whisker.Bytes:\n%s", r.Source)
	}
}

// [AC2] A Go string literal is its bytes, whatever they are: one that is not
// valid UTF-8, which Lean's String could not hold, is written as it is.
func TestAGoStringLiteralThatIsNotUTF8IsItsBytes(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "func F(s string) string { return s + \"\\xff\" }\n", "fn f(s String) String { lib.f(s) }\n")
	wants(t, r, "def lib.F (s : Whisker.Bytes) : Whisker.Bytes := s ++ ([255] : Whisker.Bytes)\n")
}

// A string of the program is shorter than 2^63 bytes, its length a Go int, as
// a list of Lean need not be: a theorem takes each String parameter below that
// length, named s_lt as a uint's bound is, so that a contract true of every
// string, that its length is at most the largest Int, can be proved. Without
// the bound it is false of a list of 2^63 bytes.
func TestATheoremTakesEachStringBelow2To63Bytes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn short(s String) Bool\n  ensures result\n{\n  len(s) <= 9223372036854775807\n}\n",
		"theorem short_ensures_1 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) : short s := by sorry\n",
	)
	leanTakesWhole(t, strings.Replace(r.Source, ":= by sorry\n",
		":= by\n  simp only [short, decide_eq_true_eq]\n  omega\n", 1))
}

// len is an Int of the program, so a sum with it is checked for overflow as
// any sum of Ints is; the theorem of a function that can stop, named after
// its requirement ID, takes the string's bound beside the Int's range.
func TestLenInASumIsCheckedForOverflowAndBoundedInATheorem(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn padded(s String, n Int) Int\n  requires n >= 0\n  ensures \"PAD-1\": result >= n\n{\n  len(s) + n\n}\n",
		"def padded (s : Whisker.Bytes) (n : Int) : Except Whisker.Defect Int := do\n  if (s.length : Int) + n < -2 ^ 63 || (s.length : Int) + n >= 2 ^ 63 then .error .overflow\n  pure ((s.length : Int) + n)\n",
		"-- requirement ID: PAD-1: For every s and n such that n is at least 0: padded(s, n) returns without stopping, and its result is at least n.\nprotected theorem PAD_1 (s : Whisker.Bytes) (n : Int) (s_lt : s.length < 2 ^ 63) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) (h1 : n >= 0) : match padded s n with | .ok result => (result >= n) | .error _ => False := by sorry\n",
	)
}

// Where the module is built for a 32-bit int, as on GOARCH=386, Go's len of
// a string is an Int32 and a string is shorter than 2^31 bytes: the theorem
// takes that bound, so that a contract true of every string there, that len
// does not wrap, can be proved.
func TestATheoremTakesEachStringBelowTheLargestGoInt(t *testing.T) {
	// Not parallel: it sets GOOS and GOARCH, which the compiler's Go commands
	// read from the process environment.
	// linux, as GOOS: darwin/386 is no target Go builds for.
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "386")
	r := exportGo(t, "func Size(s string) int { return len(s) }\n",
		"fn size(s String) Int\n  ensures result >= 0\n{\n  lib.size(s)\n}\n")
	wants(t, r,
		"def lib.Size (s : Whisker.Bytes) : Int32 := Int32.ofNat s.length\n",
		"(s : Whisker.Bytes) (s_lt : s.length < 2 ^ 31)",
	)
	if strings.Contains(r.Source, "s.length < 2 ^ 63") {
		t.Errorf("a string is bounded by 2^63 where an int is 32 bits:\n%s", r.Source)
	}
	leanTakesWhole(t, r.Source)
}

// A string in a Go struct parameter is bounded too: a field, a field of a
// struct inside it and what a pointer field points at, an Option, by
// `∀ e ∈`; an integer field keeps its Go width and needs no bound.
func TestATheoremBoundsTheStringsOfAGoStruct(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type Tag struct {\n\tLabel string\n}\n\ntype User struct {\n\tID   int64\n\tName string\n\tNick *string\n\tTag  Tag\n}\n\nfunc NameOf(u User) string { return u.Name }\n",
		"fn nameOf(u lib.User) String\n  ensures len(result) >= 0\n{\n  lib.nameOf(u)\n}\n")
	wants(t, r,
		"(u : lib.User) (u_lt : u.Name.length < 2 ^ 63 ∧ (∀ e ∈ u.Nick, e.length < 2 ^ 63) ∧ u.Tag.Label.length < 2 ^ 63)",
	)
	leanTakesWhole(t, r.Source)
}

// A string inside a tuple or a list parameter is bounded too, beside an Int.
func TestATheoremBoundsTheStringsInsideATupleOrAList(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn firsts(p (String, Int), xs List[String]) Bool\n  ensures result\n{\n  true\n}\n",
		"(p_range : p.1.length < 2 ^ 63 ∧ (-2 ^ 63 ≤ p.2 ∧ p.2 < 2 ^ 63)) (xs_lt : ∀ e ∈ xs, e.length < 2 ^ 63) : firsts p xs",
	)
}

package leanexport_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/135yshr/whisker/runtime/rt"
)

// A Rune holds any int32, so it is Lean's Int32, not its Char: parameters,
// results, lists, literals, patterns and the builtins on runes are written.
func TestARuneIsAnInt32(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `type Glyph struct { c Rune }
fn isLower(c Rune) Bool { c >= 'a' && c <= 'z' }
fn kind(c Rune) Int {
  match c {
    'a' => 1
    'é' => 2
    'A'..'Z' => 3
    _ => 4
  }
}
fn first(cs List[Rune]) Int {
  match cs {
    [] => 0
    ['a', ..rest] => len(rest)
    [c, ..rest] => runeToInt(c)
  }
}
fn lows(cs List[Rune]) List[Rune] { filter(cs, isLower) }
fn codes(cs List[Rune]) List[Int] { map(cs, fn(c Rune) { runeToInt(c) }) }
fn lowCount(cs List[Rune]) Int { fold(cs, 0, fn(n Int, c Rune) { if isLower(c) { n + 1 } else { n } }) }
fn glyph(n Int) Option[Glyph] {
  match intToRune(n) {
    Some(c) => Some(Glyph(c))
    None => None
  }
}
fn lower(c Rune) Rune
  requires c == 'a'
  ensures result >= 'a'
{ c }
fn size(s String) Int
  ensures result <= len(s)
{ len(toRunes(s)) }
fn text(s String) String { runesToString(toRunes(s)) }
fn propLower(c Rune) {
  assert(!isLower(c) || runeToInt(c) >= 97, "low")
}
`,
		"def isLower (c : Int32) : Bool := c >= (97 : Int32) && c <= (122 : Int32)",
		"| (97 : Int32) :: rest =>",
		"structure Glyph where\n  c : Int32",
		"rt.IntToRune n",
		"def size (s : Whisker.Bytes) : Int := ((utf8.runes s).length : Int)",
		"def text (s : Whisker.Bytes) : Whisker.Bytes := utf8.encodeRunes (utf8.runes s)",
		"theorem lower_ensures_1 (c : Int32)",
		"theorem propLower_holds (c : Int32)",
	)
	leanTakesWhole(t, r.Source)
}

// oddStrings are bytes that are and are not valid UTF-8, and oddRunes int32s
// that are and are not code points.
var (
	oddStrings = []string{
		"", "Ab", "é日", "\U0001F600", "\xff", "a\xc3", "\xed\xa0\x80", "\xc0\xaf",
		"\xf4\x90\x80\x80", "\xe3\x81", "\xef\xbf\xbd", "x\x80\x80y",
	}
	oddRunes = []rune{0, 'a', 'é', 0x7FF, 0x800, 0xD7FF, 0xD800, 0xDFFF, 0xE000, 0xFFFD, 0x10000, 0x10FFFF, 0x110000, -1, -0x80000000, 0x7FFFFFFF}
)

// shownBytes writes s as Lean shows its bytes.
func shownBytes(s string) string {
	parts := make([]string, len(s))
	for i := range len(s) {
		parts[i] = strconv.Itoa(int(s[i]))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func bytesOf(s string) string { return "(" + shownBytes(s) + " : Whisker.Bytes)" }

func shownRunes(rs []rune) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		parts[i] = strconv.Itoa(int(r))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// The builtins on runes give in Lean what the runtime gives.
func TestTheRuneBuiltinsDoWhatTheRuntimeDoes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn runes(s String) List[Rune] { toRunes(s) }
fn text(cs List[Rune]) String { runesToString(cs) }
fn code(c Rune) Int { runeToInt(c) }
fn made(n Int) Option[Rune] { intToRune(n) }
`)
	var evals [][2]string
	for _, s := range oddStrings {
		var rs []rune
		for _, v := range rt.ToRunes(rt.NewString(s)).(*rt.List).Items {
			rs = append(rs, v.(*rt.Rune).Val)
		}
		evals = append(evals, [2]string{"runes " + bytesOf(s), shownRunes(rs)})
	}
	for _, c := range oddRunes {
		text := rt.RunesToString(rt.NewList(rt.NewRune(c), rt.NewRune('!'))).(*rt.String).Val
		evals = append(evals,
			[2]string{fmt.Sprintf("text [(%d), 33]", c), shownBytes(text)},
			[2]string{fmt.Sprintf("code (%d)", c), strconv.Itoa(int(c))})
		made := "none"
		if rt.ValidRune(int64(c)) {
			made = fmt.Sprintf("some %d", c)
		}
		evals = append(evals, [2]string{fmt.Sprintf("made (%d)", c), made})
	}
	leanEvals(t, r.Source, evals...)
}

const runeGo = `import (
	"strings"
	"unicode/utf8"
)

func Offsets(s string) int {
	n := 0
	for i, r := range s {
		n = n*31 + i*7 + int(r)
	}
	return n
}

func Keys(s string) int {
	n := 0
	for i := range s {
		n = n*31 + i
	}
	return n
}

func Count(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

func Text(s string) string { return string([]rune(s)) }

func Write(r rune) string {
	var b strings.Builder
	n, _ := b.WriteRune(r)
	b.WriteByte(byte(n))
	return b.String()
}

func Lens(s string) int {
	n := 0
	for _, r := range []rune(s) {
		if r != utf8.RuneError {
			n += utf8.RuneLen(r)
		}
	}
	return n
}
`

// A Go function over the runes of a string, or that writes one, does in Lean
// what it does in Go, on bytes that are not UTF-8 and runes that are no code
// point.
func TestAGoFunctionOverRunesDoesWhatGoDoes(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runeGo, `fn offsets(s String) Int { lib.offsets(s) }
fn keys(s String) Int { lib.keys(s) }
fn count(s String) Int { lib.count(s) }
fn text(s String) String { lib.text(s) }
fn write(r Rune) String { lib.write(r) }
fn lens(s String) Int { lib.lens(s) }
`)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	for _, s := range oddStrings {
		var offsets, keys, count, lens int
		for i, c := range s {
			offsets = offsets*31 + i*7 + int(c)
			keys = keys*31 + i
			count++
			if c != utf8.RuneError {
				lens += utf8.RuneLen(c)
			}
		}
		evals = append(evals,
			[2]string{"offsets " + bytesOf(s), strconv.Itoa(offsets)},
			[2]string{"keys " + bytesOf(s), strconv.Itoa(keys)},
			[2]string{"count " + bytesOf(s), strconv.Itoa(count)},
			[2]string{"text " + bytesOf(s), shownBytes(string([]rune(s)))},
			[2]string{"lens " + bytesOf(s), strconv.Itoa(lens)})
	}
	for _, c := range oddRunes {
		var b strings.Builder
		n, _ := b.WriteRune(c)
		b.WriteByte(byte(n))
		evals = append(evals, [2]string{fmt.Sprintf("write (%d)", c), shownBytes(b.String())})
	}
	leanEvals(t, r.Source, evals...)
}

// A contract that holds of code points only, or of ASCII only, is not one Lean
// can prove: it proves its negation. One that holds of every string is proved
// with the library's lemma.
func TestAWrongContractOfRunesIsNotProved(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn code(c Rune) Int
  ensures result >= 0
{ runeToInt(c) }
fn size(s String) Int
  ensures result == len(s)
{ len(toRunes(s)) }
fn atMost(s String) Int
  ensures result <= len(s)
{ len(toRunes(s)) }
`, "theorem code_ensures_1 (c : Int32)", "theorem size_ensures_1")
	proofs := `
theorem code_is_not : ¬ ∀ c : Int32, code c >= 0 := by
  intro h
  exact absurd (h (-1)) (by decide)

theorem size_is_not : ¬ ∀ s : Whisker.Bytes, s.length < 2 ^ 63 → (size s == (s.length : Int)) = true := by
  intro h
  have := h [195, 169] (by decide)
  simp [size, utf8.runes, utf8.pieces, utf8.rest, utf8.cont] at this

theorem atMost_is (s : Whisker.Bytes) : atMost s <= (s.length : Int) := by
  have := utf8.length_runes s
  simp only [atMost]; omega
`
	out, ok := leanRuns(t, r.Source, proofs)
	if !ok || strings.Contains(out, "error") {
		t.Errorf("lean refuses the file:\n%s\n%s", out, r.Source)
	}
}

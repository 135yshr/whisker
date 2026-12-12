package leanexport_test

import (
	"strings"
	"testing"
)

// A Rune is Lean's Char: a code point that is never a surrogate.
func TestARuneIsAChar(t *testing.T) {
	r := export(t, `fn isLower(c Rune) Bool {
  c >= 'a' && c <= 'z'
}

fn kind(c Rune) Int {
  match c {
    'a' => 1
    'b'..'z' => 2
    _ => 3
  }
}

fn vowel(c Rune) Int {
  match c {
    'a' => 1
    'e' => 1
    _ => 0
  }
}
`, withTheorems)
	for _, want := range []string{
		"def isLower (c : Char) : Bool := c >= 'a' && c <= 'z'\n",
		"def kind (c : Char) : Int64 :=",
		"  | 'a' => 1\n  | 'e' => 1",
		"if __s == 'a' then 1 else if 'b' <= __s && __s <= 'z' then 2 else 3",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("want %q in:\n%s", want, r.Source)
		}
	}
	golden(t, "rune", r.Source)
}

// Lean's \u takes exactly four hex digits, so a code point above 0xFFFF is made
// with Char.ofNat, and is not a pattern.
func TestARuneLiteralInLean(t *testing.T) {
	for lit, want := range map[string]string{
		`'a'`:          `'a'`,
		`' '`:          `' '`,
		`'\n'`:         `'\n'`,
		`'\t'`:         `'\t'`,
		`'\\'`:         `'\\'`,
		`'\''`:         `'\''`,
		`'\r'`:         `'\u000D'`,
		`'\u{0}'`:      `'\u0000'`,
		`'\u{7F}'`:     `'\u007F'`,
		`'あ'`:          `'\u3042'`,
		`'\u{FFFF}'`:   `'\uFFFF'`,
		`'\u{10000}'`:  `(Char.ofNat 65536)`,
		`'😀'`:          `(Char.ofNat 128512)`,
		`'\u{10FFFF}'`: `(Char.ofNat 1114111)`,
	} {
		r := export(t, "fn f() Rune { "+lit+" }\n", withTheorems)
		if !strings.Contains(r.Source, "def f : Char := "+want+"\n") {
			t.Errorf("%s: want %s in:\n%s", lit, want, r.Source)
		}
	}
}

func TestARuneAboveTheBmpIsComparedNotMatched(t *testing.T) {
	r := export(t, "fn f(c Rune) Int {\n  match c {\n    '😀' => 1\n    _ => 2\n  }\n}\n", withTheorems)
	if strings.Contains(r.Source, "| (Char.ofNat") {
		t.Errorf("Char.ofNat is not a pattern:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "== (Char.ofNat 128512)") {
		t.Errorf("want a comparison with the code point:\n%s", r.Source)
	}
}

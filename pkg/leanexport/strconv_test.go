package leanexport_test

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// shownInt writes n as Lean shows an Int.
func shownInt(n int64) string {
	if n < 0 {
		return "(" + strconv.FormatInt(n, 10) + ")"
	}
	return strconv.FormatInt(n, 10)
}

// parseInt, toString, toUInt and toInt are written, and give in Lean what the
// runtime gives.
func TestTheConversionBuiltinsDoWhatTheRuntimeDoes(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn read(s String) Option[Int] { parseInt(s) }
fn ofInt(n Int) String { toString(n) }
fn ofUInt(n UInt) String { toString(n) }
fn ofBool(b Bool) String { toString(b) }
fn ofRune(c Rune) String { toString(c) }
fn ofString(s String) String { toString(s) }
fn natural(n Int) Option[UInt] { toUInt(n) }
fn signed(n UInt) Option[Int] { toInt(n) }
`,
		"def read (s : Whisker.Bytes) : Option Int := rt.ParseInt s",
		"def ofInt (n : Int) : Whisker.Bytes := strconv.itoa n",
		"def ofString (s : Whisker.Bytes) : Whisker.Bytes := s",
		"import Whisker.Std",
	)
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	for _, s := range []string{"", "0", " -12\n", "\u00a0+7\u3000", "9223372036854775807", "9223372036854775808", "-9223372036854775808", "1_0", "0x1", "\xff1"} {
		want := "none"
		if o, ok := rt.ParseInt(rt.NewString(s)).(*rt.Struct); ok && len(o.Fields) == 1 {
			want = "some " + o.Fields["value"].String()
			if strings.HasPrefix(o.Fields["value"].String(), "-") {
				want = "some (" + o.Fields["value"].String() + ")"
			}
		}
		evals = append(evals, [2]string{"read " + bytesOf(s), want})
	}
	for _, n := range []int64{0, 7, -7, math.MaxInt64, math.MinInt64} {
		evals = append(evals, [2]string{"ofInt " + shownInt(n), shownBytes(strconv.FormatInt(n, 10))})
		natural := "none"
		if n >= 0 {
			natural = fmt.Sprintf("some %d", n)
		}
		evals = append(evals, [2]string{"natural " + shownInt(n), natural})
	}
	evals = append(evals,
		[2]string{"ofUInt 18446744073709551615", shownBytes("18446744073709551615")},
		[2]string{"signed 9223372036854775807", "some 9223372036854775807"},
		[2]string{"signed 9223372036854775808", "none"},
		[2]string{"ofBool true", shownBytes("true")},
		[2]string{"ofBool false", shownBytes("false")},
		[2]string{"ofRune (-1)", shownBytes(string(rune(-1)))},
		[2]string{"ofRune 233", shownBytes("é")},
	)
	leanEvals(t, r.Source, evals...)
}

// A printed Int is read back, which the library's lemmas prove; a contract
// that every text is a number, or every Int natural, is not one Lean proves.
func TestAWrongContractOfAConversionIsNotProved(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn back(n Int) Bool
  ensures result
{ parseInt(toString(n)) == Some(n) }
fn all(s String) Bool
  ensures result
{ parseInt(s) != None }
fn natural(n Int) Bool
  ensures result
{ toUInt(n) != None }
`, "theorem back_ensures_1", "theorem all_ensures_1", "theorem natural_ensures_1")
	proofs := `
theorem back_is (n : Int) (lo : -2 ^ 63 ≤ n) (hi : n < 2 ^ 63) : back n = true := by
  simp [back, rt.ParseInt_itoa n lo hi]

theorem all_is_not : ¬ ∀ s : Whisker.Bytes, s.length < 2 ^ 63 → all s = true := by
  intro h
  have := h [] (by decide)
  simp [all, rt.ParseInt, strings.TrimSpace, strings.TrimFunc, strings.TrimLeftFunc, strings.TrimRightFunc,
    strings.posBy, strings.lastBy, strconv.parseInt, strconv.parseNat, strconv.sign] at this

theorem natural_is_not : ¬ ∀ n : Int, -2 ^ 63 ≤ n → n < 2 ^ 63 → natural n = true := by
  intro h
  exact absurd (h (-1) (by decide) (by decide)) (by decide)
`
	out, ok := leanRuns(t, r.Source, proofs)
	if !ok || strings.Contains(out, "error") {
		t.Errorf("lean refuses the file:\n%s\n%s", out, r.Source)
	}
}

const strconvGo = `import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrRange = strconv.ErrRange
var ErrSyntax = strconv.ErrSyntax
var ErrEmpty = errors.New("empty")

func Atoi(s string) (int, error) { return strconv.Atoi(s) }

func Small(s string) (int64, error) { return strconv.ParseInt(s, 10, 8) }

func Natural(s string) (uint64, error) { return strconv.ParseUint(s, 10, 0) }

func Flag(s string) (bool, error) { return strconv.ParseBool(s) }

func Named(s string) error {
	if s == "" {
		return ErrEmpty
	}
	if len(s) > 3 {
		return fmt.Errorf("%q is %d bytes, long: %v", s, len(s), true)
	}
	return errors.New("made " + s)
}

func Out(s string) bool {
	_, err := strconv.Atoi(s)
	return err == strconv.ErrRange
}

func Text(a int, b uint8, s string) string {
	return fmt.Sprintf("%d/%v/%s%%", a, b, s) + strconv.Itoa(a) + strconv.FormatInt(int64(a), 10) +
		strconv.FormatUint(uint64(b), 10) + strconv.FormatBool(a > 0)
}

func Words(s string) int {
	words := strings.Fields(s)
	n := 0
	for _, w := range words {
		n = n*31 + len(w)
	}
	return n
}
`

const strconvWsk = `fn atoi(s String) Result[Int, String] {
  match lib.atoi(s) {
    Ok(n) => Ok(n)
    Err(_) => Err("")
  }
}
fn small(s String) Bool {
  match lib.small(s) {
    Ok(_) => true
    Err(_) => false
  }
}
fn natural(s String) Bool {
  match lib.natural(s) {
    Ok(_) => true
    Err(_) => false
  }
}
fn flag(s String) Bool {
  match lib.flag(s) {
    Ok(_) => true
    Err(_) => false
  }
}
fn named(s String) Bool {
  match lib.named(s) {
    Ok(_) => false
    Err(e) => e == lib.errEmpty
  }
}
fn outOfRange(s String) Bool {
  match lib.atoi(s) {
    Ok(_) => false
    Err(e) => e == lib.errRange
  }
}
fn notNumber(s String) Bool {
  match lib.atoi(s) {
    Ok(_) => true
    Err(e) => e != lib.errSyntax
  }
}
fn out(s String) Bool { lib.out(s) }
fn text(a Int, s String) String { lib.text(a, 200, s) }
fn words(s String) Int { lib.words(s) }
`

// A Go function over strconv, errors.New and fmt's Sprintf and Errorf is
// written, and does in Lean what it does in Go. A parse error wraps ErrRange
// or ErrSyntax: the program's == says so, and Go's does not.
func TestAGoFunctionOverStrconvDoesWhatGoDoes(t *testing.T) {
	t.Parallel()
	r := exportGo(t, strconvGo, strconvWsk)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	wants(t, r, "| made (message : Whisker.Bytes)", "| parseError (range : Bool) (message : Whisker.Bytes)",
		"strconv.Atoi Whisker.GoError.nil Whisker.GoError.parseError s",
		"strconv.ParseInt Whisker.GoError.nil Whisker.GoError.parseError 8 s")
	leanTakesWhole(t, r.Source)
	var evals [][2]string
	message := func(got string, err error) {
		if err == nil {
			evals = append(evals, [2]string{got + " == Whisker.GoError.nil", "true"})
			return
		}
		ctor := "Whisker.GoError.parseError " + strconv.FormatBool(strings.HasSuffix(err.Error(), "value out of range"))
		if !strings.HasPrefix(err.Error(), "strconv.") {
			ctor = "Whisker.GoError.made"
		}
		evals = append(evals, [2]string{fmt.Sprintf("%s == %s %s", got, ctor, bytesOf(err.Error())), "true"})
	}
	for _, s := range []string{"", "1", "-129", "127", "99999999999999999999", "x\"\n\xff", "t", "F"} {
		b := bytesOf(s)
		n, err := strconv.Atoi(s)
		message("(lib.Atoi "+b+").2", err)
		evals = append(evals, [2]string{"(lib.Atoi " + b + ").1.toInt", strconv.Itoa(n)})
		small, err := strconv.ParseInt(s, 10, 8)
		message("(lib.Small "+b+").2", err)
		evals = append(evals, [2]string{"(lib.Small " + b + ").1.toInt", strconv.FormatInt(small, 10)})
		natural, err := strconv.ParseUint(s, 10, 0)
		message("(lib.Natural "+b+").2", err)
		evals = append(evals, [2]string{"(lib.Natural " + b + ").1.toNat", strconv.FormatUint(natural, 10)})
		flag, err := strconv.ParseBool(s)
		message("(lib.Flag "+b+").2", err)
		evals = append(evals, [2]string{"(lib.Flag " + b + ").1", strconv.FormatBool(flag)})

		_, err = strconv.Atoi(s)
		ranged := err != nil && strings.HasSuffix(err.Error(), "value out of range")
		evals = append(evals,
			[2]string{"outOfRange " + b, strconv.FormatBool(ranged)},
			[2]string{"notNumber " + b, strconv.FormatBool(err == nil || ranged)},
			[2]string{"out " + b, "false"})
	}
	evals = append(evals, [2]string{"named " + bytesOf(""), "true"}, [2]string{"named " + bytesOf("a"), "false"})
	message("lib.Named "+bytesOf("a"), fmt.Errorf("made a"))
	long := "a\tb\x00é\u00ad\xff"
	message("lib.Named "+bytesOf(long), fmt.Errorf("%q is %d bytes, long: %v", long, len(long), true))
	for _, a := range []int64{-5, 0, 42} {
		evals = append(evals, [2]string{"text " + shownInt(a) + " " + bytesOf("é"),
			shownBytes(fmt.Sprintf("%d/%v/%s%%%d%d%d%t", a, 200, "é", a, a, 200, a > 0))})
	}
	for _, s := range oddStrings {
		n := 0
		for _, w := range strings.Fields(s + " x\u3000yz") {
			n = n*31 + len(w)
		}
		evals = append(evals, [2]string{"words " + bytesOf(s+" x\u3000yz"), strconv.Itoa(n)})
	}
	leanEvals(t, r.Source, evals...)
}

// A field of a named string type of Go is read as its string, and compared
// as one.
func TestAFieldOfANamedStringTypeIsItsString(t *testing.T) {
	t.Parallel()
	r := exportGo(t, `
type Tag string

type Item struct{ Name Tag }

func Parse(s string) Item { return Item{Name: Tag(s + "!")} }
`, `fn same(a String, b String) Bool { lib.parse(a).name == lib.parse(b).name }
`)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	wants(t, r, "def same (a : Whisker.Bytes) (b : Whisker.Bytes) : Bool")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"same " + bytesOf("é") + " " + bytesOf("é"), "true"},
		[2]string{"same " + bytesOf("a") + " " + bytesOf("b"), "false"},
		[2]string{"same " + bytesOf("\xff") + " " + bytesOf("\xfe"), "false"})
}

package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// madeGo holds Go functions that make errors.
const madeGo = `import (
	"errors"
	"fmt"
)

var ErrNeg = errors.New("negative")

func Positive(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("negative")
	}
	if n == 0 {
		return 0, fmt.Errorf("zero")
	}
	return n, nil
}

func IsNeg(n int) bool {
	_, err := Positive(n)
	return err == ErrNeg
}

func Named(s string) (int, error) {
	if len(s) == 0 {
		return 0, ErrNeg
	}
	return len(s), errors.New("name " + s)
}

func Last(xs []int) error {
	var err error
	for _, x := range xs {
		if x%3 == 0 {
			err = errors.New("third")
		}
	}
	if err != nil && err != ErrNeg {
		return err
	}
	return nil
}
`

// sameModel compares each function named with its model on generated inputs.
func sameModel(t *testing.T, goSrc string, names ...string) {
	t.Helper()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + goSrc}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// contractCase is a call of Go with a contract that holds of it and one that
// does not.
type contractCase struct{ params, call, typ, requires, holds, broken string }

// provesAndBreaks proves the one, and wants a counterexample to the other.
func provesAndBreaks(t *testing.T, goSrc string, cases map[string]contractCase) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			if c.holds != "" {
				wantProved(t, goRun(t, goSrc, strings.Replace(src, "%", c.holds, 1), "f"))
			}
			if r := goRun(t, goSrc, strings.Replace(src, "%", c.broken, 1), "f"); r.Status != verify.Counterexample {
				t.Errorf("%s: %+v, want a counterexample", c.broken, r)
			}
		})
	}
}

func TestTheModelOfMadeErrorsAgreesWithGo(t *testing.T) {
	t.Parallel()
	sameModel(t, madeGo, "lib.Positive", "lib.IsNeg", "lib.Named", "lib.Last")
}

func TestAMadeErrorIsProvedOf(t *testing.T) {
	t.Parallel()
	provesAndBreaks(t, madeGo, map[string]contractCase{
		"its message": {"n Int", "lib.positive(n)", "Result[Int, String]", "n < 0",
			`result == Err("negative")`, `result == Err("zero")`},
		"another":              {"", "lib.positive(0)", "Result[Int, String]", "true", `result == Err("zero")`, `result == Ok(0)`},
		"equal to no sentinel": {"n Int", "lib.isNeg(n)", "Bool", "true", "!result", "result"},
		"of a value":           {"", `lib.named("x")`, "Result[Int, String]", "true", `result == Err("name x")`, `result == Err("name ")`},
	})
}

// numberGo holds Go functions that parse and write numbers.
const numberGo = `import "strconv"

func Atoi(s string) (int, error)         { return strconv.Atoi(s) }
func Int0(s string) (int64, error)       { return strconv.ParseInt(s, 10, 0) }
func Int8(s string) (int64, error)       { return strconv.ParseInt(s, 10, 8) }
func Int16(s string) (int64, error)      { return strconv.ParseInt(s, 10, 16) }
func Int32(s string) (int64, error)      { return strconv.ParseInt(s, 10, 32) }
func Int64(s string) (int64, error)      { return strconv.ParseInt(s, 10, 64) }
func Uint0(s string) (uint64, error)     { return strconv.ParseUint(s, 10, 0) }
func Uint8(s string) (uint64, error)     { return strconv.ParseUint(s, 10, 8) }
func Uint16(s string) (uint64, error)    { return strconv.ParseUint(s, 10, 16) }
func Uint32(s string) (uint64, error)    { return strconv.ParseUint(s, 10, 32) }
func Uint64(s string) (uint64, error)    { return strconv.ParseUint(s, 10, 64) }
func Bool(s string) (bool, error)        { return strconv.ParseBool(s) }
func Itoa(n int) string                  { return strconv.Itoa(n) }
func Format(n int64) string              { return strconv.FormatInt(n, 10) }
func FormatU(n uint64) string            { return strconv.FormatUint(n, 10) }
func FormatB(b bool) string              { return strconv.FormatBool(b) }

func Two(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return n, err
	}
	return n * 2, nil
}
`

// numberTexts are what the parses are compared on: signs, zeros, the limits of
// each bit size and one past them, digits past a limit followed by what is no
// digit, and what Quote writes otherwise than as it is.
var numberTexts = []string{
	"", "+", "-", "0", "-0", "+0", "00", "007", "+5", "-5", "5-", "++1", "+-1", " 1", "1 ", "1_000", "0x1f", "0b1", "0o7", "1.5", "1e3",
	"a", "12a", "é", "\x80", "\"", "\\", "\n", "a b", "~", "１",
	"127", "128", "-128", "-129", "255", "256", "-255", "32767", "32768", "-32768", "-32769", "65535", "65536",
	"2147483647", "2147483648", "-2147483648", "-2147483649", "4294967295", "4294967296",
	"9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809",
	"18446744073709551615", "18446744073709551616", "-18446744073709551616",
	"99999999999999999999x", "1000x", "300x", "12x99999999999999999999999", "200x", "-300x", "00000000000000000000000000001",
	"999999999999999999999999999999", "-999999999999999999999999999999",
}

func TestTheModelOfNumbersAgreesWithGo(t *testing.T) {
	t.Parallel()
	strs := []string{"lib.Atoi", "lib.Int0", "lib.Int8", "lib.Int16", "lib.Int32", "lib.Int64", "lib.Uint0", "lib.Uint8", "lib.Uint16", "lib.Uint32", "lib.Uint64", "lib.Bool", "lib.Two"}
	others := []string{"lib.Itoa", "lib.Format", "lib.FormatU", "lib.FormatB"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + numberGo}, append(strs, others...)...)
	texts := numberTexts
	texts = append(texts, "1", "t", "T", "TRUE", "true", "True", "f", "F", "FALSE", "false", "False", "tRue", "yes")
	for _, f := range funcs {
		if f.Pkg != goModule+"/lib" {
			continue
		}
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			if len(f.Params) == 1 && f.Params[0].Type.Kind == goreader.String {
				cases := make([][]rt.Value, len(texts))
				for i, s := range texts {
					cases[i] = []rt.Value{rt.NewString(s)}
				}
				differ, err := verify.DiffGoOn(f, run, z3, cases)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range differ {
					t.Error(d)
				}
			}
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

func TestANumberParsedIsProvedOf(t *testing.T) {
	t.Parallel()
	provesAndBreaks(t, numberGo, map[string]contractCase{
		"a number":    {"", `lib.atoi("-42")`, "Result[Int, String]", "true", `result == Ok(-42)`, `result == Ok(42)`},
		"its message": {"", `lib.atoi("4x")`, "Result[Int, String]", "true", `result == Err("strconv.Atoi: parsing \"4x\": invalid syntax")`, `result == Err("strconv.ParseInt: parsing \"4x\": invalid syntax")`},
		"out of range": {"", `lib.int8("1000")`, "Result[Int, String]", "true",
			`result == Err("strconv.ParseInt: parsing \"1000\": value out of range")`, `result == Ok(127)`},
		"the limit": {"", `lib.uint8("255")`, "Result[UInt, String]", "true", `result == Ok(255u)`, `result == Ok(254u)`},
		"a sign":    {"", `lib.uint8("+1")`, "Result[UInt, String]", "true", `result == Err("strconv.ParseUint: parsing \"+1\": invalid syntax")`, `result == Ok(1u)`},
		"a bool":    {"", `lib.bool("T")`, "Result[Bool, String]", "true", `result == Ok(true)`, `result == Ok(false)`},
		"written":   {"", `lib.itoa(-12)`, "String", "true", `result == "-12"`, `result == "12"`},
		"of any":    {"n Int", `lib.itoa(n)`, "String", "n == 7", `result == "7"`, `result != "7"`},
		"a text not plain": {"", `lib.atoi("é")`, "Result[Int, String]", "true", "",
			`result == Err("x")`},
	})
}

// What the builtins that convert give is proved of them, and what they do not
// give is not: a type of the program's own, written with its name, is not
// taken for what it is made of.
func TestTheBuiltinsThatConvertAreProvedOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, broken string }{
		"toString":            {"fn f(n Int) String\n  requires n == -3\n  ensures result == \"-3\"\n{\n  toString(n)\n}\n", `result == "3"`},
		"parseInt":            {"fn f(s String) Option[Int]\n  requires s == \" 12 \"\n  ensures result == Some(12)\n{\n  parseInt(s)\n}\n", "result == None"},
		"toUInt":              {"fn f(n Int) Option[UInt]\n  requires n < 0\n  ensures result == None\n{\n  toUInt(n)\n}\n", "result == Some(0u)"},
		"toInt":               {"fn f(n UInt) Option[Int]\n  requires n == 5u\n  ensures result == Some(5)\n{\n  toInt(n)\n}\n", "result == None"},
		"reverse":             {"fn f() List[Int]\n  ensures result == [3, 2, 1]\n{\n  reverse([1, 2, 3])\n}\n", "result == [1, 2, 3]"},
		"piped into parseInt": {"fn f(s String) Option[Int]\n  requires s == \"7\"\n  ensures result == Some(7)\n{\n  s |> parseInt\n}\n", "result == None"},
		"piped into toUInt":   {"fn f(n Int) Option[UInt]\n  requires n == 3\n  ensures result == Some(3u)\n{\n  n |> toUInt\n}\n", "result == None"},
		"piped into toInt":    {"fn f(n UInt) Option[Int]\n  requires n == 3u\n  ensures result == Some(3)\n{\n  n |> toInt\n}\n", "result == None"},
		"its length":          {"fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  reverse(xs)\n}\n", "len(result) == 0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, c.src, "f"); rep.Status != verify.Proved {
				t.Errorf("got %s (%s), breaks %s", rep.Status, rep.Detail, rep.Violates)
			}
			i := strings.Index(c.src, "ensures ") + len("ensures ")
			j := i + strings.Index(c.src[i:], "\n")
			broken := c.src[:i] + c.broken + c.src[j:]
			if rep := run(t, broken, "f"); rep.Status != verify.Counterexample {
				t.Errorf("%s: got %s (%s)", c.broken, rep.Status, rep.Detail)
			}
		})
	}
	// What the runtime writes of other values is not modeled.
	refused(t, "fn f(n UInt) String\n  ensures true\n{\n  toString(n)\n}\n", "toString is given something it is not supported for")
}

// formatGo holds Go functions that format text.
const formatGo = `import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrOwn = errors.New("own")

type Name string

func Pair(k string, n int) string     { return fmt.Sprintf("%s=%d 100%%", k, n) }
func Plain() string                   { return fmt.Sprintf("plain") }
func Percent() string                 { return fmt.Sprintf("%%%%") }
func Kinds(a Name, u uint64, ok bool) string {
	return fmt.Sprintf("%v|%s|%v|%d|%v", a, a, u, u, ok)
}
func Small(a int8, b uint8, r rune) string { return fmt.Sprintf("%d %v %v", a, b, r) }

func Errs(n int) string {
	var err error
	if n > 0 {
		err = errors.New("made " + strconv.Itoa(n))
	}
	if n > 5 {
		err = ErrOwn
	}
	return fmt.Sprintf("[%v][%s]", err, err)
}

func Wrap(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("read %q: %v", s, err)
	}
	return n, nil
}

func Join(xs []string) string {
	var b strings.Builder
	total := 0
	for i, x := range xs {
		n, _ := fmt.Fprintf(&b, "%d:%s;", i, x)
		total += n
	}
	fmt.Fprintf(&b, "%d/%d", total, b.Len())
	return b.String()
}
`

func TestTheModelOfFormatsAgreesWithGo(t *testing.T) {
	t.Parallel()
	sameModel(t, formatGo, "lib.Pair", "lib.Plain", "lib.Percent", "lib.Kinds", "lib.Small", "lib.Errs", "lib.Wrap", "lib.Join")
}

func TestAFormatIsProvedOf(t *testing.T) {
	t.Parallel()
	provesAndBreaks(t, formatGo, map[string]contractCase{
		"a pair":     {"n Int", `lib.pair("k", n)`, "String", "n == -5", `result == "k=-5 100%"`, `result == "k=5 100%"`},
		"percents":   {"", `lib.percent()`, "String", "true", `result == "%%"`, `result == "%%%%"`},
		"any text":   {"k String", `lib.pair(k, 0)`, "String", "true", `contains(result, k)`, `result == k`},
		"nil error":  {"", `lib.errs(0)`, "String", "true", `result == "[<nil>][%!s(<nil>)]"`, `result == "[<nil>][<nil>]"`},
		"a made one": {"", `lib.errs(2)`, "String", "true", `result == "[made 2][made 2]"`, `result == "[own][own]"`},
		"a sentinel": {"", `lib.errs(7)`, "String", "true", `result == "[own][own]"`, `result == "[made 7][made 7]"`},
		"written":    {"", `lib.join(["a", "b"])`, "String", "true", `result == "0:a;1:b;8/8"`, `result == "0:a;1:b;"`},
		"quoted": {"", `lib.wrap("x")`, "Result[Int, String]", "true",
			`result == Err("read \"x\": strconv.Atoi: parsing \"x\": invalid syntax")`, `result == Ok(0)`},
		"quoted not plain": {"", `lib.wrap("\n")`, "Result[Int, String]", "true", "", `result == Ok(0)`},
	})
}

// wrappedGo breaks a text into lines, with the lengths of buffers a loop carries.
const wrappedGo = `import "bytes"

func Fold(s string, lim uint) string {
	var out, word, space bytes.Buffer
	var at uint
	for _, c := range s {
		if c == ' ' {
			at += uint(space.Len() + word.Len())
			space.WriteTo(&out)
			word.WriteTo(&out)
			space.WriteRune(c)
		} else {
			word.WriteRune(c)
			if at+uint(space.Len()+word.Len()) > lim && uint(word.Len()) < lim {
				out.WriteRune('\n')
				at = 0
				space.Reset()
			}
		}
	}
	space.WriteTo(&out)
	word.WriteTo(&out)
	return out.String()
}
`

// The model of a loop that builds strings and reads their lengths is worked out
// on an input: what bounds the length of a string is left out there, where the
// solver would otherwise search for it until its steps ran out.
func TestTheModelOfBuffersMeasuredInALoopIsEvaluated(t *testing.T) {
	t.Parallel()
	sameModel(t, wrappedGo, "lib.Fold")
}

// What a Go function measures, tests or changes of a quoted text is evaluated
// as Go gives it, so that a text that is not plain ASCII does not make the
// model differ from Go.
func TestTheModelOfQuotedTextsThatAreUsedAgreesWithGo(t *testing.T) {
	sameModel(t, `import (
	"fmt"
	"strconv"
	"strings"
)

func Trunc(s string) (int, error) {
	if len(s) > 3 {
		return 0, fmt.Errorf("bad %q", s)
	}
	m := fmt.Sprintf("%v", fmt.Errorf("bad %q", s))
	if len(m) > 12 {
		return 1, nil
	}
	return 0, nil
}

func Escaped(s string) bool { return strings.Contains(fmt.Sprintf("%v", fmt.Errorf("%q", s)), "\\x") }

func Upper(s string) string {
	_, err := strconv.Atoi(s)
	if err == nil {
		return ""
	}
	return strings.ToUpper(fmt.Sprintf("%v", err))
}

func Written(s string) int {
	var b strings.Builder
	fmt.Fprintf(&b, "%v", fmt.Errorf("%q", s))
	return b.Len()
}
`, "lib.Trunc", "lib.Escaped", "lib.Upper", "lib.Written")
}

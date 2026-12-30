package leanexport

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/runtime/rt"
)

// numberInputs are the texts each parse is compared with Go on: the edges of
// each bit size with each sign, what overflows before what is no digit, and
// what is not a number, to be quoted in the message.
var numberInputs = func() []string {
	in := []string{
		"", "0", "1", "-1", "+1", "+", "-", "++1", "-+1", "007", "-0", "+0", "1_000", "0x10", "0b1", "1.5", "1e3",
		" 12 ", "\t-12\n", "\u00a012\u3000", "\u200012", "1 2", "12a", "a12", "１２", "99999999999999999999999x",
		"9999999999999999999x", "x99999999999999999999999", "12\"3", "a\\b", "a\x00b\x07\x08\x0c\n\r\t\x0b\x1f\x7f",
		"\xff", "a\xe2\x82", "\ufffd", "é\u00ad\u2028\U000e0001\U0001F600\u0301", "true", "false", "T", "f", "TRUE",
		"True", "tRue", "yes",
	}
	for _, bits := range []int{8, 16, 32, 64} {
		half := uint64(1) << (bits - 1)
		most := half - 1 + half
		for _, n := range []uint64{half - 2, half - 1, half, half + 1, most - 1, most} {
			for _, sign := range []string{"", "+", "-"} {
				in = append(in, sign+strconv.FormatUint(n, 10))
			}
		}
		in = append(in, strconv.FormatUint(most, 10)+"0", "-"+strconv.FormatUint(most, 10)+"x")
	}
	return append(in, "18446744073709551616", "-18446744073709551616", "000000000000000000000000018446744073709551615")
}()

// quoteInputs are strings of every rune below U+3000, and of runes across the
// rest, for strconv.Quote's choice of what to escape.
var quoteInputs = func() []string {
	var rs []rune
	for r := rune(0); r < 0x3000; r++ {
		rs = append(rs, r)
	}
	for r := rune(0x3000); r <= unicode.MaxRune; r += 251 {
		rs = append(rs, r)
	}
	rs = append(rs, 0xfffd, 0xfffe, 0xffff, 0x10000, 0x10ffff)
	var out []string
	for c := range slices.Chunk(rs, 64) {
		out = append(out, string(c))
	}
	return out
}()

// convChecks are the comparisons of the models of strconv, and of the builtins
// that convert a value, with Go and the runtime.
func convChecks() []stdCheck {
	var cs []stdCheck
	strs := func(name, lean string, inputs []string, f func(string) string) {
		var want []string
		for _, s := range inputs {
			want = append(want, f(s))
		}
		cs = append(cs, stdCheck{name: name, lean: lean, inputs: leanList("Whisker.Bytes", inputs), want: want})
	}
	const ctors = "(none : Option (Bool × Whisker.Bytes)) (fun r m => some (r, m))"
	// parsed is what a parse gives, as Lean shows the model's.
	parsed := func(v any, err error) string {
		if err == nil {
			return fmt.Sprintf("(%v, none)", v)
		}
		ranged := errors.Is(err, strconv.ErrRange)
		return fmt.Sprintf("(%v, some (%v, %s))", v, ranged, leanShow(err.Error()))
	}
	strs("Atoi", "strconv.Atoi "+ctors, numberInputs, func(s string) string {
		v, err := strconv.Atoi(s)
		return parsed(v, err)
	})
	for _, bits := range []int{8, 16, 32, 64} {
		strs(fmt.Sprintf("ParseInt %d", bits), fmt.Sprintf("strconv.ParseInt %s %d", ctors, bits), numberInputs, func(s string) string {
			v, err := strconv.ParseInt(s, 10, bits)
			return parsed(v, err)
		})
		strs(fmt.Sprintf("ParseUint %d", bits), fmt.Sprintf("strconv.ParseUint %s %d", ctors, bits), numberInputs, func(s string) string {
			v, err := strconv.ParseUint(s, 10, bits)
			return parsed(v, err)
		})
	}
	strs("ParseBool", "strconv.ParseBool "+ctors, numberInputs, func(s string) string {
		v, err := strconv.ParseBool(s)
		return parsed(v, err)
	})
	strs("Quote", "strconv.Quote", slices.Concat(stdInputs, numberInputs), func(s string) string {
		return leanShow(strconv.Quote(s))
	})
	// Those of many runes are long: a few in each list.
	long := stdCheck{name: "Quote of every kind of rune", lean: "strconv.Quote"}
	for c := range slices.Chunk(quoteInputs, 8) {
		long.inputs = append(long.inputs, leanList("Whisker.Bytes", c)...)
		for _, s := range c {
			long.want = append(long.want, leanShow(strconv.Quote(s)))
		}
	}
	cs = append(cs, long)
	strs("parseInt", "rt.ParseInt", numberInputs, func(s string) string {
		return leanOption(rt.ParseInt(rt.NewString(s)))
	})

	ints := []int64{0, 1, 9, 10, 11, 99, 100, 101, 12345678901, math.MaxInt64 - 1, math.MaxInt64, -1, -9, -10, -100, math.MinInt64 + 1, math.MinInt64}
	number := func(typ, name, lean string, f func(int64) string, of []int64) {
		var in, want []string
		for _, n := range of {
			in, want = append(in, strconv.FormatInt(n, 10)), append(want, f(n))
		}
		cs = append(cs, stdCheck{name: name, lean: lean, inputs: []string{"([" + strings.Join(in, ", ") + "] : List (" + typ + "))"}, want: want})
	}
	number("Int", "toString Int", "strconv.itoa", func(n int64) string { return leanShow(rt.ToString(rt.NewInt(n)).String()) }, ints)
	number("Int64", "Itoa", "strconv.Itoa", func(n int64) string { return leanShow(strconv.Itoa(int(n))) }, ints)
	number("Int64", "FormatInt", "strconv.FormatInt", func(n int64) string { return leanShow(strconv.FormatInt(n, 10)) }, ints)
	number("Nat", "toString UInt", "strconv.utoa", func(n int64) string { return leanShow(rt.ToString(rt.NewUInt(uint64(n))).String()) }, ints[:11])
	number("UInt64", "FormatUint", "strconv.FormatUint", func(n int64) string { return leanShow(strconv.FormatUint(uint64(n), 10)) }, ints[:11])
	number("Int", "toUInt", "rt.ToUInt", func(n int64) string { return leanOption(rt.ToUInt(rt.NewInt(n))) }, ints)
	number("Nat", "toInt", "rt.UIntToInt", func(n int64) string { return leanOption(rt.UIntToInt(rt.NewUInt(uint64(n)))) }, ints[:11])
	// toInt past the greatest Int, which no int64 above holds.
	cs = append(cs, stdCheck{name: "toInt past", lean: "rt.UIntToInt", inputs: []string{"([9223372036854775808, 18446744073709551615] : List (Nat))"}, want: []string{"none", "none"}})
	cs = append(cs, stdCheck{name: "FormatBool", lean: "strconv.FormatBool", inputs: []string{"([true, false] : List (Bool))"}, want: []string{leanShow("true"), leanShow("false")}})
	var runes, want []string
	for _, r := range stdRunes {
		runes = append(runes, fmt.Sprint(r))
		want = append(want, leanShow(rt.ToString(&rt.Rune{Val: r}).String()))
	}
	return append(cs, stdCheck{name: "toString Rune", lean: "utf8.encode", inputs: []string{"([" + strings.Join(runes, ", ") + "] : List (Int32))"}, want: want})
}

// leanOption writes an Option of a number as Lean shows one.
func leanOption(v rt.Value) string {
	o, ok := v.(*rt.Struct)
	if !ok || len(o.Fields) == 0 {
		return "none"
	}
	n := o.Fields["value"].String()
	if strings.HasPrefix(n, "-") {
		return "some (" + n + ")"
	}
	return "some " + n
}

package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A rune is the int32 it is, in a parameter, a result, a local or a literal,
// which is the constant it stands for in the type go/types gives it.
func TestARuneIsReadAsAnInt32(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"rn/rn.go": "package rn\n\n" +
			"func Param(r rune) int { return 1 }\n" +
			"func Result(n int) rune { return 'a' }\n" +
			"func Local(n int) int {\n\tr := 'a'\n\tif n > 0 {\n\t\treturn 1\n\t}\n\treturn n + int(r)\n}\n" +
			"func Literal(n int) bool { return n == 'a' }\n" +
			"func Int32(n int32) int32 { return n + 1 }\n",
	})
	for _, name := range []string{"Param", "Result", "Local", "Literal", "Int32"} {
		if _, rej := r.Read(module+"/rn", name); rej != nil {
			t.Errorf("%s: %v", name, rej)
		}
	}
	f, _ := r.Read(module+"/rn", "Result")
	if f != nil {
		if got := f.Results[0].Type; got.Kind != goreader.Int || got.Bits != 32 || !got.Signed {
			t.Errorf("a rune is read as %+v, want an int32", got)
		}
	}
}

// []rune(s), string(rs) and a range over a string are read: the range is over
// []rune(s). A range that names the byte offset, and conversions of a string
// to anything but runes, are not.
func TestRunesOfAStringAreRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"rn/rn.go": "package rn\n\n" +
			"func Count(s string) int {\n\tn := 0\n\tfor range s {\n\t\tn++\n\t}\n\treturn n\n}\n" +
			"func Each(s string) int {\n\tn := 0\n\tfor _, r := range s {\n\t\tif r > 127 {\n\t\t\tn++\n\t\t}\n\t}\n\treturn n\n}\n" +
			"func Back(s string) string {\n\trs := []rune(s)\n\trs[0] = 'x'\n\treturn string(rs)\n}\n" +
			"func Offset(s string) int {\n\tfor i := range s {\n\t\treturn i\n\t}\n\treturn 0\n}\n" +
			"func Str(n rune) string { return string(n) }\n",
	})
	for _, name := range []string{"Count", "Each", "Back"} {
		if _, rej := r.Read(module+"/rn", name); rej != nil {
			t.Errorf("%s: %v", name, rej)
		}
	}
	for name, want := range map[string]string{
		"Offset": "rn/rn.go:25: the byte offset a range over a string gives is not read",
		"Str":    "rn/rn.go:30: a conversion to or from a string is not read, but for []rune(s) and string(rs)",
	} {
		_, rej := r.Read(module+"/rn", name)
		if rej == nil || !strings.HasPrefix(rej.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, rej, want)
		}
	}
}

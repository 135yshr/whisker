package goreader_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// loopsOf is the loops a function's body holds, at its top level.
func loopsOf(f *goreader.Func) []*goreader.For {
	var out []*goreader.For
	for _, s := range f.Body {
		if l, ok := s.(*goreader.For); ok {
			out = append(out, l)
		}
	}
	return out
}

// A loop that reads the elements of a slice of strings, or of structs that
// hold one, is read and marked, so that the model of it is evaluated with
// the loop said at every index (see #159). A loop over other slices is not
// marked.
func TestALoopOverStringsIsReadAndMarked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src     string
		strings bool
	}{
		"range over strings":               {"func F(xs []string) bool {\n\tfor _, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}", true},
		"index of strings":                 {"func F(xs []string) int {\n\tfor i := 0; i < len(xs); i++ {\n\t\tif xs[i] == \"\" {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"range over structs with a string": {"type T struct{ Name string }\n\nfunc F(xs []T) int {\n\tfor _, x := range xs {\n\t\tif len(x.Name) == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", true},
		"slice of strings":                 {"func F(xs []string, n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tys := xs[i:]\n\t\tif len(ys) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"range over an array of strings":   {"func F(xs [3]string) int {\n\tfor i, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"slice of ints":                    {"func F(xs []int, n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tys := xs[i:]\n\t\tif len(ys) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", false},
		"range over ints":                  {"func F(xs []int) int {\n\tfor _, x := range xs {\n\t\tif x == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", false},
		"range over structs of ints":       {"type T struct{ N int }\n\nfunc F(xs []T) int {\n\tfor _, x := range xs {\n\t\tif x.N == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", false},
		"a string's bytes":                 {"func F(s string) int {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, tc.src), "F")
			loops := loopsOf(f)
			if len(loops) != 1 {
				t.Fatalf("read %d loops, want 1", len(loops))
			}
			if loops[0].Strings != tc.strings {
				t.Errorf("Strings = %v, want %v", loops[0].Strings, tc.strings)
			}
		})
	}
}

// A loop over strings does not mark the loop after it.
func TestALoopOverStringsDoesNotMarkTheNextLoop(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(xs []string, n int) int {\n\tfor _, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\tfor i := 0; i < n; i++ {\n\t\tif i > 3 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn 0\n}"), "F")
	loops := loopsOf(f)
	if len(loops) != 2 || !loops[0].Strings || loops[1].Strings {
		t.Fatalf("loops %v, want the first marked and the second not", loops)
	}
}

// A slice of strings read outside a loop does not mark the loop that follows.
func TestAStringSliceOutsideALoopDoesNotMarkTheNextLoop(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(xs []string, n int) int {\n\tm := len(xs[0])\n\tfor i := 0; i < n; i++ {\n\t\tif i > m {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn 0\n}"), "F")
	loops := loopsOf(f)
	if len(loops) != 1 || loops[0].Strings {
		t.Fatalf("loops %v, want one that is not marked", loops)
	}
}

// pickString gives strings that hold bytes which encode no rune, U+FFFD
// written out, and runes of each width.
const pickString = "func pick(n int) string {\n\tswitch (n%8 + 8) % 8 {\n\tcase 0:\n\t\treturn \"\"\n\tcase 1:\n\t\treturn \"a\\xffb\"\n\tcase 2:\n\t\treturn \"é\\uFFFD€\"\n\tcase 3:\n\t\treturn \"\\xef\\xbf\"\n\tcase 4:\n\t\treturn \"\\xed\\xa0\\x80z\"\n\tcase 5:\n\t\treturn \"\\U0001F600\\x80\\uFFFD\\xef\"\n\tcase 6:\n\t\treturn \"\\xc0\\xaf\\xf4\\x90\\x80\\x80q\"\n\t}\n\treturn \"xy\\uFFFD\"\n}\n"

// rangeForms are ranges over a string that name the byte offset, each a body
// of func(a, b int, xs []int) int.
var rangeForms = map[string]string{
	"Both":      "h := 0\n\tfor i, r := range pick(a) + pick(b) + pick(len(xs)) {\n\t\th = (h*31 + i*7 + int(r)) % 100003\n\t}\n\treturn h",
	"Index":     "h := 0\n\tfor i := range pick(a) + pick(b) {\n\t\th = h*11 + i\n\t}\n\treturn h",
	"Continue":  "h := 0\n\tfor i, r := range pick(a) + pick(b) {\n\t\tif r == 'a' || r == 0xFFFD {\n\t\t\tcontinue\n\t\t}\n\t\th = h*31 + i\n\t}\n\treturn h",
	"Break":     "h := 0\n\tfor i, r := range pick(a) + pick(b) {\n\t\tif i > b {\n\t\t\th += int(r)\n\t\t\tbreak\n\t\t}\n\t\th = h*31 + i\n\t}\n\treturn h",
	"Changed":   "h := 0\n\tfor i, r := range pick(a) + pick(b) {\n\t\ti += 100\n\t\tr++\n\t\th = (h*31 + i + int(r)) % 100003\n\t}\n\treturn h",
	"Held":      "s := pick(a) + pick(b)\n\th := 0\n\tfor i := range s {\n\t\ts = \"\"\n\t\th = h*31 + i + len(s)\n\t}\n\treturn h",
	"Returns":   "for i, r := range pick(a) + pick(b) {\n\t\tif r == 0xFFFD {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1",
	"Nested":    "h := 0\n\tfor i := range pick(a) + pick(b) {\n\t\tfor j, r := range pick(i) {\n\t\t\tif r == 'x' {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\th = (h*31 + j + i*5) % 100003\n\t\t}\n\t}\n\treturn h",
	"Labeled":   "h := 0\nouter:\n\tfor i := range pick(a) + pick(b) {\n\t\tfor j := range pick(i) {\n\t\t\tif j > 2 {\n\t\t\t\tcontinue outer\n\t\t\t}\n\t\t\th = (h*31 + j + i*5) % 100003\n\t\t}\n\t}\n\treturn h",
	"RestSlice": "s := pick(a) + pick(b)\n\th := 0\n\tfor i := range s {\n\t\th = (h*31 + len(s[i:])) % 100003\n\t}\n\treturn h",
}

// A range over a string gives each rune's byte offset in the bytes of the
// string, whether they encode runes or not.
func TestARangeOverAStringGivesTheOffsetsGoGives(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(pickString)
	var names []string
	for n, body := range rangeForms {
		names = append(names, n)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\t%s\n}\n", n, body)
	}
	for i := range 150 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 23)), scope: []string{"a", "b", "s"}, strings: true}
		for range 2 {
			g.stmt(1)
		}
		g.loop(1)
		name := fmt.Sprintf("S%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\ts, fuel := 0, 200\n\t_ = fuel\n%s\treturn s*1000 + a*10 + b\n}\n", name, g.b.String())
	}
	sameAsGo(t, src.String(), names)
}

func TestARangeThatAssignsAnOffsetDeclaredBeforeIsNotRead(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "func F(s string) int {\n\ti := 0\n\tfor i = range s {\n\t}\n\treturn i\n}").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "assigns variables declared outside it") {
		t.Fatalf("got %v", rej)
	}
}

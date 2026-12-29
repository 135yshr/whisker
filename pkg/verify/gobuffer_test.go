package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// bufferGo holds Go functions that build strings in buffers, make slices with
// a capacity and name errors of the standard library.
const bufferGo = `import (
	"bytes"
	"path"
	"strings"
	"unicode"
)

var ErrPattern = path.ErrBadPattern

func Join(a, b string) string {
	var w strings.Builder
	w.WriteString(a)
	w.WriteByte(':')
	w.WriteString(b)
	return w.String()
}

func Bytes(a, b int, s string) string {
	var w bytes.Buffer
	w.WriteByte(byte(a))
	w.WriteRune(rune(b))
	n, err := w.WriteString(s)
	if err != nil {
		return "error"
	}
	if n > 2 {
		w.WriteByte(s[0])
	}
	return w.String()
}

func Moved(a, b string) int {
	x := bytes.NewBufferString(a)
	y := new(bytes.Buffer)
	y.WriteString(b)
	n, _ := x.WriteTo(y)
	m, _ := y.WriteTo(x)
	return int(n)*10000 + int(m)*100 + x.Len() + y.Len()
}

func Words(s string) string {
	init := make([]byte, 0, len(s))
	out := bytes.NewBuffer(init)
	var word bytes.Buffer
	for _, c := range s {
		if unicode.IsSpace(c) {
			word.WriteTo(out)
			word.Reset()
			out.WriteByte('_')
			continue
		}
		word.WriteRune(c)
	}
	if word.Len() > 0 {
		word.WriteTo(out)
	}
	return out.String()
}

func Grown(n int) int {
	var w strings.Builder
	w.Grow(n)
	w.WriteString("ab")
	return w.Len()
}

func Grows(n int) int {
	var w strings.Builder
	for i := 0; i < 4 && i < n-w.Len(); i++ {
		w.WriteByte('x')
	}
	return w.Len()
}

func Room(n, c int) int {
	xs := make([]int, n, c)
	xs = append(xs, 7)
	return len(xs)
}

func Check(n int) error {
	if n > 0 {
		return ErrPattern
	}
	if n < 0 {
		return path.ErrBadPattern
	}
	return nil
}

func Same(n int) bool {
	return Check(n) == ErrPattern
}
`

// The model of each of them agrees with Go on generated inputs.
func TestTheModelOfBuffersAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Join", "lib.Bytes", "lib.Moved", "lib.Words", "lib.Room", "lib.Same", "lib.Grown", "lib.Grows"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + bufferGo}, names...)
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

// What holds of them is proved, and what does not is not.
func TestABufferIsProvedOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ params, call, typ, requires, holds, broken string }{
		"join":           {"a String, b String", "lib.join(a, b)", "String", "true", `result == a + ":" + b`, "result == a + b"},
		"join of one":    {"a String", `lib.join(a, "é")`, "String", "true", `result == a + ":é"`, `result == a + ":e"`},
		"an invalid":     {"", `lib.bytes(65, -1, "")`, "String", "true", "result == \"A\uFFFD\"", `result == "A"`},
		"moved":          {"", `lib.moved("ab", "c")`, "Int", "true", "result == 20303", "result == 20302"},
		"words":          {"", `lib.words("a b")`, "String", "true", `result == "a_b"`, `result == "a b"`},
		"grown":          {"n Int", "lib.grown(n)", "Int", "n >= 0 && n < 10", "result == 2", "result == 2 + n"},
		"grown negative": {"n Int", "lib.grown(n)", "Int", "n >= 0 && n < 10", "result == 2", "result == 3"},
		"grows":          {"", "lib.grows(2)", "Int", "true", "result == 1", "result == 2"},
		"room":           {"n Int, c Int", "lib.room(n, c)", "Int", "n >= 0 && n <= c && c < 5", "result == n + 1", "result == c + 1"},
		"same":           {"n Int", "lib.same(n)", "Bool", "n != 0", "result", "!result"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			wantProved(t, goRun(t, bufferGo, strings.Replace(src, "%", c.holds, 1), "f"))
			if r := goRun(t, bufferGo, strings.Replace(src, "%", c.broken, 1), "f"); r.Status == verify.Proved {
				t.Errorf("%s is proved", c.broken)
			}
		})
	}
}

// What Go panics on of a buffer or of a slice made with a capacity is not
// proved past.
func TestAPanicOfABufferIsNotProvedPast(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ params, call, requires string }{
		"a negative count":             {"n Int", "lib.grown(n)", "n < 10"},
		"a count past what is modeled": {"n Int", "lib.grown(n)", "n >= 0"},
		"a capacity below the length":  {"n Int, c Int", "lib.room(n, c)", "n >= 0 && n < 5 && c >= 0"},
		"a negative length":            {"n Int", "lib.room(n, 3)", "n < 3"},
		"a capacity past what is made": {"c Int", "lib.room(0, c)", "c >= 0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") Int\n  requires " + c.requires + "\n  ensures true\n{\n  " + c.call + "\n}\n"
			if r := goRun(t, bufferGo, src, "f"); r.Status == verify.Proved {
				t.Errorf("proved: %+v", r)
			}
		})
	}
}

package goreader_test

import (
	"strings"
	"testing"
)

const bufferImports = "import (\n\t\"bytes\"\n\t\"strings\"\n)\n\nvar _ = bytes.NewBuffer\nvar _ = strings.Index\n\n"

// A buffer that nothing but its variable reaches is read as the string
// written to it.
func TestBuffersAreRead(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a builder":         "func F(s string) string {\n\tvar b strings.Builder\n\tb.WriteString(s)\n\tb.WriteByte('x')\n\tb.WriteRune('é')\n\treturn b.String()\n}",
		"two at once":       "func F(s string) int {\n\tvar a, b bytes.Buffer\n\ta.WriteString(s)\n\ta.WriteTo(&b)\n\treturn a.Len() + b.Len()\n}",
		"written out":       "func F(s string) string {\n\ta := strings.Builder{}\n\tvar b = bytes.Buffer{}\n\ta.WriteString(s)\n\tb.WriteString(a.String())\n\treturn b.String()\n}",
		"made by address":   "type S struct{ P []byte }\n\nfunc F(n int) int {\n\tvar s S\n\treturn g(s.P)\n}\n\nfunc g(p []byte) int {\n\tx := &strings.Builder{}\n\ty := new(bytes.Buffer)\n\tx.Write(p)\n\ty.Write(nil)\n\treturn x.Len() + y.Len()\n}",
		"of a string":       "func F(s string) string {\n\tb := bytes.NewBufferString(s)\n\tc := bytes.NewBuffer(nil)\n\tb.WriteTo(c)\n\treturn c.String()\n}",
		"with room":         "func F(s string) string {\n\troom := make([]byte, 0, len(s))\n\tb := bytes.NewBuffer(room)\n\tc := bytes.NewBuffer(make([]byte, 0, 8))\n\tb.WriteString(s)\n\tb.WriteTo(c)\n\treturn c.String()\n}",
		"results dropped":   "func F(s string) int {\n\tvar b strings.Builder\n\t_, _ = b.WriteString(s)\n\t_ = b.WriteByte(1)\n\treturn b.Len()\n}",
		"results taken":     "func F(s string) int {\n\tvar b bytes.Buffer\n\tn, err := b.WriteString(b.String() + s)\n\tif err != nil {\n\t\treturn -1\n\t}\n\tif _, err := b.WriteRune('a'); err != nil {\n\t\treturn -2\n\t}\n\treturn n\n}",
		"reset and grown":   "func F(n int) string {\n\tvar b strings.Builder\n\tb.Grow(n)\n\tb.Reset()\n\treturn b.String()\n}",
		"in loops":          "func F(s string) string {\n\tvar b strings.Builder\n\tfor _, r := range s {\n\t\tif r == 'a' {\n\t\t\tcontinue\n\t\t}\n\t\tb.WriteRune(r)\n\t}\n\tfor i := 0; i < b.Len(); i++ {\n\t\tif i > 3 {\n\t\t\tbreak\n\t\t}\n\t\tvar c bytes.Buffer\n\t\tc.WriteByte(s[0])\n\t\tb.WriteString(c.String())\n\t}\n\treturn b.String()\n}",
		"a slice with room": "func F(n int) int {\n\txs := make([]int, 0, n)\n\txs = append(xs, 1)\n\tvar ys = make([]int, 1, 2)\n\tys[0] = 2\n\treturn xs[0] + len(ys)\n}",
		"room, never read":  "func F() int {\n\txs := make([]int, 2, 4)\n\treturn len(xs)\n}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, bufferImports+src), "F")
			if !f.HardToProve() {
				t.Error("a form newly read is not marked as hard to prove")
			}
		})
	}
}

func TestBuffersUsedOtherwiseAreNotRead(t *testing.T) {
	t.Parallel()
	const otherwise = "is a buffer, and here it is used otherwise"
	const made = "is made here other than as a buffer of its own"
	for _, c := range []struct{ name, src, reason string }{
		{"copied", "func F() int {\n\tvar a strings.Builder\n\tb := a\n\treturn b.Len()\n}", made},
		{"a pointer copied", "func F() int {\n\ta := new(bytes.Buffer)\n\tb := a\n\tb.WriteByte(1)\n\treturn a.Len()\n}", made},
		{"declared by a loop", "func F() int {\n\tn := 0\n\tfor a := (strings.Builder{}); n < 3; n++ {\n\t\ta.WriteByte(1)\n\t}\n\treturn n\n}", "is a buffer declared by a loop"},
		{"assigned again", "func F() int {\n\tvar a strings.Builder\n\ta = strings.Builder{}\n\treturn a.Len()\n}", otherwise},
		{"passed on", "func g(b *strings.Builder) { b.WriteByte(1) }\n\nfunc F() int {\n\tvar a strings.Builder\n\tg(&a)\n\treturn a.Len()\n}", otherwise},
		{"address kept", "func F() int {\n\tvar a bytes.Buffer\n\tp := &a\n\tp.WriteByte(1)\n\treturn a.Len()\n}", made},
		{"in a struct", "type S struct{ B *bytes.Buffer }\n\nfunc F() int {\n\ta := new(bytes.Buffer)\n\t_ = S{B: a}\n\treturn a.Len()\n}", otherwise},
		{"returned", "func F() string {\n\ta := new(bytes.Buffer)\n\treturn g(a)\n}\n\nfunc g(b *bytes.Buffer) string { return b.String() }", otherwise},
		{"compared", "func F() bool {\n\ta := new(bytes.Buffer)\n\treturn a == nil\n}", otherwise},
		{"a method value", "func F() int {\n\tvar a bytes.Buffer\n\tf := a.Len\n\treturn f()\n}", otherwise},
		{"captured", "func F() int {\n\tvar a bytes.Buffer\n\tf := func() { a.WriteByte(1) }\n\tf()\n\treturn a.Len()\n}", "a function value (a closure) is not read"},
		{"deferred", "func F() int {\n\tvar a bytes.Buffer\n\tdefer a.Reset()\n\treturn a.Len()\n}", "defer is not read"},
		{"Bytes", "func F() int {\n\tvar a bytes.Buffer\n\treturn len(a.Bytes())\n}", "a call of Bytes on a buffer is not read"},
		{"Truncate", "func F() int {\n\tvar a bytes.Buffer\n\ta.Truncate(0)\n\treturn a.Len()\n}", "a call of Truncate on a buffer is not read"},
		{"ReadByte", "func F() int {\n\ta := bytes.NewBufferString(\"x\")\n\t_, _ = a.ReadByte()\n\treturn a.Len()\n}", "a call of ReadByte on a buffer is not read"},
		{"Cap", "func F() int {\n\tvar a strings.Builder\n\treturn a.Cap()\n}", "a call of Cap on a buffer is not read"},
		{"a write as a value", "func F() error {\n\tvar a bytes.Buffer\n\treturn a.WriteByte(1)\n}", "is read only as a statement or as the value of an assignment"},
		{"written to itself", "func F() int {\n\tvar a bytes.Buffer\n\ta.WriteTo(&a)\n\treturn a.Len()\n}", otherwise},
		{"written to a builder", "func F() int {\n\tvar a bytes.Buffer\n\tvar b strings.Builder\n\ta.WriteTo(&b)\n\treturn b.Len()\n}", otherwise},
		{"made of bytes it is given", "func F(p []byte) int {\n\ta := bytes.NewBuffer(p)\n\ta.WriteByte(1)\n\treturn len(p)\n}", "used nowhere else"},
		{"made of bytes with a length", "func F() int {\n\ta := bytes.NewBuffer(make([]byte, 3))\n\treturn a.Len()\n}", made},
		{"room used twice", "func F() int {\n\troom := make([]byte, 0, 4)\n\ta := bytes.NewBuffer(room)\n\tb := bytes.NewBuffer(room)\n\ta.WriteByte(1)\n\tb.WriteByte(2)\n\treturn int(a.String()[0])\n}", "used nowhere else"},
		{"room used too", "func F() int {\n\troom := make([]byte, 0, 4)\n\ta := bytes.NewBuffer(room)\n\ta.WriteByte(1)\n\treturn len(room)\n}", "used nowhere else"},
		{"room given", "func F(p []byte) int {\n\ta := bytes.NewBuffer(p)\n\treturn a.Len()\n}", "used nowhere else"},
		{"a nil pointer", "func F() int {\n\tvar a *bytes.Buffer\n\treturn a.Len()\n}", made},
		{"a parameter", "func F(a *strings.Builder) int {\n\treturn a.Len()\n}", "is not read"},
		{"a value parameter", "func F(a bytes.Buffer) int {\n\treturn a.Len()\n}", "is not read"},
		{"a field", "type S struct{ B strings.Builder }\n\nfunc F(s S) int {\n\treturn s.B.Len()\n}", "is not read"},
		{"appended to a slice from room", "func F() int {\n\txs := make([]int, 0, 9)\n\tys := xs\n\treturn len(ys)\n}", "could share its elements"},
		{"cut past the length", "func F() int {\n\txs := make([]int, 0, 9)\n\treturn len(xs[:5])\n}", "could share its elements"},
		{"kept in a struct", "type S struct{ X []int }\n\nfunc F() int {\n\txs := make([]int, 0, 9)\n\ts := S{xs}\n\treturn len(s.X)\n}", "could share its elements"},
		{"cap", "func F() int {\n\txs := make([]int, 0, 9)\n\treturn cap(xs)\n}", "the builtin cap is not read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, bufferImports+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}

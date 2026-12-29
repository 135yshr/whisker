package goreader_test

import "testing"

// A function with a form that was not read before says so, and so does one
// that calls it: what is not decided of a contract over it is skipped, as it
// was. One read before does not, or it would be given less than it was.
func TestWhatIsNewlyReadSaysSo(t *testing.T) {
	t.Parallel()
	const bump = "\nfunc bump(p *int) { *p++ }\n"
	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"a buffer":                    {`import "strings"` + "\n\nfunc F(s string) string { var b strings.Builder; b.WriteString(s); return b.String() }", true},
		"make with a capacity":        {"func F(n int) int { return len(make([]int, 0, n)) }", true},
		"a made error":                {`import "errors"` + "\n\nfunc F() error { return errors.New(\"no\") }", true},
		"fmt":                         {`import "fmt"` + "\n\nfunc F(n int) string { return fmt.Sprintf(\"%d\", n) }", true},
		"strconv":                     {`import "strconv"` + "\n\nfunc F(n int) string { return strconv.Itoa(n) }", true},
		"a pointer written through":   {"func F(n int) int { bump(&n); return n }" + bump, true},
		"a call in a conversion":      {"func F(n int) int64 { x := int64(f(&n)); return x }\n\nfunc f(p *int) int { *p++; return *p }", true},
		"the byte offset of a range":  {"func F(s string) int { t := 0; for i := range s { t = i }; return t }", true},
		"a method of no struct":       {"type V string\n\nfunc (v V) M() int { return len(v) }\n\nfunc F(s string) int { return V(s).M() }", true},
		"a local pointer":             {"func F(a int) int { p := &a; a++; return *p }", true},
		"a function variable":         {"func F(a int) int { f := g; r := f(a); return r }\n\nfunc g(a int) int { return a }", true},
		"the address of a result":     {"func F(n int) *int { x := n; return &x }", true},
		"a struct of 4097 fields":     {"type S struct {\n\tW int\n\tC [64][64]bool\n}\n\nfunc F(s S) int { return s.W }", true},
		"a struct of 4096 fields":     {"type S struct {\n\tC [64][64]bool\n}\n\nfunc F(s S) bool { return s.C[0][0] }", false},
		"a loop":                      {"func F(n int) int { t := 0; for i := 0; i < n; i++ { t += i }; return t }", false},
		"a range over the runes":      {"func F(s string) int { t := 0; for _, r := range s { t += int(r) }; return t }", false},
		"a loop with a condition":     {"func F(n int) int { for n > 1 { n /= 2 }; return n }", false},
		"a pointer to a struct value": {"type S struct{ N int }\n\nfunc F(n int) int { p := &S{N: n}; return p.N }", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, c.src), "F")
			if got := f.ReadsNew(); got != c.want {
				t.Errorf("ReadsNew() = %v, want %v", got, c.want)
			}
			if c.want && !f.HardToProve() {
				t.Error("it is not hard to prove")
			}
		})
	}
}

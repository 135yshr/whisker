package verify

import (
	"fmt"
	"math/rand/v2"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// utf8Cases are strings whose runes the solver's decoder is held to: valid
// UTF-8 of each width, and each way UTF-8 is invalid, then random bytes, most
// of them of the high half.
func utf8Cases() []string {
	cases := []string{
		"", "a", "héllo", "日本", "😀x", "\U0010FFFF", "߿ࠀ￿\U00010000",
		"\x80", "\xbf", "\xc0\xaf", "\xc1\xbf", "\xc2", "\xc2\x7f", "\xc2\xc0", "\xdf\xbf",
		"\xe0\x80\x80", "\xe0\x9f\xbf", "\xe0\xa0\x80", "\xe6\x97", "\xed\x9f\xbf", "\xed\xa0\x80",
		"\xee\x80\x80", "\xef\xbf\xbd", "\xf0\x8f\xbf\xbf", "\xf0\x90\x80\x80", "\xf0\x9f\x98",
		"\xf4\x8f\xbf\xbf", "\xf4\x90\x80\x80", "\xf5\x80\x80\x80", "\xf8", "\xfe\xff", "a\xffb\xc3",
	}
	r := rand.New(rand.NewPCG(1, 2))
	pick := []byte{0x00, 0x41, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc2, 0xdf, 0xe0, 0xe1, 0xed, 0xef, 0xf0, 0xf1, 0xf4, 0xf5, 0xff}
	for range 120 {
		b := make([]byte, 1+r.IntN(7))
		for i := range b {
			b[i] = pick[r.IntN(len(pick))]
		}
		cases = append(cases, string(b))
	}
	// Longer strings, as a comparison with Go gives, whose decoding it takes
	// as Go's (see opaqueDecoding).
	for range 10 {
		b := make([]byte, 20+r.IntN(21))
		for i := range b {
			b[i] = pick[r.IntN(len(pick))]
		}
		cases = append(cases, string(b))
	}
	return cases
}

// The solver's UTF-8 is Go's: utf8_from of each case is []rune of it, and
// utf8_enc of runes, code points or not, is string of them.
func TestTheSolversUTF8IsGos(t *testing.T) {
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	tr := &translator{declared: map[string]bool{}}
	l := sort{elem: &runeSort}
	dec, enc := tr.utf8Fun(l, true), tr.utf8Fun(l, false)
	list := func(rs []rune) string {
		term := nilOf(l)
		for i := len(rs) - 1; i >= 0; i-- {
			term = fmt.Sprintf("(cons_%s %s %s)", l.smt(), bvLit(int64(rs[i]), runeSort), term)
		}
		return term
	}
	var head strings.Builder
	head.WriteString("(set-option :encoding ascii)\n(set-logic ALL)\n")
	for _, d := range append(tr.datatypes, tr.funs...) {
		head.WriteString(d + "\n")
	}
	// Each case is a script of its own: z3 5.5 unfolds a recursive function
	// over a long string slowly once it has been pushed and popped.
	var scripts, what []string
	for _, s := range utf8Cases() {
		var b strings.Builder
		fmt.Fprintf(&b, "(declare-const s String)\n(assert (= s %s))\n", stringLit(s))
		for k := range len(s) {
			fmt.Fprintf(&b, "(assert (= (byte_at s (_ bv%d 64)) (_ bv%d 8)))\n", k, s[k])
		}
		fmt.Fprintf(&b, "(assert (not (= (%s s (_ bv0 64)) %s)))\n(check-sat)\n", dec, list([]rune(s)))
		scripts = append(scripts, b.String())
		what = append(what, fmt.Sprintf("the runes of %q", s))
	}
	r := rand.New(rand.NewPCG(3, 4))
	runes := [][]rune{{-1}, {0}, {0x7f, 0x80}, {0x7ff, 0x800}, {0xd7ff, 0xd800, 0xdfff, 0xe000}, {0xffff, 0x10000}, {0x10ffff, 0x110000}, {-0x80000000, 0x7fffffff}}
	for range 40 {
		rs := make([]rune, 1+r.IntN(4))
		for i := range rs {
			rs[i] = []rune{-1, 0x41, 0xe9, 0x65e5, 0xd800, 0x1f600, 0x10ffff, 0x110000}[r.IntN(8)]
		}
		runes = append(runes, rs)
	}
	for _, rs := range runes {
		scripts = append(scripts, fmt.Sprintf("(assert (not (= (%s %s) %s)))\n(check-sat)\n", enc, list(rs), stringLit(string(rs))))
		what = append(what, fmt.Sprintf("the UTF-8 of %v", rs))
	}
	got := make([]string, len(scripts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, sc := range scripts {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			cmd := exec.Command(z3, "-in", "-T:60")
			cmd.Stdin = strings.NewReader(head.String() + sc)
			out, err := cmd.Output()
			got[i] = strings.TrimSpace(string(out))
			if err != nil {
				got[i] += " (" + err.Error() + ")"
			}
		})
	}
	wg.Wait()
	for i, g := range got {
		if g != "unsat" {
			t.Errorf("%s: the solver's differs from Go's (%s)", what[i], g)
		}
	}
}

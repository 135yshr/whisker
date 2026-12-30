package verify

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// quoteDef defines go_quote as strconv.Quote gives it, of every string: what a
// model is evaluated with, to compare it with Go. A proof keeps it undeclared
// (quoteDecl), since the solver cannot reason through the definition, but an
// input fixes every string, so the definition is only worked out. A text left
// unknown there could not be compared at all: what the Go code measures or
// tests of it decides what it returns.
//
// A string is its bytes, as in Go: each rune is decoded as
// utf8.DecodeRuneInString does, and written as strconv.Quote writes it.
var quoteDef = sync.OnceValue(func() string {
	// The code points strconv.IsPrint takes, as the bounds where the answer
	// changes: it is false below the first, true from it, and so on.
	var bounds []int
	printable := false
	for r := rune(0); r <= unicode.MaxRune+1; r++ {
		if p := r <= unicode.MaxRune && strconv.IsPrint(r); p != printable {
			bounds, printable = append(bounds, int(r)), p
		}
	}
	var isPrint func(lo, hi int) string
	// isPrint is the answer for r, knowing lo bounds are at or below it and
	// no more than hi.
	isPrint = func(lo, hi int) string {
		if lo == hi {
			return strconv.FormatBool(lo%2 == 1)
		}
		mid := (lo + hi + 1) / 2
		return fmt.Sprintf("(ite (< r %d) %s %s)", bounds[mid-1], isPrint(lo, mid-1), isPrint(mid, hi))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "(define-fun go_isprint ((r Int)) Bool %s)\n", isPrint(0, len(bounds)))
	// The byte at i, and -1 past the end, which no range takes.
	b.WriteString("(define-fun go_byte ((s String) (i Int)) Int (str.to_code (str.at s i)))\n")
	b.WriteString("(define-fun go_cont ((c Int)) Bool (and (>= c 128) (<= c 191)))\n")
	// The width of the rune at i, and 0 where the bytes there are not one.
	b.WriteString(`(define-fun go_width ((s String) (i Int)) Int
 (let ((a (go_byte s i)) (b (go_byte s (+ i 1))) (c (go_byte s (+ i 2))) (d (go_byte s (+ i 3))))
  (ite (< a 128) 1
  (ite (and (>= a 194) (<= a 223) (go_cont b)) 2
  (ite (and (>= a 224) (<= a 239) (go_cont b) (go_cont c) (=> (= a 224) (>= b 160)) (=> (= a 237) (<= b 159))) 3
  (ite (and (>= a 240) (<= a 244) (go_cont b) (go_cont c) (go_cont d) (=> (= a 240) (>= b 144)) (=> (= a 244) (<= b 143))) 4
  0))))))
`)
	b.WriteString(`(define-fun go_rune ((s String) (i Int) (w Int)) Int
 (let ((a (go_byte s i)) (b (- (go_byte s (+ i 1)) 128)) (c (- (go_byte s (+ i 2)) 128)) (d (- (go_byte s (+ i 3)) 128)))
  (ite (= w 2) (+ (* (- a 192) 64) b)
  (ite (= w 3) (+ (* (- a 224) 4096) (* b 64) c)
  (ite (= w 4) (+ (* (- a 240) 262144) (* b 4096) (* c 64) d)
  a)))))
`)
	b.WriteString(`(define-fun go_hex ((n Int) (k Int)) String (str.at "0123456789abcdef" (mod (div n k) 16)))` + "\n")
	lit := stringLit
	escape := fmt.Sprintf(`(ite (= w 0) (str.++ %[1]s (go_hex (go_byte s i) 16) (go_hex (go_byte s i) 1))
  (ite (or (= r 34) (= r 92)) (str.++ %[2]s (str.at s i))
  (ite (go_isprint r) (str.substr s i w)
  (ite (= r 7) %[3]s (ite (= r 8) %[4]s (ite (= r 12) %[5]s (ite (= r 10) %[6]s (ite (= r 13) %[7]s (ite (= r 9) %[8]s (ite (= r 11) %[9]s
  (ite (or (< r 32) (= r 127)) (str.++ %[1]s (go_hex r 16) (go_hex r 1))
  (ite (< r 65536) (str.++ %[10]s (go_hex r 4096) (go_hex r 256) (go_hex r 16) (go_hex r 1))
  (str.++ %[11]s (go_hex r 268435456) (go_hex r 16777216) (go_hex r 1048576) (go_hex r 65536) (go_hex r 4096) (go_hex r 256) (go_hex r 16) (go_hex r 1))))))))))))))`,
		lit(`\x`), lit(`\`), lit(`\a`), lit(`\b`), lit(`\f`), lit(`\n`), lit(`\r`), lit(`\t`), lit(`\v`), lit(`\u`), lit(`\U`))
	fmt.Fprintf(&b, "(define-fun-rec go_quote_from ((s String) (i Int)) String\n (ite (>= i (str.len s)) %s\n (let ((w (go_width s i))) (let ((r (go_rune s i w)))\n (str.++ %s (go_quote_from s (+ i (ite (= w 0) 1 w))))))))\n", lit(`"`), escape)
	fmt.Fprintf(&b, "(define-fun go_quote ((s String)) String (str.++ %s (go_quote_from s 0)))\n", lit(`"`))
	return b.String()
})

// withQuote is the head of a model's script with go_quote defined rather than
// declared. The definition is put after the logic is set, ahead of the input's
// own definitions, so that the inputs asked of one z3 share it (see
// evalTogether).
func withQuote(head string) string {
	if !strings.Contains(head, quoteDecl+"\n") {
		return head
	}
	head = strings.Replace(head, quoteDecl+"\n", "", 1)
	const logic = "(set-logic ALL)\n"
	before, after, ok := strings.Cut(head, logic)
	if !ok {
		return quoteDef() + head
	}
	return before + logic + quoteDef() + after
}

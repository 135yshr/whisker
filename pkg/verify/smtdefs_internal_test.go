package verify

import "testing"

// A definition is kept when a command names it, or a definition that is kept
// does; so are the commands, and what defines several at once.
func TestWithoutUnused(t *testing.T) {
	t.Parallel()
	const asked = "(set-logic ALL)\n" +
		"(define-fun long ((n Int)) String ; a ( or \" in a note opens nothing\n  (ite (< n 0)\n    \"(\"\"\"\n    \")\"))\n" +
		"(declare-datatypes ((L 0)) (((nil) (cons (hd Int) (tl L)))))\n" +
		"(define-fun-rec deep ((n Int)) Int (ite (<= n 0) 0 (deep (- n 1)))) ; definition\n" +
		"(define-fun top ((n Int)) Int (deep n))\n" +
		"(define-funs-rec ((f ((n Int)) Int) (g ((n Int)) Int)) ((g n) (f n)))\n" +
		"(define-fun x () Int 3)\n" +
		"(declare-const y Int)\n" +
		"(assert (= y (top x)))\n" +
		"(assert (= (long y) \"x\"))\n" +
		"(check-sat)\n"
	const unused = "(define-fun\n  apart () String\n  (str.++ \"(\"\n    \"a\"))\n" +
		"(define-fun-rec alone ((n Int)) Int (ite (<= n 0) 0 (alone (- n 1))))\n" +
		"(define-fun uses ((n Int)) Int (alone n))\n" +
		"(declare-fun nobody (Int) Int)\n"
	if got := withoutUnused(unused + asked); got != asked {
		t.Errorf("got:\n%s", got)
	}
}

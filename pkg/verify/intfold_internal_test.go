package verify

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"os/exec"
	"strings"
	"testing"
)

// randomInt is a random integer term over x, y and z.
func randomInt(r *rand.Rand, depth int) string {
	if depth == 0 || r.IntN(5) == 0 {
		switch r.IntN(5) {
		case 0:
			return "x"
		case 1:
			return "y"
		case 2:
			return "z"
		case 3:
			return fmt.Sprintf("(- %d)", r.IntN(50))
		default:
			return fmt.Sprint(r.IntN(50))
		}
	}
	a := func() string { return randomInt(r, depth-1) }
	switch r.IntN(12) {
	case 0, 1:
		return fmt.Sprintf("(+ %s %s)", a(), a())
	case 2:
		return fmt.Sprintf("(- %s %s)", a(), a())
	case 3:
		return fmt.Sprintf("(* %d %s)", r.IntN(7)-3, a())
	case 4:
		return fmt.Sprintf("(div %s %d)", a(), 1+r.IntN(9))
	case 5:
		return fmt.Sprintf("(mod %s %d)", a(), 1+r.IntN(9))
	case 6:
		return fmt.Sprintf("(ite %s %s %s)", randomBool(r, depth-1), a(), a())
	case 7:
		return fmt.Sprintf("(let ((q %s)) (+ q %s))", a(), a())
	case 8:
		return fmt.Sprintf("(sq %s %s)", a(), a())
	case 9:
		return fmt.Sprintf("(pa (ite %s (mk %s %s) pz))", randomBool(r, depth-1), a(), a())
	case 10:
		return fmt.Sprintf("(u %s)", a())
	default:
		return fmt.Sprintf("(* %s %s)", a(), a())
	}
}

// randomBool is a random proposition over x, y and z.
func randomBool(r *rand.Rand, depth int) string {
	a := func() string { return randomInt(r, depth) }
	switch r.IntN(8) {
	case 0:
		return fmt.Sprintf("(<= %s %s)", a(), a())
	case 1:
		return fmt.Sprintf("(< %s %s)", a(), a())
	case 2:
		return fmt.Sprintf("(= %s %s)", a(), a())
	case 3:
		return fmt.Sprintf("(distinct %s %s)", a(), a())
	case 4:
		return fmt.Sprintf("(not (>= %s %s))", a(), a())
	case 5:
		return fmt.Sprintf("((_ is mk) (ite (> %s 0) (mk %s 1) pz))", a(), a())
	case 6:
		return fmt.Sprintf("(= (mk %s %s) (mk %s 2))", a(), a(), a())
	default:
		return fmt.Sprintf("(or (> %s 3) (and (< %s 2) (=> (= %s 1) (> %s 0))))", a(), a(), a(), a())
	}
}

// TestTheFoldIsTheScript checks, of random scripts, that the folded
// assertions hold exactly where the script's do: z3 finds no values where
// one conjunction holds and the other does not.
func TestTheFoldIsTheScript(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const head = "(set-logic ALL)\n(declare-datatypes ((P 0)) (((mk (pa Int) (pb Int)) (pz))))\n" +
		"(declare-const x Int)\n(declare-const y Int)\n(declare-const z Int)\n(declare-fun u (Int) Int)\n" +
		"(define-fun sq ((a Int) (b Int)) Int (let ((s (+ a b))) (ite (< s 0) (- s) (mod s 7))))\n"
	r := rand.New(rand.NewPCG(2, 122))
	folds, undecided := 0, 0
	for i := range 300 {
		var asserts []string
		lo := r.IntN(40) - 20
		asserts = append(asserts, fmt.Sprintf("(and (<= %s x) (< x %d))", intLit(big.NewInt(int64(lo))), lo+r.IntN(30)+1))
		if r.IntN(2) == 0 {
			asserts = append(asserts, fmt.Sprintf("(or (= y %d) (= y %d) (= y %d))", r.IntN(20), r.IntN(20)-10, r.IntN(100)))
		} else {
			asserts = append(asserts, fmt.Sprintf("(>= (+ y 3) %d)", r.IntN(10)))
		}
		if r.IntN(2) == 0 {
			asserts = append(asserts, fmt.Sprintf("(= z (- %d))", r.IntN(5)))
		}
		for range 1 + r.IntN(3) {
			asserts = append(asserts, randomBool(r, 3))
		}
		var script strings.Builder
		script.WriteString(head)
		for _, a := range asserts {
			fmt.Fprintf(&script, "(assert %s)\n", a)
		}
		script.WriteString("(check-sat)\n")
		folded, why := foldImageWhy(script.String())
		if folded == "" {
			t.Fatalf("script %d is not folded (%s):\n%s", i, why, script.String())
		}
		var got []string
		for _, l := range strings.Split(folded, "\n") {
			if strings.HasPrefix(l, "(assert ") {
				got = append(got, strings.TrimSuffix(strings.TrimPrefix(l, "(assert "), ")"))
			}
		}
		if len(got) == 1 && got[0] == "false" || len(got) < len(asserts) {
			folds++
		}
		check := fmt.Sprintf("%s(assert (not (= (and true %s) (and true %s))))\n(check-sat)\n", head, strings.Join(asserts, " "), strings.Join(got, " "))
		cmd := exec.Command(z3, "-in", "-T:30")
		cmd.Stdin = strings.NewReader(check)
		out, err := cmd.CombinedOutput()
		if v := strings.TrimSpace(string(out)); err == nil && (v == "timeout" || v == "unknown") {
			// Products of terms: z3 does not decide each.
			undecided++
			continue
		}
		if err != nil || strings.TrimSpace(string(out)) != "unsat" {
			t.Errorf("script %d: %v %s\n%s\nfolded:\n%s", i, err, out, script.String(), folded)
		}
	}
	if undecided > 10 {
		t.Errorf("z3 decided too few: %d of 300 undecided", undecided)
	}
	if folds == 0 {
		t.Error("no script was split or folded to false: the test reads nothing")
	}
}

// A definition over several lines, as those of JSON are, is not read as its
// first line: what is folded still calls it.
func TestADefinitionOverSeveralLinesIsNotFolded(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"(let ((b (+ a 1)))", "(ite (< a 0) 0", "(+ a (* 2 a)"} {
		def := "(define-fun g ((a Int)) Int " + first + "\n  (+ a 3)))\n"
		folded, why := foldImageWhy("(declare-const x Int)\n" + def + "(assert (< (g (+ x 1 1)) 5))\n(check-sat)\n")
		if !strings.Contains(folded, def) || !strings.Contains(folded, "(g (+ ") {
			t.Errorf("%s: %s\n%s", first, why, folded)
		}
	}
}

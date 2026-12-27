package verify

import (
	"context"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// randomBV is a random term of w bits over x and y, of w bits too, and of
// z, of 2w.
func randomBV(r *rand.Rand, w, depth int) string {
	if depth == 0 || r.IntN(4) == 0 {
		switch r.IntN(4) {
		case 0:
			return "x"
		case 1:
			return "y"
		case 2:
			lo := r.IntN(w + 1)
			return fmt.Sprintf("((_ extract %d %d) z)", lo+w-1, lo)
		default:
			return fmt.Sprintf("(_ bv%d %d)", r.IntN(1<<w), w)
		}
	}
	a := func() string { return randomBV(r, w, depth-1) }
	nz := func() string { return fmt.Sprintf("(_ bv%d %d)", 1+r.IntN(1<<w-1), w) }
	switch r.IntN(14) {
	case 0:
		return fmt.Sprintf("(bvadd %s %s)", a(), a())
	case 1:
		return fmt.Sprintf("(bvsub %s %s)", a(), a())
	case 2:
		return fmt.Sprintf("(bvmul %s %s)", a(), a())
	case 3:
		return fmt.Sprintf("(bvneg %s)", a())
	case 4:
		return fmt.Sprintf("(bvsdiv %s %s)", a(), nz())
	case 5:
		return fmt.Sprintf("(bvsrem %s %s)", a(), nz())
	case 6:
		return fmt.Sprintf("(bvudiv %s %s)", a(), nz())
	case 7:
		return fmt.Sprintf("(bvurem %s %s)", a(), nz())
	case 8:
		return fmt.Sprintf("(ite (bvslt %s %s) %s %s)", a(), a(), a(), a())
	case 9:
		return fmt.Sprintf("(ite (bvule %s %s) %s %s)", a(), a(), a(), a())
	case 10:
		return fmt.Sprintf("((_ int2bv %d) (+ (bv2nat %s) %d))", w, a(), r.IntN(1000)-500)
	case 11:
		return fmt.Sprintf("(let ((q %s)) (bvadd q %s))", a(), a())
	case 12:
		return fmt.Sprintf("((_ extract %d 0) ((_ sign_extend %d) %s))", w-1, w, a())
	default:
		return fmt.Sprintf("(bvxor %s %s)", a(), a())
	}
}

// TestTheIntegerImageIsTheValueOfEachBitVector checks, of random terms at
// random values of x, y and z, that the integer twin of each is the signed
// value of its bits.
func TestTheIntegerImageIsTheValueOfEachBitVector(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	r := rand.New(rand.NewPCG(1, 122))
	signed := func(v, n int) string {
		if v >= 1<<(n-1) {
			v -= 1 << n
		}
		return intLit(big.NewInt(int64(v)))
	}
	preds := []string{"(bvsle r x)", "(bvult y r)", "(bvsaddo r y)", "(bvssubo r x)", "(bvsmulo r y)", "(bvuaddo x r)", "(bvusubo r y)", "(bvumulo r x)", "(bvsdivo r y)", "(bvnego r)", "(= r y)"}
	var predicates, differ strings.Builder
	for i, p := range preds {
		fmt.Fprintf(&predicates, "(define-fun b%d () Bool %s)\n", i, p)
		fmt.Fprintf(&differ, " (distinct b%d!i b%d)", i, i)
	}
	for _, w := range []int{4, 8} {
		for i := range 150 {
			term := randomBV(r, w, 4)
			script := fmt.Sprintf("(declare-const x (_ BitVec %d))\n(declare-const y (_ BitVec %d))\n(declare-const z (_ BitVec %d))\n(define-fun r () (_ BitVec %d) %s)\n%s",
				w, w, 2*w, w, term, predicates.String())
			image := intImageOf(script)
			if image == "" {
				t.Fatalf("no image of %s", term)
			}
			var sb strings.Builder
			sb.WriteString(image)
			// wrap! is the wrapping, which the image leaves undefined.
			for _, n := range []int{w, 2 * w} {
				if strings.Contains(image, fmt.Sprintf("(declare-fun wrap!%d ", n)) {
					fmt.Fprintf(&sb, "(assert (forall ((v Int)) (= (wrap!%d v) (- (mod (+ v %d) %d) %d))))\n", n, 1<<(n-1), 1<<n, 1<<(n-1))
				}
			}
			for range 8 {
				x, y, z := r.IntN(1<<w), r.IntN(1<<w), r.IntN(1<<(2*w))
				fmt.Fprintf(&sb, "(push 1)\n(assert (= x (_ bv%d %d)))\n(assert (= y (_ bv%d %d)))\n(assert (= z (_ bv%d %d)))\n", x, w, y, w, z, 2*w)
				fmt.Fprintf(&sb, "(assert (= x!i %s))\n(assert (= y!i %s))\n(assert (= z!i %s))\n", signed(x, w), signed(y, w), signed(z, 2*w))
				fmt.Fprintf(&sb, "(assert (or (distinct r!i %s)%s))\n(check-sat)\n(pop 1)\n", signedLeaf("r", w), differ.String())
			}
			cmd := exec.Command(z3, "-in", "-T:30")
			cmd.Stdin = strings.NewReader(sb.String())
			out, err := cmd.CombinedOutput()
			if got := strings.Fields(string(out)); err != nil || len(got) != 8 || strings.Count(string(out), "unsat") != 8 {
				t.Errorf("width %d, term %d: %s: %v %s", w, i, term, err, out)
			}
		}
	}
}

// TestTheIntegerImageKeepsWhatItCannotRead checks that a script with no bit
// vector has no image, and that the image of one keeps its declarations,
// and reads its assertions with their marks.
func TestTheIntegerImageKeepsWhatItCannotRead(t *testing.T) {
	t.Parallel()
	if got := intImageOf("(declare-const a Int)\n(assert (> a 0))\n"); got != "" {
		t.Errorf("an image of a script without bit vectors: %q", got)
	}
	script := "(declare-const a (_ BitVec 8)) ; a\n(assert (bvslt a (_ bv3 8))) ; mark\n(check-sat)\n(get-value (a))\n"
	image := intImageOf(script)
	for _, l := range []string{"(declare-const a (_ BitVec 8)) ; a", "(assert (< a!i 3)) ; mark"} {
		if !strings.Contains(image, l+"\n") {
			t.Errorf("the image has no line %q:\n%s", l, image)
		}
	}
	logic := intImageOf("; a theorem\n(set-option :encoding ascii)\n(set-logic ALL)\n(declare-const a (_ BitVec 8))\n(assert (= (bvmul a a) (_ bv1 8)))\n")
	if !strings.HasPrefix(logic, "; a theorem\n(set-option :encoding ascii)\n(set-logic ALL)\n(declare-fun wrap!8 (Int) Int)\n") {
		t.Errorf("wrap! is not declared after the logic:\n%s", logic)
	}
	if strings.Contains(image, "get-value") {
		t.Errorf("the image asks for values:\n%s", image)
	}
}

// An image that is still being made when the time is over is not waited for any
// longer, and the script it might have shown unsat is not decided.
func TestAnImageStillBeingMadeIsNotWaitedFor(t *testing.T) {
	// Not parallel: it replaces the package variable prepareImage, and asserts on time.
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	release := make(chan struct{})
	defer close(release)
	saved := prepareImage
	prepareImage = func(string) string {
		<-release
		return ""
	}
	defer func() { prepareImage = saved }()
	script := "(declare-datatypes ((GoTime 0)) (((gt (gt_sec Int)))))\n" +
		"(declare-const x Int)\n(declare-const y Int)\n(declare-const z Int)\n" +
		"(assert (and (> x 0) (> y 0) (> z 0)))\n" +
		"(assert (= (+ (* x x x) (* y y y)) (* z z z)))\n(check-sat)\n"
	start := time.Now()
	verdict, _, err := askIn(context.Background(), z3, script, Limit{Steps: 1000, Time: 3 * time.Second})
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("askIn took %s, with a time of 3s (verdict %q, %v)", took, verdict, err)
	}
	if interrupted(err) == nil {
		t.Errorf("verdict %q, %v, want it interrupted", verdict, err)
	}
}

// The image of a script about the length of a string has a part of the steps,
// that of one about times all of them, and a share is not split again.
func TestTheImageOfALengthHasAPartOfTheSteps(t *testing.T) {
	t.Parallel()
	const lengths = "(assert (= x ((_ int2bv 64) (str.len s))))"
	const times = "(declare-datatypes ((GoTime 0)) (((time))))"
	all := Limit{Steps: 3000}
	for _, tc := range []struct {
		script string
		limit  Limit
		want   uint32
	}{
		{lengths, all, 1500},
		{lengths, all.Early(5), 300},
		{lengths, all.Share(5), 600},
		{times, all, 3000},
		{times + lengths, all, 3000},
	} {
		if got := imageLimit(tc.script, tc.limit).steps(tc.script); !intImageWanted(tc.script) || got != tc.want {
			t.Errorf("%s: %d steps, want %d", tc.script, got, tc.want)
		}
	}
}

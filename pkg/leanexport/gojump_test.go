package leanexport_test

import (
	"strings"
	"testing"
)

const jumpLib = "func Down(xs []int) int {\n\ts := 0\n\tfor i := len(xs) - 1; i >= 0; i-- {\n\t\tif xs[i] == 9 {\n\t\t\tcontinue\n\t\t}\n\t\ts = s*3 + xs[i]\n\t}\n\treturn s\n}\n\n" +
	"func Distinct(xs []int) int {\n\tn := 0\nouter:\n\tfor i, x := range xs {\n\t\tfor j := 0; j < i; j++ {\n\t\t\tif xs[j] == x {\n\t\t\t\tcontinue outer\n\t\t\t}\n\t\t}\n\t\tn++\n\t}\n\treturn n\n}\n\n" +
	"func FirstPair(xs []int, t int) int {\n\tat := -1\nsearch:\n\tfor i := range xs {\n\t\tfor j := range xs {\n\t\t\tif j > i && xs[i]+xs[j] == t {\n\t\t\t\tat = i*10 + j\n\t\t\t\tbreak search\n\t\t\t}\n\t\t}\n\t}\n\treturn at\n}\n\n" +
	"func Marked(xs []int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tswitch {\n\t\tcase x < 0:\n\t\t\tif x == -1 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\tn += 10\n\t\tcase x == 0:\n\t\t\tcontinue\n\t\t}\n\t\tn++\n\t}\n\treturn n\n}\n\n" +
	"func Both(a, b int) int {\n\ts := 0\n\tswitch {\n\tcase a > 0:\n\t\tif b > 0 {\n\t\t\tif b == 2 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\ts++\n\t\t} else {\n\t\t\ts += 2\n\t\t}\n\t\ts *= 5\n\t\tfallthrough\n\tcase a < -5:\n\t\ts++\n\t}\n\treturn s\n}\n\n" +
	"func Half(xs []int) int {\n\ts := 0\n\tfor i, x := range xs {\n\t\tif x < 0 {\n\t\t\tx = -x\n\t\t}\n\t\ti *= 2\n\t\ts = s*2 + x + i\n\t}\n\treturn s\n}\n\n" +
	"func count(xs []int, v int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tif x == v {\n\t\t\tn++\n\t\t}\n\t}\n\treturn n\n}\n\n" +
	"func Most(xs []int) int {\n\tm := 0\n\tfor _, x := range xs {\n\t\tif n := count(xs, x); n > m {\n\t\t\tm = n\n\t\t}\n\t}\n\treturn m\n}\n"

// Loops that are no plain count up, breaks of a switch, fallthrough, jumps
// with a label and calls of functions with loops are written as what they are
// read as, and evaluate as Go runs them.
func TestGoJumpsEvaluateAsGoRunsThem(t *testing.T) {
	t.Parallel()
	r := exportGo(t, jumpLib,
		"fn down(xs List[Int]) Int { lib.down(xs) }\n\nfn distinct(xs List[Int]) Int { lib.distinct(xs) }\n\nfn firstPair(xs List[Int], t Int) Int { lib.firstPair(xs, t) }\n\n"+
			"fn marked(xs List[Int]) Int { lib.marked(xs) }\n\nfn both(a Int, b Int) Int { lib.both(a, b) }\n\nfn half(xs List[Int]) Int { lib.half(xs) }\n\nfn most(xs List[Int]) Int { lib.most(xs) }\n")
	if len(r.Skipped) > 0 {
		t.Errorf("skipped: %v", r.Skipped)
	}
	wants(t, r, "«continue#")
	leanEvals(t, strings.ReplaceAll(r.Source, "def lib.Down.loop1", "partial def lib.Down.loop1"),
		[2]string{"lib.Distinct [3, 1, 3, 2]", "Except.ok 3"},
		[2]string{"lib.FirstPair [1, 2, 4, 3] 6", "Except.ok 12"},
		[2]string{"lib.FirstPair [1, 2] 9", "Except.ok (-1)"},
		[2]string{"lib.Marked [-1, -3, 0, 5]", "13"},
		[2]string{"lib.Both 1 2", "0"},
		[2]string{"lib.Both 1 1", "6"},
		[2]string{"lib.Both 1 0", "11"},
		[2]string{"lib.Both (-9) 0", "1"},
		[2]string{"lib.Half [-3, 2]", "10"},
		[2]string{"lib.Most [4, 2, 4]", "2"},
		[2]string{"lib.Down [1, 9, 2]", "Except.ok 7"},
	)
}

// A call in a loop of what calls the function in turn puts the loop and the
// functions in one mutual block, of Run. One outside its loop does not.
func TestAGoFunctionThatCallsItselfInALoopIsARun(t *testing.T) {
	t.Parallel()
	in := "func F(n int) int {\n\tif n <= 0 {\n\t\treturn 1\n\t}\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\ts += G(i)\n\t}\n\treturn s\n}\n\nfunc G(n int) int { return F(n) }\n"
	run := exportGo(t, in, "fn f(n Int) Int { lib.f(n) }\n")
	wants(t, run, "mutual\n", "def lib.F.loop1 ", "def lib.G (n : Int64) : Whisker.Run Int64 := do\n", "partial_fixpoint\nend\n")
	leanEvals(t, run.Source, [2]string{"(lib.F 3).run", "some (Except.ok 4)"})
	r := exportGo(t, "func Tree(n int, xs []int) int {\n\ts := 0\n\tfor _, x := range xs {\n\t\ts += x\n\t}\n\tif n <= 0 {\n\t\treturn s\n\t}\n\treturn s + Tree(n-1, xs)\n}\n", "fn tree(n Int, xs List[Int]) Int { lib.tree(n, xs) }\n")
	wants(t, r, "def lib.Tree.loop1 ", "lib.Tree (n - 1) xs")
	leanEvals(t, strings.ReplaceAll(r.Source, "def lib.Tree (", "partial def lib.Tree ("), [2]string{"lib.Tree 2 [1, 2]", "9"})
}

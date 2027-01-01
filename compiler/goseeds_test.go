package compiler

import (
	goast "go/ast"
	"go/parser"
	gotoken "go/token"
	gotypes "go/types"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/suggest"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

func listOf(of goast.Expr, n int) *goast.CompositeLit {
	return &goast.CompositeLit{Elts: slices.Repeat([]goast.Expr{of}, n)}
}

func TestWhatOneFileMakesOfValuesAndRowsIsBounded(t *testing.T) {
	// A list of lists, each of which is the name of one of texts.
	shape := &compare.Shape{Kind: compare.ShapePlain, Plain: suggest.Type{Kind: suggest.String}}
	for range 2 {
		shape = &compare.Shape{Kind: compare.ShapeSlice, Elem: shape}
	}
	for n, made := range map[int]bool{300: true, 500: false} {
		first := &seedScope{file: "a_test.go", names: map[string][]seedGiven{}}
		scope := first.give("row", listOf(&goast.BasicLit{Kind: gotoken.STRING, Value: `"x"`}, n))
		s := &Seeds{built: map[string]int{}}
		if _, ok := s.shaped(listOf(&goast.Ident{Name: "row"}, n), scope, shape, 0); ok != made {
			t.Errorf("%d lists of %d texts made: %v", n, n, ok)
		}
		if built := s.built["a_test.go"]; built > maxBuilt || s.spent("a_test.go") == made {
			t.Errorf("%d parts made of %d lists of %d", built, n, n)
		}
	}

	s := &Seeds{rows: map[string][]seedRow{}, built: map[string]int{}, listed: map[string]int{}}
	scope := &seedScope{file: "b_test.go", names: map[string][]seedGiven{}}
	rows := slices.Repeat([]seedRow{{listOf(&goast.BasicLit{Kind: gotoken.STRING, Value: `"x"`}, 100_000).Elts, scope}}, 1000)
	for range 1000 {
		s.table("F", "b_test.go", rows)
	}
	if n := len(s.rows["F"]); n != maxRows {
		t.Errorf("%d rows", n)
	}
	// Once no more is made of a file, its fields are not gone through: there are
	// five billion here.
	s.built["b_test.go"] = maxBuilt
	start := time.Now()
	s.For(GoCall{Observed: Observed{Key: "F"}, Args: []int{0}, Params: []suggest.Type{{Kind: suggest.String}}, Shapes: []*compare.Shape{nil}}, "v1")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
}

// seedsOf are the seeds the test file source gives F, which takes values of the
// shapes, a text where one is nil.
func seedsOf(t *testing.T, source string, shapes ...*compare.Shape) (out []string) {
	t.Helper()
	f, err := parser.ParseFile(gotoken.NewFileSet(), "a_test.go", "package p\n"+source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	v := &GoVersion{types: gotypes.NewPackage("example.com/p", "p")}
	s := &Seeds{v: v, calls: map[string][]seedCall{}, rows: map[string][]seedRow{}, built: map[string]int{}, listed: map[string]int{}}
	s.file(f, "a_test.go")
	call := GoCall{Observed: Observed{Key: "F"}, Shapes: shapes}
	for i := range shapes {
		call.Args = append(call.Args, i)
		call.Params = append(call.Params, suggest.Type{Kind: suggest.String})
	}
	for _, seed := range s.For(call, "v1") {
		var args []string
		for _, a := range seed.Args {
			if a == nil {
				args = append(args, "-")
				continue
			}
			args = append(args, rttesting.EncodeValue(a))
		}
		out = append(out, strings.Join(args, " "))
	}
	return out
}

func TestANameIsReadAsWhatItWasGivenBeforeTheCall(t *testing.T) {
	got := seedsOf(t, `func TestF(t *T) {
	x := "alpha"
	y := x
	F(x, y)
	x = "beta"
	F(x, y)
	x = x + "s"
	x = G(F(x, "c"))
	F(x, "d")
}`, nil, nil)
	for _, want := range []string{`"alpha" "alpha"`, `"beta" "alpha"`, `"betas" "c"`, `- "d"`} {
		if !slices.Contains(got, want) {
			t.Errorf("no %s in %q", want, got)
		}
	}
}

func TestAnItemStandsWhereItsKeySays(t *testing.T) {
	for source, want := range map[string]string{
		"[4]int{3: 9}":       "",
		"[4]int{1, 3: 9}":    "",
		"[4]int{0: 8, 1: 9}": "[8,9]",
	} {
		for _, kind := range []compare.ShapeKind{compare.ShapeArray, compare.ShapeSlice} {
			shape := &compare.Shape{Kind: kind, Len: 4, Elem: &compare.Shape{Kind: compare.ShapePlain, Plain: suggest.Type{Kind: suggest.Int}}}
			if got := seedsOf(t, "func TestF(t *T) { F("+source+") }", shape); strings.Join(got, ";") != want {
				t.Errorf("%s: %q", source, got)
			}
		}
	}
}

func TestTheGoBlocksOfMarkdown(t *testing.T) {
	ticks := func(s string) string { return strings.ReplaceAll(s, "'", "`") }
	text := ticks("# T\n'''go\none\n'''\n''''go\ntwo\n'''\nmore\n''''\n" +
		"'''sh\nno\n'''\n'''go x''' in the text\n~~~go\nthree\n'''\n~~~\n'''go\nfour := \"'''\"\n'''\n'''go\nopen\n")
	got := goBlocks(text)
	if want := []string{"one\n", ticks("two\n'''\nmore\n"), ticks("three\n'''\n"), ticks("four := \"'''\"\n")}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

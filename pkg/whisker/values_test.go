package whisker_test

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/whisker"
)

func variantValues(t *testing.T, src string) (names []string, values []int64) {
	t.Helper()
	k := parseWsk(t, src).Stmts[0].(*ast.StructStmt)
	for _, v := range k.Variants {
		names = append(names, v.Name)
		values = append(values, v.Value.(*ast.IntLit).Value)
	}
	return names, values
}

func TestVariantsAreNumberedFromZero(t *testing.T) {
	t.Parallel()
	_, got := variantValues(t, "type L struct { A = 0\n B\n C }\n")
	if len(got) != 3 || got[0] != 0 || got[1] != 1 || got[2] != 2 {
		t.Errorf("values = %v, want 0 1 2", got)
	}
	// The first has no value of its own: it is 0.
	_, got = variantValues(t, "type L struct { A, B = 5, C }\n")
	if len(got) != 3 || got[0] != 0 || got[1] != 5 || got[2] != 6 {
		t.Errorf("values = %v, want 0 5 6", got)
	}
	_, got = variantValues(t, "type L struct { A = -1, B }\n")
	if len(got) != 2 || got[0] != -1 || got[1] != 0 {
		t.Errorf("values = %v, want -1 0", got)
	}
}

func TestVariantValuesAreChecked(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"type L struct { A = 1\n B = 1 }\n":               "stand for the same value",
		"type L struct { A, B = 0 }\n":                    "stand for the same value",
		"type L struct { A = \"a\"\n B }\n":               "has no value",
		"type L struct { A = 1\n B = \"b\" }\n":           "stand for a",
		"type L[T] struct { A = 1 }\n":                    "is generic",
		"type L struct { A = 9223372036854775807\n B }\n": "the largest Int",
		"type L struct { A = -9223372036854775809 }\n":    "overflows int",
		"type Fuzz struct { A = 1 }\n":                    "reads as a test",
		"type TestResult struct { A = 1 }\n":              "reads as a test",
		"type L struct { A = 1\n B(x Int) }\n":            "carries fields",
		"type L struct { A = 1.5 }\n":                     "an Int or a String literal",
		"type L struct { A = \"x\"\n B = \"x\" }\n":       "stand for the same value",
	} {
		_, errs := whisker.Parse(src, "p.wsk")
		if len(errs) == 0 {
			t.Errorf("%q: no error, want %q", src, want)
			continue
		}
		found := false
		for _, e := range errs {
			found = found || strings.Contains(e.Message, want)
		}
		if !found {
			t.Errorf("%q: errors %v, want one with %q", src, errs, want)
		}
	}
}

func TestVariantValuesRunOnTheInterpreter(t *testing.T) {
	t.Parallel()
	src := `type Level struct { Debug, Info, Warn = 10, Error }
print(levelCode(Error))
print(levelFrom(1))
print(levelFrom(2))
`
	if got, want := interpret(t, src), "11\nSome(Info)\nNone\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}

func TestPlainSumHasNoCodeFunctions(t *testing.T) {
	t.Parallel()
	k := parseWsk(t, "type S struct { A, B }\n").Stmts[0].(*ast.StructStmt)
	if k.HasValues() {
		t.Error("a sum with no values reports having them")
	}
}

func TestVariantValueAtTheEdgesOfInt(t *testing.T) {
	t.Parallel()
	_, got := variantValues(t, "type L struct { A = -9223372036854775808, B, C = 9223372036854775807 }\n")
	if len(got) != 3 || got[0] != math.MinInt64 || got[1] != math.MinInt64+1 || got[2] != math.MaxInt64 {
		t.Errorf("values = %v", got)
	}
}

func TestSumWithNoValueGetsNoFunctions(t *testing.T) {
	t.Parallel()
	// levelCode is not made for a list of names alone, so it is not defined.
	src := "type Level struct { Debug, Info }\nprint(levelCode(Info))\n"
	prog := parseWsk(t, src)
	if prog.Stmts[0].(*ast.StructStmt).HasValues() {
		t.Error("a list of names alone stands for values")
	}
}

func TestTypeNamedLikeATestIsFineWithoutValues(t *testing.T) {
	t.Parallel()
	parseWsk(t, "type Fuzz struct { A, B }\n")
}

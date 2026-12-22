package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A top-level binding of a constant value is a definition with no parameters,
// so the contract and the body can both use it.
func TestATopLevelConstantIsUsableInContractAndBody(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "limit := 2\n\nfn underLimit(x Int) Bool\n  ensures result == (x < limit)\n{\n  x < limit\n}\n", "underLimit")
	wantScript(t, v, "(define-fun limit_1 () (_ BitVec 64) (_ bv2 64))")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

func TestAContractAboutAConstantCanBeWrong(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "limit := 2\n\nfn underLimit(x Int) Bool\n  ensures result == (x <= limit)\n{\n  x < limit\n}\n", "underLimit")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || rep.Detail != "x = 2" {
		t.Errorf("want a counterexample at x = 2, got %+v", rep)
	}
}

func TestAConstantDefinedFromAnotherConstant(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "base := 3\nlimit := base * 2 + 1\n\nfn f(x Int) Bool\n  ensures result == (x < 7)\n{\n  x < limit\n}\n", "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

// A parameter of the same name hides the constant.
func TestAParameterHidesAConstant(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "limit := 2\n\nfn f(limit Int) Bool\n  ensures result == (limit < 5)\n{\n  limit < 5\n}\n", "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

// A constant whose computation would overflow ends the program before it
// starts, and one that calls a function is not a constant expression: neither
// is read.
func TestABindingThatIsNotAConstantExpressionIsNotRead(t *testing.T) {
	t.Parallel()
	for name, top := range map[string]string{
		"overflow": "limit := 9223372036854775807 + 1\n",
		"division": "limit := 1 / 0\n",
		"unsigned": "limit := 18446744073709551615u + 1u\n",
		"call":     "fn two() Int {\n  2\n}\nlimit := two()\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := translate(t, top+"\nfn f(x Int) Bool {\n  limit == limit\n}\n", "f")
			if err == nil || !strings.Contains(err.Error(), "the name limit") {
				t.Errorf("want the name limit refused, got %v", err)
			}
		})
	}
}

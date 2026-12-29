package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// madeGo holds Go functions that make errors.
const madeGo = `import (
	"errors"
	"fmt"
)

var ErrNeg = errors.New("negative")

func Positive(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("negative")
	}
	if n == 0 {
		return 0, fmt.Errorf("zero")
	}
	return n, nil
}

func IsNeg(n int) bool {
	_, err := Positive(n)
	return err == ErrNeg
}

func Named(s string) (int, error) {
	if len(s) == 0 {
		return 0, ErrNeg
	}
	return len(s), errors.New("name " + s)
}

func Last(xs []int) error {
	var err error
	for _, x := range xs {
		if x%3 == 0 {
			err = errors.New("third")
		}
	}
	if err != nil && err != ErrNeg {
		return err
	}
	return nil
}
`

// sameModel compares each function named with its model on generated inputs.
func sameModel(t *testing.T, goSrc string, names ...string) {
	t.Helper()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + goSrc}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// contractCase is a call of Go with a contract that holds of it and one that
// does not.
type contractCase struct{ params, call, typ, requires, holds, broken string }

// provesAndBreaks proves the one, and wants a counterexample to the other.
func provesAndBreaks(t *testing.T, goSrc string, cases map[string]contractCase) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			if c.holds != "" {
				wantProved(t, goRun(t, goSrc, strings.Replace(src, "%", c.holds, 1), "f"))
			}
			if r := goRun(t, goSrc, strings.Replace(src, "%", c.broken, 1), "f"); r.Status != verify.Counterexample {
				t.Errorf("%s: %+v, want a counterexample", c.broken, r)
			}
		})
	}
}

func TestTheModelOfMadeErrorsAgreesWithGo(t *testing.T) {
	t.Parallel()
	sameModel(t, madeGo, "lib.Positive", "lib.IsNeg", "lib.Named", "lib.Last")
}

func TestAMadeErrorIsProvedOf(t *testing.T) {
	t.Parallel()
	provesAndBreaks(t, madeGo, map[string]contractCase{
		"its message": {"n Int", "lib.positive(n)", "Result[Int, String]", "n < 0",
			`result == Err("negative")`, `result == Err("zero")`},
		"another":              {"", "lib.positive(0)", "Result[Int, String]", "true", `result == Err("zero")`, `result == Ok(0)`},
		"equal to no sentinel": {"n Int", "lib.isNeg(n)", "Bool", "true", "!result", "result"},
		"of a value":           {"", `lib.named("x")`, "Result[Int, String]", "true", `result == Err("name x")`, `result == Err("name ")`},
	})
}

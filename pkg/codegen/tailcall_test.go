package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
)

func TestSelfTailCallBecomesALoop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, src, signature string
	}{
		{
			name: "native",
			src: `fn count(n Int, acc Int) Int {
  if n == 0 { acc } else { count(n - 1, acc + 1) }
}`,
			signature: "func count(__tail_n int64, __tail_acc int64) int64 {",
		},
		{
			name: "boxed",
			src: `fn drain(xs List, n Int) Int {
  if n == 0 { len(xs) } else { drain(xs, n - 1) }
}`,
			signature: "func drain(__tail_xs rt.Value, __tail_n rt.Value) rt.Value {",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code := generateTyped(t, tt.src)
			for _, want := range []string{tt.signature, "__tail:", "continue __tail"} {
				if !strings.Contains(code, want) {
					t.Errorf("expected %q in:\n%s", want, code)
				}
			}
			// The body binds the Whisker names afresh on each turn.
			if !strings.Contains(code, "n := __tail_n") {
				t.Errorf("expected the parameter to be rebound each turn:\n%s", code)
			}
		})
	}
}

func TestNonTailRecursionIsLeftAlone(t *testing.T) {
	t.Parallel()
	code := generateTyped(t, `fn fact(n Int) Int {
  if n <= 1 { 1 } else { n * fact(n - 1) }
}`)
	if strings.Contains(code, "__tail") {
		t.Errorf("fact is not tail recursive:\n%s", code)
	}
	if !strings.Contains(code, "func fact(n int64) int64 {") {
		t.Errorf("expected fact's own parameter names:\n%s", code)
	}
}

func TestTypedBodyThatCanRunOffItsEndStaysAnError(t *testing.T) {
	t.Parallel()
	// Without the loop Go refuses a typed body that can run off its end; the
	// loop is left there so that refusal stands instead of a loop that never
	// ends. (The checker rejects this program, but codegen must not depend on
	// that to stay finite, so the program is generated despite the errors.)
	prog := parseWhisker(t, `fn f(n Int) Int {
  if n > 0 {
    f(n - 1)
  } else {
    done := 0
  }
}`)
	ti, _ := checker.New().Check(prog)
	g := codegen.New()
	g.SetTypeInfo(ti)
	code, err := g.Generate(prog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code, "break __tail") {
		t.Errorf("expected the loop to be left at the end of the body:\n%s", code)
	}
}

func TestZeroArgumentTailCallOnlyContinues(t *testing.T) {
	t.Parallel()
	code := generateTyped(t, `fn seven() Int {
  if true { 7 } else { seven() }
}`)
	if strings.Contains(code, " = \ncontinue") || strings.Contains(code, "\t = ") {
		t.Errorf("a tail call with no arguments assigns nothing:\n%s", code)
	}
	if !strings.Contains(code, "continue __tail") {
		t.Errorf("expected the loop to continue:\n%s", code)
	}
}

package leanexport_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// lines lists what was skipped as the CLI prints it, in order.
func lines(r *leanexport.Result) []string {
	var out []string
	for _, s := range r.Skipped {
		out = append(out, fmt.Sprintf("%s (%s)", s.Func, s.Reason))
	}
	return out
}

func TestAFunctionThatIsNotPureIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, `fn abs(x Int) Int
  ensures result >= 0
{
  if x < 0 { 0 - x } else { x }
}
effect fn impure(x Int) Int {
  print(x)
  x
}
`, leanexport.Options{})
	if !slices.Equal(r.Exported, []string{"abs"}) {
		t.Errorf("a pure function is still exported: %v", r.Exported)
	}
	if got, want := lines(r), []string{"impure (has side effects)"}; !slices.Equal(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
}

func TestSkippedComeInTheOrderOfTheFile(t *testing.T) {
	t.Parallel()
	r := export(t, `effect fn first(x Int) Int { x }
fn loopy(n Int) Int {
  t := toString(n)
  n
}
fn ok(x Int) Int { x }
effect fn last(x Int) Int { x }
`, leanexport.Options{})
	got := lines(r)
	if len(got) != 3 || got[0] != "first (has side effects)" || !strings.HasPrefix(got[1], "loopy (") ||
		got[2] != "last (has side effects)" {
		t.Errorf("skipped %q", got)
	}
	if !slices.Equal(r.Exported, []string{"ok"}) {
		t.Errorf("exported %v", r.Exported)
	}
}

func TestWhiskerSaysTheSameWords(t *testing.T) {
	t.Parallel()
	r := export(t, `effect fn impure(x Int) Int {
  print(x)
  x
}
fn id(x Int) Int { x }
`, leanexport.Options{})
	want := []string{"impure (has side effects)"}
	if got := lines(r); !slices.Equal(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
	if !slices.Equal(r.Exported, []string{"id"}) {
		t.Errorf("exported %v", r.Exported)
	}
}

// A call of a builtin that is not written is named as the program writes it,
// and a call of a binding that took a builtin's name over is named by the
// binding: `flatMap` and `map`.
func TestAnUnsupportedCallIsNamedAsWritten(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a builtin": "fn f(xs List[Int]) Int {\n  len(flatMap(xs, fn(x) { [x] }))\n}\n",
		"a binding": "map := fn(x) { 1 }\nfn f(x Int) Int {\n  map(x)\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := export(t, src, leanexport.Options{})
			got := strings.Join(lines(r), "\n")
			if !strings.Contains(got, "it calls ") || strings.Contains(got, "lick") {
				t.Errorf("skipped %q: want the call named as written, never the name it is shown under", got)
			}
		})
	}
}

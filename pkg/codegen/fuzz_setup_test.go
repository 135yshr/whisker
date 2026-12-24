package codegen_test

import (
	"strings"
	"testing"
)

// A fuzz target's program has the declarations and helpers the program that
// `whisker run` builds has (#301).
func TestAFuzzProgramHasWhatTheNormalProgramHas(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		input string
		want  []string
		not   []string
	}{
		"the built-in constructors": {
			input: `fn half(n Int) Result[Int, String] {
  if n < 0 { Err("negative") } else { Ok(n / 2) }
}

fn some(n Int) Option[Int] {
  if n < 0 { None } else { Some(n) }
}

fn fuzzHalf(n Int) {
  a := half(n)
  b := some(n)
}
`,
			not: []string{"rt_kw___"},
		},
		"the check of a struct with a clause": {
			input: `type Even struct { n Int }
  requires n % 2 == 0

fn fuzzEven(n Int) {
  e := Even(n * 2)
}
`,
			want: []string{"func __check_Even("},
		},
		"the call site of a function with a precondition": {
			input: `fn pos(n Int) Int
  requires n > 0
{
  n
}

fn fuzzPos(n Int) {
  if n > 0 { print(pos(n)) }
}
`,
			want: []string{"rt.Site["},
		},
		"the bindings of the top level": {
			input: `limit := 10

fn capped(n Int) Int {
  if n > limit { limit } else { n }
}

fn fuzzCapped(n Int) {
  assert(capped(n) <= limit)
}
`,
			want: []string{`var limit rt.Value`, "func init() {", "rt.RunMain("},
		},
		"a parameter named like a Go keyword": {
			input: `fn fuzzA(func Int) {
  assert(func == func)
}
`,
			want: []string{"func fuzzA(rt_kw_func rt.Value)"},
		},
		"a binding named like the package of the test file": {
			input: `testing := 1

fn fuzzA(n Int) {
  assert(n == n || testing == 1)
}
`,
			want: []string{"var rt_kw_testing rt.Value"},
		},
		"the other statements of the top level are not run": {
			input: `print("started")

fn fuzzA(n Int) {
  assert(n == n)
}
`,
			not: []string{"started", "func init()"},
		},
		"a binding no target reaches is not made": {
			input: `reached := 1
through := reached + 1
unread := 41 + 1

fn read() Int { through }

fn other() Int { unread }

fn fuzzA(n Int) {
  assert(n == n || read() == 2)
}
`,
			want: []string{"var unread rt.Value", "reached = ", "through = "},
			not:  []string{"unread = "},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			helpers, _ := generateFuzz(t, tt.input)
			for _, want := range tt.want {
				if !strings.Contains(helpers, want) {
					t.Errorf("expected %q in:\n%s", want, helpers)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(helpers, not) {
					t.Errorf("expected no %q in:\n%s", not, helpers)
				}
			}
		})
	}
}

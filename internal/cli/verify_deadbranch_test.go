package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const deadElseIf = `fn deadBranch(x Int) Int
  ensures result >= 0
{ if x > 10 { 1 } else if x > 20 { 2 } else { 3 } }
`

func TestVerifyReportsBranchesNoInputReaches(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, tc := range map[string]struct {
		src string
		// want are the reports of dead branches, after the path.
		want []string
	}{
		"an else if after a wider condition": {
			src:  deadElseIf,
			want: []string{":3: else if x > 20 (no input reaches it)"},
		},
		"only a refused input reaches it": {
			src:  "fn f(x Int) Int\n  requires x < 5\n  ensures result >= 0\n{\n  if x > 10 { 1 } else { 2 }\n}\n",
			want: []string{":5: if x > 10 (no input reaches it)"},
		},
		"an else": {
			src:  "fn f(x Int) Int\n  requires x < 5\n  ensures result >= 0\n{\n  if x < 10 { 1 } else { 2 }\n}\n",
			want: []string{":5: else after if x < 10 (no input reaches it)"},
		},
		"only the outermost dead branch": {
			src:  "fn f(x Int) Int\n  requires x < 5\n  ensures result >= 0\n{\n  if x > 10 { if x > 0 { 1 } else { 2 } } else { 3 }\n}\n",
			want: []string{":5: if x > 10 (no input reaches it)"},
		},
		"every branch live": {
			src: "fn f(x Int) Int\n  ensures result >= 0\n{ if x > 20 { 1 } else if x > 10 { 2 } else { 3 } }\n",
		},
		"a match guard that cannot hold": {
			src: "fn f(o Option[Int]) Int\n  ensures result >= 0\n{\n  match o {\n" +
				"    Some(n) if n > 10 => 1,\n    Some(n) if n > 20 => 2,\n    _ => 3\n  }\n}\n",
			want: []string{":6: match guard n > 20 (no input reaches it)"},
		},
		"a function with a counterexample": {
			src:  "fn f(x Int) Int\n  ensures result > 5\n{ if x > 10 { 1 } else if x > 20 { 2 } else { 3 } }\n",
			want: []string{":3: else if x > 20 (no input reaches it)"},
		},
		"an if that gives a value": {
			src:  "fn f(x Int) Int\n  requires x < 5\n  ensures result >= 0\n{\n  y := if x > 10 { 1 } else { 2 }\n  y\n}\n",
			want: []string{":5: if x > 10 (no input reaches it)"},
		},
		"a branch of a property": {
			src:  "fn propF(x Int) {\n  if x > 10 {\n    assert(x > 10)\n  } else if x > 20 {\n    assert(x > 0)\n  }\n}\n",
			want: []string{":4: else if x > 20 (no input reaches it)"},
		},
		// What a function that is not proved promises is not taken to
		// say which branches are reached.
		"after a callee that breaks its contract": {
			src: "fn zero(x Int) Int\n  ensures result == 0\n{ x }\n" +
				"fn f(x Int) Int\n  ensures result >= 0\n{ if zero(x) == 1 { 1 } else { 2 } }\n",
		},
		"requires that contradict each other": {
			src: "fn f(x Int) Int\n  requires x > 10\n  requires x < 5\n  ensures result >= 0\n{ if x > 0 { 1 } else { 2 } }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, tc.src, "-no-try", "-timeout", "2s")
			var got []string
			for line := range strings.SplitSeq(out, "\n") {
				if rest, ok := strings.CutPrefix(line, "unreachable: "); ok {
					_, after, _ := strings.Cut(rest, dialect.Whisker.Ext)
					got = append(got, after)
				}
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got %q, want %q:\n%s", got, tc.want, out)
			}
		})
	}
}

func TestVerifyFailsADeadBranchOnlyUnderStrict(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const line = "f.wsk:3: else if x > 20 (no input reaches it)\n"
	out, code := verifyFile(t, dialect.Whisker, deadElseIf)
	if code != 0 || !strings.Contains(out, "proved: deadBranch\nunreachable: ") || !strings.Contains(out, line) {
		t.Errorf("code %d:\n%s", code, out)
	}
	out, code = verifyFile(t, dialect.Whisker, deadElseIf, "-strict")
	if code != 1 || !strings.Contains(out, "proved: deadBranch\n") || !strings.Contains(out, line) ||
		!strings.Contains(out, "error: -strict refuses the branches no input reaches\n") {
		t.Errorf("-strict: code %d:\n%s", code, out)
	}
}

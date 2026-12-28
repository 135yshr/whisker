package cli

import (
	"strings"
	"testing"
)

// A clause that is not written out in full where it is named (a match, a
// lambda, an if) is still compared as a whole: a rewritten one is reported.
func TestGuardSeesARewrittenClauseItCannotSpell(t *testing.T) {
	t.Parallel()
	option := func(clause, body string) string {
		return "fn f(n Int) Option[Int]\n  ensures " + clause + "\n{ " + body + " }\n"
	}
	list := func(clause string) string {
		return "fn f(xs List[Int]) List[Int]\n  ensures " + clause + "\n{ xs }\n"
	}
	cases := []struct{ name, old, new string }{
		{
			"match",
			option("match result { Some(b) => b >= 1, None => true }", "Some(200)"),
			option("match result { Some(b) => true, None => true }", "Some(-5)"),
		},
		{
			"lambda",
			list("len(filter(result, fn(x) { x > 0 })) == len(result)"),
			list("len(filter(result, fn(x) { true })) == len(result)"),
		},
		{
			"if",
			list("if length(result) > 0 { result == xs } else { false }"),
			list("if length(result) > 0 { true } else { true }"),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := guardRepo(t, map[string]string{"main.wsk": c.old})
			writeGuardFile(t, dir, "main.wsk", c.new)
			out, errs, code := guardIn(t, dir, "-since", "HEAD")
			if code != 1 || !strings.Contains(out, "f: ensures removed or changed") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			writeGuardFile(t, dir, "main.wsk", "// moved\n"+c.old)
			if out, errs, code := guardIn(t, dir, "-since", "HEAD"); code != 0 {
				t.Errorf("the same clause moved: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

package verify

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// countingZ3 is a z3 that writes each time it is started to a file, and then
// what the case of its script says.
func countingZ3(t *testing.T) (z3 string, started func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver of this test is a shell script")
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	z3 = filepath.Join(dir, "z3")
	script := `#!/bin/sh
echo x >> '` + count + `'
case "$(cat)" in
*decided*) printf 'unsat\n(:rlimit 7)\n' ;;
*all-steps*) printf 'unknown\n(:rlimit 99)\n' ;;
*over*) printf 'timeout\n' ;;
*cut*) printf 'sat\n((x' ;;
esac
`
	if err := os.WriteFile(z3, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return z3, func() int {
		b, err := os.ReadFile(count)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "x")
	}
}

func TestAQuestionAskedAgainIsAnsweredAlike(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		script string
		limit  Limit
		want   int
	}{
		{"decided", Limit{Steps: 50}.Remembering(), 1},
		{"all-steps", Limit{Steps: 50}.Remembering(), 1},
		{"decided", Limit{Steps: 50}, 2},
		// What it wrote then is not an answer, or not all of one.
		{"over", Limit{Steps: 50}.Remembering(), 2},
		{"cut", Limit{Steps: 50}.Remembering(), 2},
	} {
		z3, started := countingZ3(t)
		first, _, err1 := askOnce(context.Background(), z3, c.script, c.limit)
		each, undecided := c.limit.apart()
		second, _, err2 := askOnce(context.Background(), z3, c.script, each)
		undecided()
		if first != second || (err1 == nil) != (err2 == nil) {
			t.Errorf("%s: %q, %v and then %q, %v", c.script, first, err1, second, err2)
		}
		if n := started(); n != c.want {
			t.Errorf("%s: z3 was started %d times, want %d", c.script, n, c.want)
		}
		// That it ran out of its steps is noted each time.
		if ran := each.short.Load(); ran != (c.script == "all-steps") {
			t.Errorf("%s: ran out of steps: %v", c.script, ran)
		}
	}
}

func TestAnAnswerIsOfItsSteps(t *testing.T) {
	t.Parallel()
	z3, started := countingZ3(t)
	limit := Limit{Steps: 50}.Remembering()
	for _, l := range []Limit{limit, limit.Share(2), limit.Early(5)} {
		if _, _, err := askOnce(context.Background(), z3, "decided", l); err != nil {
			t.Fatal(err)
		}
	}
	if n := started(); n != 3 {
		t.Errorf("z3 was started %d times, want 3", n)
	}
}

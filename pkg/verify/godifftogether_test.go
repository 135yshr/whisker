package verify_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

const togetherGo = `package lib

import (
	"encoding/json"
	"strings"
)

type Order struct {
	ID     string ` + "`json:\"id\"`" + `
	Amount int    ` + "`json:\"amount\"`" + `
	Items  []int  ` + "`json:\"items\"`" + `
}

func Encode(id string, amount int, items []int) (string, error) {
	b, err := json.Marshal(Order{ID: id, Amount: amount, Items: items})
	return string(b), err
}

func Decode(s string) (int, error) {
	var o Order
	err := json.Unmarshal([]byte(s), &o)
	return o.Amount, err
}

func Half(n int) (int, bool) {
	if n%2 != 0 {
		return 0, false
	}
	return 100 / n, true
}

func Trim(s string, n int) string { return strings.TrimSpace(s) + strings.Repeat("x", n&3) }

func First(s string) byte { return s[0] }

func Spaces(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			n++
		}
	}
	return n
}

func Down(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + Down(n-1)
}
`

// A model is evaluated the same at many inputs put to one z3 as at each in one
// of its own, and it is one z3 for many where nothing is asserted.
func TestAModelIsEvaluatedTheSameTogetherAndApart(t *testing.T) {
	t.Parallel()
	const count = 60
	names := []string{"Encode", "Decode", "Half", "Trim", "First", "Spaces", "Down"}
	qualified := make([]string, len(names))
	for i, n := range names {
		qualified[i] = "lib." + n
	}
	z3, funcs, _ := goDiffModule(t, map[string]string{"lib/lib.go": togetherGo}, qualified...)
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := funcs[0]
			for _, g := range funcs {
				if g.Name == name {
					f = g
				}
			}
			together, apart, err := verify.EvalTogetherAndApart(f, z3, uint64(i), count)
			if err != nil {
				t.Fatal(err)
			}
			for k := range apart {
				if !reflect.DeepEqual(together[k], apart[k]) {
					t.Errorf("input %d: %s together, %s apart", k, together[k], apart[k])
				}
			}
		})
	}
}

// countingSolver is z3 that writes a line in the file it answers each time it is
// started.
func countingSolver(t *testing.T, z3 string) (counting, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver that counts is a shell script")
	}
	dir := t.TempDir()
	counting, log = filepath.Join(dir, "z3"), filepath.Join(dir, "starts")
	if err := os.WriteFile(counting, fmt.Appendf(nil, "#!/bin/sh\necho start >>'%s'\nexec '%s' \"$@\"\n", log, z3), 0o755); err != nil {
		t.Fatal(err)
	}
	return counting, log
}

func TestOneSolverEvaluatesManyInputs(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": togetherGo}, "lib.Encode")
	counting, log := countingSolver(t, z3)
	if m, err := verify.DiffGo(funcs[0], run, counting, 1, 100); m != nil || err != nil {
		t.Fatalf("got %v, %v", m, err)
	}
	starts, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(starts), "start"); n != 4 {
		t.Errorf("z3 was started %d times for 100 inputs, want 4", n)
	}
}

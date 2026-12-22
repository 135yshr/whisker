package verify_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// newGo uses new with a value.
const newGo = `type Item struct {
	N int
}

func Init(n int) int {
	p := new(n * 2)
	q := new(Item{N: n + 1})
	return *p + *new(3) + q.N
}
`

// new(v), of Go 1.26 on, points at a new variable that holds v.
func TestNewOfAValueHoldsIt(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, newGo, "fn f(n Int) Int\n  requires n > -1000 && n < 1000\n  ensures result == 3 * n + 4\n{\n  lib.init(n)\n}\n", "f"))
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + newGo}, "lib.Init")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// A map literal is put together one key after another; the map so far is
// named at each, so the script grows with the keys, not twice over at each.
func TestALongMapLiteralStaysSmall(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("func Code(s string) int {\n\treturn map[string]int{")
	for i := range 24 {
		fmt.Fprintf(&b, "%q: %d, ", string(rune('a'+i)), i+1)
	}
	b.WriteString("}[s]\n}\n")
	start := time.Now()
	wantProved(t, goRun(t, b.String(), "fn f() Int\n  ensures result == 24\n{\n  lib.code(\"x\")\n}\n", "f"))
	if d := time.Since(start); d > 2*time.Minute {
		t.Errorf("took %v", d)
	}
}

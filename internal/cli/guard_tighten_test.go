package cli

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/dialect"
)

// guardProved runs guardCompareWith with z3 as the prover, in dialect dl.
func guardProved(t *testing.T, dl *dialect.Dialect, oldSrc, newSrc string) (lines, notes []string) {
	t.Helper()
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("z3 is not installed")
	}
	oldProg, newProg := parseGuard(t, dl, oldSrc), parseGuard(t, dl, newSrc)
	prev := d
	d = dl
	defer func() { d = prev }()
	prove := solverProver(oldProg, newProg)
	if prove == nil {
		t.Fatalf("the programs do not check:\n%s\n%s", oldSrc, newSrc)
	}
	return guardCompareWith(dl, "a"+dl.Ext, oldProg, newProg, prove)
}

func TestGuardTightening(t *testing.T) {
	clamp := func(contract string) string {
		return "fn clamp(x Int) Int\n" + contract + "{\n  if x < 0 { 0 } else { x }\n}\n"
	}
	cases := []struct {
		name     string
		old, new string
		failure  bool // reported as a line
		note     bool // reported as information
	}{
		{"ensures tightened", clamp("  ensures result >= 0\n"), clamp("  ensures result >= 0 && result >= x\n"), false, true},
		{"ensures loosened", clamp("  ensures result >= 0 && result >= x\n"), clamp("  ensures result >= 0\n"), true, false},
		{"ensures changed to an unrelated one", clamp("  ensures result >= 0\n"), clamp("  ensures result <= 100\n"), true, false},
		{"requires weakened", clamp("  requires x > 10\n"), clamp("  requires x > 5\n"), false, true},
		{"requires strengthened", clamp("  requires x > 5\n"), clamp("  requires x > 10\n"), true, false},
		{"requires dropped", clamp("  requires x > 5\n"), clamp(""), false, true},
		{"ensures dropped", clamp("  ensures result >= 0\n"), clamp(""), true, false},
		{"requires weakened but ensures loosened", clamp("  requires x > 5\n  ensures result >= 5 && result >= x\n"), clamp("  requires x > 0\n  ensures result >= 5\n"), true, false},
		{"ensures stronger only under the old requires", clamp("  requires x > 5\n  ensures result > 5\n"), clamp("  requires x > 5\n  ensures result >= 6\n"), false, true},
		{"parameters changed", "fn two(x Int, y Int) Int\n  ensures result >= 0\n{\n  0\n}\n", "fn two(y Int, x Int) Int\n  ensures result >= 0 && result >= x\n{\n  0\n}\n", true, false},
		{"clause that does not translate", clamp("  ensures result >= 0\n"), clamp("  ensures result >= 0 && result + 1 > x\n"), true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lines, notes := guardProved(t, dialect.Whisker, c.old, c.new)
			if (len(lines) > 0) != c.failure {
				t.Errorf("lines = %q, want failure %v", lines, c.failure)
			}
			if (len(notes) > 0) != c.note {
				t.Errorf("notes = %q, want note %v", notes, c.note)
			}
			if c.note && !strings.Contains(notes[0], "a.wsk: clamp: contract tightened") {
				t.Errorf("note = %q", notes[0])
			}
		})
	}
}

func TestGuardTighteningMeow(t *testing.T) {
	src := func(contract string) string {
		return "meow clamp(x int) int\n" + contract + "{\n  x\n}\n"
	}
	lines, notes := guardProved(t, dialect.Meow, src("  vow prey >= 0\n"), src("  vow prey >= 0 && prey >= x\n"))
	if len(lines) != 0 || len(notes) != 1 {
		t.Errorf("lines = %q, notes = %q", lines, notes)
	}
}

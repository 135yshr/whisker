package compiler_test

import (
	"strings"
	"testing"
)

// A broken requires is reported at the call that broke it where both backends
// can know the call, and at the statement it is in where they cannot (#240).
// The two backends must say the same thing in every shape of call, so each
// shape here is run both ways and held to the same report.

const (
	posClamp = "fn clamp(x Int, lo Int, hi Int) Int\n  requires lo <= hi\n{\n  x\n}\n"
	posZero  = "fn zero() Int\n  requires 1 > 2\n{\n  1\n}\n"
	posOne   = "fn pos(x Int) Int\n  requires x > 0\n{\n  x\n}\n"
)

func TestACallsPositionIsTheSameInBothBackends(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		pos  string
	}{
		{"direct call", posClamp + "print(\"x\", clamp(1, 5, 2))\n", "6:12"},
		{"zero arguments", posZero + "print(\"x\", zero())\n", "6:12"},
		{"pipe into a call", posClamp + "print(1 |> clamp(5, 2))\n", "6:12"},
		{"pipe into a name", posOne + "print(1 + (0 - 1 |> pos))\n", "6:21"},
		{"partial application", posClamp + "print(\"x\", map([2], clamp(1, 5)))\n", "6:1"},
		{"a function value", posClamp + "g := clamp\nprint(\"x\", g(1, 5, 2))\n", "7:1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bin := runBinary(t, tt.src)
			interp := runInterp(t, tt.src)
			want := progFile + ":" + tt.pos + ":"
			for name, got := range map[string]defectOutcome{"compiled": bin, "interpreted": interp} {
				if got.status != 3 || !strings.HasPrefix(got.stderr, want) {
					t.Errorf("%s: status %d, stderr %q, want it to start with %q", name, got.status, got.stderr, want)
				}
			}
			if bin.stderr != interp.stderr {
				t.Errorf("the backends differ:\ncompiled:    %s\ninterpreted: %s", bin.stderr, interp.stderr)
			}
		})
	}
}

// A violation that assertViolates took does not leave the program pointing
// inside the function that broke its contract: a failure after it is reported
// where it happened.
func TestAFailureAfterARecoveredViolationIsReportedWhereItHappened(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		src  string
		want string
	}{
		{"fn abs(x Int) Int\n  ensures result >= 0\n{\n  y := x\n  y\n}\nassertEq(assertViolates(fn() { abs(-3) }).kind, \"requires\")\n", "prog.wsk:7:1:"},
		{posClamp + "assertEq(assertViolates(fn() { clamp(1, 5, 2) }).kind, \"ensures\")\n", "prog.wsk:6:1:"},
	} {
		bin := runBinary(t, tt.src)
		interp := runInterp(t, tt.src)
		for name, got := range map[string]defectOutcome{"compiled": bin, "interpreted": interp} {
			if got.status != 1 || !strings.HasPrefix(got.stderr, tt.want) {
				t.Errorf("%s: status %d, stderr %q, want it to start with %q", name, got.status, got.stderr, tt.want)
			}
		}
	}
}

package leanexport_test

import "testing"

// A Go variable, field or function named as a word Lean reserves is written in
// «guillemets»; stop, which Lean reads as a name, is left as it is.
func TestAGoNameLeanReservesIsEscaped(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type T struct{ meta int }\n\nfunc mut(try int) int { return try + 1 }\n\nfunc Keep(n int) int {\n\tmeta := T{meta: n}\n\tstop := mut(meta.meta)\n\treturn stop\n}\n",
		"fn keep(meta Int) Int\n  ensures true\n{ lib.keep(meta) }\n")
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v", r.Skipped)
	}
	wants(t, r, "«meta» : Int64", "let stop : Int64", "def lib.«mut» («try» : Int64)", "(«meta» : Int)")
	leanTakesWhole(t, r.Source)
}

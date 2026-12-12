package verify

import "testing"

// A loop's quantifiers are instantiated at every index its type holds, and at
// none past it: the bound does not overflow for a 64-bit index.
func TestALoopIsInstantiatedAtEveryIndexItsTypeHolds(t *testing.T) {
	l := goLoop{found: "f", first: "x", at: "j", stop: "s", lo: "lo", hi: "hi"}
	for _, c := range []struct {
		bits   int
		signed bool
		k      int
		want   bool
	}{
		{64, true, 0, true},
		{64, true, 1 << 40, true},
		{64, false, 1, true},
		{32, true, 1<<31 - 1, true},
		{32, true, 1 << 31, false},
		{8, true, 127, true},
		{8, true, 128, false},
		{8, false, 255, true},
		{8, false, 256, false},
	} {
		l.sort = sort{bits: c.bits, signed: c.signed}
		if got := l.instance(c.k) != ""; got != c.want {
			t.Errorf("%d bits, signed %v, index %d: instantiated %v, want %v", c.bits, c.signed, c.k, got, c.want)
		}
	}
}

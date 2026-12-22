package verify

import (
	"strings"
	"testing"
)

// A loop said at every index of the input says where it is within them: it
// starts at 0 whatever the type of its index, and ends by the index past the
// last said when the type holds it. A narrow signed index that cannot hold the
// one past still starts at 0, so that a negative start is not left out.
func TestALoopSaidAtEveryIndexIsWithinThem(t *testing.T) {
	t.Parallel()
	l := goLoop{found: "f", first: "x", at: "j", stop: "s", lo: "lo", hi: "hi", pc: "p", strs: true}
	l.sort = sort{bits: 64, signed: true}
	got := l.instances(2)
	for _, want := range []string{
		"(assert (=> p (and (bvsle (_ bv0 64) lo) (bvsle hi (_ bv3 64)))))",
		"(assert (=> f (and (bvsle lo x) (bvslt x hi) (or (and (= x (_ bv0 64)) (s (_ bv0 64))) (and (= x (_ bv1 64)) (s (_ bv1 64))) (and (= x (_ bv2 64)) (s (_ bv2 64)))))))",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("instances(2) lacks %s:\n%s", want, got)
		}
	}
	l.sort = sort{bits: 8, signed: true}
	got = l.instances(200)
	if !strings.Contains(got, "(assert (=> p (and (bvsle (_ bv0 8) lo))))") || strings.Contains(got, "bvsle hi") {
		t.Errorf("a signed 8-bit loop said to 200 is not started at 0 alone:\n%s", got)
	}
}

// A loop's quantifiers are instantiated at every index its type holds, and at
// none past it: the bound does not overflow for a 64-bit index.
func TestALoopIsInstantiatedAtEveryIndexItsTypeHolds(t *testing.T) {
	t.Parallel()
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

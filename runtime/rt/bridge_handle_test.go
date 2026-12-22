package rt_test

import (
	"hash/fnv"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
)

// fnv.New64a is a pointer to a uint64 with methods. Read as a number, a write
// landed on a copy and the hash stayed that of nothing.
func TestAHashIsAHandleWhoseWritesTakeEffect(t *testing.T) {
	t.Parallel()
	h := rt.CallGo("new64a", func() any { return fnv.New64a() })
	rt.CallMember(h, "write", rt.NewList(rt.NewInt(116), rt.NewInt(97), rt.NewInt(109), rt.NewInt(97)))

	want := fnv.New64a()
	want.Write([]byte("tama"))
	got := rt.CallMember(h, "sum64")
	if u, ok := got.(*rt.UInt); !ok || u.Val != want.Sum64() {
		t.Errorf("sum64 = %v, want %d", got, want.Sum64())
	}
}

// flag.Duration answers a *time.Duration, held as the pointer. Given where a
// time.Duration is asked it is a defect that names .deref() (#328): a pointer is
// a value of its own, read only with .deref(), which reads the current value.
func TestAHeldPointerIsNotReadWhereItsPointeeIsAsked(t *testing.T) {
	t.Parallel()
	d := 90 * time.Minute
	made := rt.CallGo("duration", func() *time.Duration { return &d })
	d = 2 * time.Hour
	nanos := func(x time.Duration) int64 { return int64(x) }

	msg := defectOf(t, func() rt.Value { return rt.CallGo("nanos", nanos, made) }).String()
	if !strings.Contains(msg, ".deref()") {
		t.Errorf("got %q, want a defect naming .deref()", msg)
	}
	got := rt.CallGo("nanos", nanos, rt.CallMember(made, "deref"))
	if got.String() != "7200000000000" {
		t.Errorf("deref gave %q, want the current value of the duration", got.String())
	}
}

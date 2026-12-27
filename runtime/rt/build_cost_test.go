package rt

import (
	"runtime"
	"strconv"
	"testing"
)

// allocated is how many bytes f allocates. A test that calls it must not be
// parallel.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A recursion or a fold builds a list or a Dict one element at a time, so an
// append or a put that copies the whole of it makes building n elements cost
// n². Bytes allocated say that the same on every machine, however loaded: at
// this size copying takes gigabytes, and not copying a few megabytes.
func TestBuildingOneElementAtATimeDoesNotCopyTheWhole(t *testing.T) {
	const n = 20_000
	one := NewInt(1)
	keys := make([]Value, n)
	for i := range keys {
		keys[i] = NewString(strconv.Itoa(i))
	}
	for name, c := range map[string]struct {
		limit uint64
		build func() int
	}{
		"append": {20 << 20, func() int {
			var l Value = NewList()
			for range n {
				l = Append(l, one)
			}
			return len(l.(*List).Items)
		}},
		// A queue: taken from the front and added to at the end.
		"append after rest": {20 << 20, func() int {
			var l Value = Append(NewList(), one)
			for range n - 1 {
				l = ListRest(Append(Append(l, one), one), 1)
			}
			return len(l.(*List).Items)
		}},
		"put": {60 << 20, func() int {
			var m Value = NewMap(nil)
			for _, k := range keys {
				m = Put(m, k, one)
			}
			return m.(*Map).Len()
		}},
	} {
		var size int
		if got := allocated(func() { size = c.build() }); size != n || got > c.limit {
			t.Errorf("%s: %d elements, %d bytes allocated, want %d elements in at most %d bytes", name, size, got, n, c.limit)
		}
	}
}

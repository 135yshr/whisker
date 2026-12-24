package rt_test

import (
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A list read through a Go pointer to a slice is handed back as that slice, but
// with no room past its elements: a function that appends to what it is given
// does not write into the array Go holds.
func TestASliceHandedBackHasNoRoomPastItsElements(t *testing.T) {
	t.Parallel()
	all := []int{1, 2, 3}
	part := all[:1]
	held := rt.CallGo("part", func() *[]int { return &part })
	got := rt.CallGo("grow", func(p []int) int { p = append(p, 9); return len(p) }, held)
	if got.String() != "2" {
		t.Fatalf("got %s", got)
	}
	if all[1] != 2 {
		t.Errorf("append wrote into the array Go holds: %v", all)
	}
}

type ids []int

func (s ids) Size() int { return len(s) }

// So is a slice held whole, one past the bound of what is read, and one of a
// type with methods, which is kept beside the list it is read as.
func TestASliceGoesBackWithNoRoomHoweverItIsHeld(t *testing.T) {
	t.Parallel()
	grow := func(p []int) int { p = append(p, 9); return len(p) }
	growIDs := func(p ids) int { p = append(p, 9); return len(p) }
	growAt := func(p *ids) int { return len(append(*p, 9)) }
	for _, tc := range []struct {
		name string
		hold func(part []int) rt.Value
		fn   any
	}{
		{"held whole", func(part []int) rt.Value { return rt.NewOpaque("[]int", part) }, grow},
		{"with methods", func(part []int) rt.Value { return rt.FromGo(ids(part)) }, growIDs},
		{"by its address", func(part []int) rt.Value { return rt.FromGo(ids(part)) }, growAt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			all := []int{1, 2, 3}
			if got := rt.CallGo("grow", tc.fn, tc.hold(all[:1])); got.String() != "2" {
				t.Fatalf("got %s", got)
			}
			if all[1] != 2 {
				t.Errorf("append wrote into the array Go holds: %v", all)
			}
		})
	}
}

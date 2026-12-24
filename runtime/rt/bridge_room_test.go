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

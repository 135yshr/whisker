package rt

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
)

func intsOf(l *List) []int64 {
	out := make([]int64, len(l.Items))
	for i, v := range l.Items {
		out[i] = v.(*Int).Val
	}
	return out
}

// Lists share the room append writes into, so every list made on the way is
// looked at again after all that was made from it.
func TestAListIsNotChangedByWhatIsMadeFromIt(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		lists := []*List{NewList(), NewList(NewInt(-1), NewInt(-2))}
		want := [][]int64{{}, {-1, -2}}
		for step := range 300 {
			// Mostly the latest, as a recursion does, and sometimes an older one.
			i := len(lists) - 1
			if r.IntN(3) == 0 {
				i = r.IntN(len(lists))
			}
			l, w := lists[i], want[i]
			switch n := r.IntN(10); {
			case n == 0 && len(w) > 0:
				l, w = Tail(l).(*List), w[1:]
			case n == 1:
				k := r.IntN(len(w) + 1)
				l, w = ListRest(l, k).(*List), w[k:]
			default:
				l, w = Append(l, NewInt(int64(step))).(*List), append(slices.Clone(w), int64(step))
			}
			if cap(l.Items) != len(l.Items) {
				t.Fatalf("Items has room of its own: len %d cap %d", len(l.Items), cap(l.Items))
			}
			lists, want = append(lists, l), append(want, w)
		}
		for i, l := range lists {
			if got := intsOf(l); !slices.Equal(got, want[i]) {
				t.Fatalf("list %d is %v, was made as %v", i, got, want[i])
			}
		}
	}
}

// parMap runs a pure function on several goroutines, and each of them may
// append to the same list.
func TestAppendingToOneListFromManyGoroutines(t *testing.T) {
	t.Parallel()
	base := Append(Append(NewList(), NewInt(1)), NewInt(2)).(*List)
	for range 100 {
		base = Append(base, NewInt(3)).(*List)
		got := make([]*List, 16)
		var wg sync.WaitGroup
		for g := range got {
			wg.Go(func() { got[g] = Append(Append(base, NewInt(int64(g))), NewInt(int64(g))).(*List) })
		}
		wg.Wait()
		for g, l := range got {
			want := append(intsOf(base), int64(g), int64(g))
			if !slices.Equal(intsOf(l), want) {
				t.Fatalf("goroutine %d: %v", g, intsOf(l))
			}
		}
	}
}

// Go code handed the elements of a list may append to them, and must not reach
// the room the next append writes into.
func TestGoAppendingToItemsChangesNoList(t *testing.T) {
	t.Parallel()
	l := Append(Append(Append(NewList(), NewInt(1)), NewInt(2)), NewInt(3)).(*List)
	theirs := l.Items
	theirs = append(theirs, NewInt(100))
	mine := Append(l, NewInt(4)).(*List)
	if theirs[3].(*Int).Val != 100 || !slices.Equal(intsOf(mine), []int64{1, 2, 3, 4}) {
		t.Fatalf("theirs %v, mine %v", theirs, intsOf(mine))
	}
}

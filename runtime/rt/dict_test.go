package rt

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
)

// balanced checks the heights and order of the tree, and gives its height.
func balanced(t *testing.T, n *dictNode) int8 {
	t.Helper()
	if n == nil {
		return 0
	}
	l, r := balanced(t, n.left), balanced(t, n.right)
	if l-r > 1 || r-l > 1 || n.height != max(l, r)+1 {
		t.Fatalf("unbalanced at %q: %d and %d under %d", n.key, l, r, n.height)
	}
	if n.left != nil && n.left.key >= n.key || n.right != nil && n.right.key <= n.key {
		t.Fatalf("out of order at %q", n.key)
	}
	return n.height
}

func sameDict(t *testing.T, m *Map, want map[string]int64) {
	t.Helper()
	balanced(t, m.root)
	var keys []string
	for k, v := range m.All() {
		keys = append(keys, k)
		if w, ok := want[k]; !ok || w != v.(*Int).Val {
			t.Fatalf("%q is %v, want %d", k, v, w)
		}
	}
	if m.Len() != len(want) || !slices.Equal(keys, slices.Sorted(maps.Keys(want))) {
		t.Fatalf("Len %d, keys %v, want %v", m.Len(), keys, want)
	}
}

func TestADictIsNotChangedByWhatIsMadeFromIt(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		dicts := []*Map{NewMap(nil), NewMap(map[string]Value{"1": NewInt(1), "2": NewInt(2), "3": NewInt(3)})}
		want := []map[string]int64{{}, {"1": 1, "2": 2, "3": 3}}
		for step := range 300 {
			i := len(dicts) - 1
			if r.IntN(3) == 0 {
				i = r.IntN(len(dicts))
			}
			key := strconv.Itoa(r.IntN(60))
			w := maps.Clone(want[i])
			var m Value
			if r.IntN(3) == 0 {
				m = Remove(dicts[i], NewString(key))
				delete(w, key)
			} else {
				m = Put(dicts[i], NewString(key), NewInt(int64(step)))
				w[key] = int64(step)
			}
			dicts, want = append(dicts, m.(*Map)), append(want, w)
		}
		for i, m := range dicts {
			sameDict(t, m, want[i])
		}
	}
}

package cleanup

import (
	"os"
	"slices"
	"testing"
)

// run keeps the lock, as the program ends after it: so this is the one test
// that calls it.
func TestWhatIsNotDroppedIsUndoneTheLastFirst(t *testing.T) {
	removed, remove, err := MkdirTemp("cleanup-test-*")
	if err != nil {
		t.Fatal(err)
	}
	remove()
	left, _, err := MkdirTemp("cleanup-test-*")
	if err != nil {
		t.Fatal(err)
	}
	var undone []int
	Add(func() { undone = append(undone, 1) })
	Add(func() { undone = append(undone, 2) })()
	Add(func() { undone = append(undone, 3) })

	run()
	defer mu.Unlock()
	if !slices.Equal(undone, []int{3, 1}) {
		t.Errorf("undone %v", undone)
	}
	for _, dir := range []string{removed, left} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", dir, err)
		}
	}
}

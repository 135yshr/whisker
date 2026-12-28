package rt

import "testing"

// Positions are ordered by line and column as numbers, so that the line a
// recursion is reported at is the same whichever call filled the stack.
func TestEarlierComparesLinesAndColumnsAsNumbers(t *testing.T) {
	t.Parallel()
	ordered := []string{"a.wsk:2:3", "a.wsk:2:29", "a.wsk:5:30", "a.wsk:10:1", `C:\b.wsk:1:1`}
	for i, a := range ordered {
		for j, b := range ordered {
			if (a[0] == 'C') == (b[0] == 'C') && earlier(a, b) != (i < j) {
				t.Errorf("earlier(%q, %q) = %v", a, b, i >= j)
			}
		}
	}
}

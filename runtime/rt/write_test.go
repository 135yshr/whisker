package rt

import (
	"runtime"
	"strings"
	"testing"
)

// A value is written in a time that grows with what is written, and not with
// the square of how deep it is nested. The bytes allocated show it, where a time
// would depend on the machine.
func TestWritingADeepValueDoesNotCopyItAtEveryLevel(t *testing.T) {
	const depth = 2000
	var v Value = NewInt(1)
	for range depth {
		v = NewList(v)
	}
	want := strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth)
	for name, write := range map[string]func() string{
		"String": v.String,
		"ToJSON": func() string { return ToJSON(v) },
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := write()
		runtime.ReadMemStats(&after)
		if got != want {
			t.Fatalf("%s wrote %d bytes, not %d", name, len(got), len(want))
		}
		// Copying at every level allocates the depth times over.
		allocs := int64(after.TotalAlloc - before.TotalAlloc)
		if allocs > int64(100*len(want)) {
			t.Errorf("%s allocated %d bytes to write %d", name, allocs, len(want))
		}
	}
}

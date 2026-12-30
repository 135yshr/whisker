package goreader

import (
	"go/types"
	"testing"
)

// Make.Most is what Go refuses on the target (maxAlloc of runtime/malloc.go,
// by the element's size), 2^32 of elements that take no memory, and Make.Max, which z3 is asked about, stays what
// every target of the architecture allocates.
func TestTheLongestSliceAMakeMakes(t *testing.T) {
	t.Parallel()
	int64s := types.Typ[types.Int64]
	bytes := types.Typ[types.Uint8]
	empty := types.NewStruct(nil, nil)
	big := types.NewArray(types.Typ[types.Uint8], 1024)
	for _, c := range []struct {
		goos, goarch string
		elem         types.Type
		most, max    uint64
	}{
		{"linux", "amd64", bytes, 1 << 48, 1 << 32},
		{"linux", "amd64", int64s, 1 << 45, 1 << 32},
		{"darwin", "arm64", big, 1 << 38, 1 << 30},
		{"linux", "amd64", empty, 1 << 32, 1 << 32},
		{"ios", "arm64", bytes, 1 << 40, 1 << 32},
		{"ios", "arm64", int64s, 1 << 37, 1 << 32},
		{"linux", "386", bytes, 1<<31 - 1, 1<<31 - 1},
		{"linux", "386", empty, 1 << 32, 1 << 32},
		{"js", "wasm", bytes, 1<<31 - 1, 1<<31 - 1},
		{"js", "wasm", empty, 1 << 32, 1 << 32},
	} {
		r := New(Config{GOOS: c.goos, GOARCH: c.goarch})
		if got := r.mostMake(c.elem); got != c.most {
			t.Errorf("%s/%s %s: most %d, want %d", c.goos, c.goarch, c.elem, got, c.most)
		}
		if got := r.maxMake(c.elem); got != c.max {
			t.Errorf("%s/%s %s: max %d, want %d", c.goos, c.goarch, c.elem, got, c.max)
		}
	}
}

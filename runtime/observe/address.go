package observe

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

// The address of a package variable or of a function is the same each time a
// program runs, and another in the program of the other version. A text that
// names one says nothing of what the function gives, so it is left out of one
// that a function which has such an address at hand gives (see Unplaced).

// image is the least and the greatest address that what the program was built
// with may have: its file is at least as large as what lies on either side of
// this package's own variables.
var image = sync.OnceValue(func() (bounds [2]uint64) {
	path, err := os.Executable()
	if err != nil {
		return bounds
	}
	file, err := os.Stat(path)
	if err != nil {
		return bounds
	}
	at, size := uint64(uintptr(unsafe.Pointer(&contextType))), uint64(file.Size())
	return [2]uint64{at - min(at, size), at + size}
})

// inImage reports whether n may be the address of a variable or a function.
func inImage(n uint64) bool { return n >= image()[0] && n < image()[1] }

// minDigits is how many digits the address of one has at least, as fmt writes
// it.
const minDigits = 6

// unplaced is s without the addresses of variables and functions in it, written
// as fmt writes them, and whether it had one.
func unplaced(s string) (string, bool) {
	var b strings.Builder
	found := false
	for rest := s; ; {
		at := strings.Index(rest, "0x")
		if at < 0 {
			if !found {
				return s, false
			}
			b.WriteString(rest)
			return b.String(), true
		}
		b.WriteString(rest[:at+2])
		rest = rest[at+2:]
		n := 0
		for n < len(rest) && strings.IndexByte("0123456789abcdef", rest[n]) >= 0 {
			n++
		}
		if v, err := strconv.ParseUint(rest[:n], 16, 64); err == nil && n >= minDigits && inImage(v) {
			b.WriteString("…")
			rest, found = rest[n:], true
		}
	}
}

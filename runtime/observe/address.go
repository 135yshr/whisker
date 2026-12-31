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

// Counted is the directory the source of the package's module is built in: its
// path, and the lines of its files, are other ones in each version.
const Counted = "_counted"

// unplaced is s without what tells where the code and the variables of the
// program are, and whether it had any: a stack, the path of a file the module was
// built from with the line in it, and the address of a variable or a function as
// fmt writes it.
func unplaced(s string) (string, bool) {
	out := withoutStack(s)
	out = withoutPaths(out)
	out = withoutAddresses(out)
	return out, out != s
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// withoutStack is s up to the first stack that runtime.Stack wrote.
func withoutStack(s string) string {
	const start = "goroutine "
	for from := 0; ; {
		at := strings.Index(s[from:], start)
		if at < 0 {
			return s
		}
		from += at + len(start)
		n := from
		for n < len(s) && isDigit(s[n]) {
			n++
		}
		if n > from && strings.HasPrefix(s[n:], " [") {
			return s[:from] + "…"
		}
	}
}

// withoutPaths is s with each file of the module named from its directory, and
// no line.
func withoutPaths(s string) string {
	const dir = "/" + Counted + "/"
	var b strings.Builder
	for {
		at := strings.Index(s, dir)
		if at < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:strings.LastIndexAny(s[:at], " \t\n\"'(<[=,")+1])
		s = s[at+len(dir):]
		end := strings.Index(s, ".go:")
		if end < 0 || strings.ContainsAny(s[:end], " \t\n") {
			continue
		}
		end += len(".go:")
		b.WriteString(s[:end])
		n := end
		for n < len(s) && isDigit(s[n]) {
			n++
		}
		if n > end {
			b.WriteString("…")
		}
		s = s[n:]
	}
}

func withoutAddresses(s string) string {
	var b strings.Builder
	for {
		at := strings.Index(s, "0x")
		if at < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:at+2])
		s = s[at+2:]
		n := 0
		for n < len(s) && strings.IndexByte("0123456789abcdef", s[n]) >= 0 {
			n++
		}
		if v, err := strconv.ParseUint(s[:n], 16, 64); err == nil && n >= minDigits && inImage(v) {
			b.WriteString("…")
			s = s[n:]
		}
	}
}

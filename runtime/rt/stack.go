package rt

import (
	"cmp"
	"strconv"
	"strings"
	"sync"
)

// maxStack is the most of a goroutine's stack that calls of Whisker functions
// may fill. A stack is grown by doubling and may not pass a gigabyte, so 512 MiB
// is the last size one has, and filling it ends the process with a dump that
// nothing can catch. A call is refused a little before that, with room left for
// what runs inside it.
const maxStack uintptr = 500 << 20

// stackLimit is what Deeper refuses past: maxStack, unless LeaveStackToGo has
// lifted it.
var stackLimit = maxStack

// LeaveStackToGo has a recursion that goes too deep end the program as Go ends
// it, and not as a defect. A trial of a contract asks for it: it takes a run
// that fills the stack to say nothing of the contract, and a defect, which the
// trial would recover, would be read as breaking it. It is called before the
// program starts another goroutine.
func LeaveStackToGo() { stackLimit = ^uintptr(0) }

// Deeper stops the program, as a defect at the line the call is made from, when
// the calls running have filled the stack. Generated code calls it on the way
// into each function that can call another, so that a recursion that goes too
// deep is an error of the program and not a crash of the Go runtime.
//
// It reads how much stack is in use, not how many calls are running: a call of
// a large function takes more than one of a small function. So which call of a
// recursion is the one that fills it depends on the sizes of the calls, which
// differ from one processor to another. The line reported does not: it is the
// first in the source of the calls made as the stack was filling up (see
// filling).
func Deeper() {
	if used := stackUsed(); used > stackLimit-watched {
		filling(used)
	}
}

// watched is how much of the stack, at its end, the lines of the calls are
// noted in: thousands of calls, and so every call of a recursion that goes
// round through several functions, whichever of them comes last.
const watched uintptr = 1 << 20

// entering is the first part of what is watched, where nothing is noted yet. A
// recursion on its way down passes through it, and what was noted of an earlier
// one, which came back up, is dropped there.
const entering uintptr = 64 << 10

// first is the earliest position noted since a recursion last entered what is
// watched.
var first struct {
	sync.Mutex
	position string
}

//go:noinline
func filling(used uintptr) {
	first.Lock()
	defer first.Unlock()
	if used <= stackLimit-watched+entering {
		first.position = ""
		return
	}
	if at := Where(); first.position == "" || earlier(at, first.position) {
		first.position = at
	}
	if used > stackLimit {
		tooDeep(first.position)
	}
}

// earlier reports whether the position a, file:line:column, comes before b.
func earlier(a, b string) bool {
	fileA, lineA, columnA := splitPosition(a)
	fileB, lineB, columnB := splitPosition(b)
	return cmp.Or(strings.Compare(fileA, fileB), cmp.Compare(lineA, lineB), cmp.Compare(columnA, columnB)) < 0
}

// splitPosition reads file:line:column from its end, a file's name being free
// to hold a colon.
func splitPosition(p string) (file string, line, column int) {
	rest, c, _ := cutLast(p, ":")
	file, l, _ := cutLast(rest, ":")
	line, _ = strconv.Atoi(l)
	column, _ = strconv.Atoi(c)
	return file, line, column
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

//go:noinline
func tooDeep(position string) {
	panic(&Violation{Kind: KindDefect, Message: "error: recursion too deep: the calls have filled the stack", Position: position})
}

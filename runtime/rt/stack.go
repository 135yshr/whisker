package rt

import (
	"cmp"
	"runtime"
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
// first in the source of the calls the recursion is made of (see filling).
func Deeper() {
	if used := stackUsed(); used > stackLimit-watched {
		filling(used)
	}
}

// watched is how much of the stack, at its end, the calls are noted in:
// thousands of them, and so every call of a recursion that goes round through
// several functions.
const watched uintptr = 1 << 20

// callSite is a place a call is made from, as Go sees it: the callers of a Whisker
// function, enough of them to reach the one in the program where the runtime
// is between, as it is under map.
type callSite [8]uintptr

// noted are the lines of the calls made while the stack was filling up, by
// where each was made from.
var noted struct {
	sync.Mutex
	lines map[callSite]string
}

// helpers are how many calls at the top of a full stack are not read, tried in
// turn: a call that far down is of the recursion, and not of a function it
// calls on its way, which returns, however deep that one goes itself. A stack
// of large calls holds fewer, so less is skipped when nothing is found.
var helpers = [...]int{100_000, 10_000, 200}

// sampled is how many calls below those are read.
const sampled = 4096

// filling notes the line of a call made near the end of the stack, and past the
// end stops the program.
//
// The line is chosen from the calls still running below the top, so that it is
// one of the recursion and not of whatever the call that filled the stack
// happened to be, which is another on another processor.
//
//go:noinline
func filling(used uintptr) {
	// Past runtime.Callers, this function, Deeper and the Whisker function:
	// what is left begins at the call of that function.
	const above = 4
	var here callSite
	runtime.Callers(above, here[:])

	noted.Lock()
	defer noted.Unlock()
	if noted.lines == nil {
		noted.lines = map[callSite]string{}
	}
	// While the goroutines of a parallel call run, the position read may be one
	// of another's calls (see Where), and nothing is noted: a defect in one is
	// raised again once they have ended (see parRun), and that call is noted.
	if _, ok := noted.lines[here]; !ok && working.Load() == 0 {
		noted.lines[here] = Where()
	}
	if used <= stackLimit {
		return
	}

	line := ""
	running := make([]uintptr, sampled)
	for _, skipped := range helpers {
		n := runtime.Callers(above+skipped, running)
		for i := 0; i+len(here) <= n; i++ {
			at, ok := noted.lines[callSite(running[i:i+len(here)])]
			if ok && (line == "" || earlier(at, line)) {
				line = at
			}
		}
		if line != "" {
			break
		}
	}
	if line == "" {
		line = Where()
	}
	tooDeep(line)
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

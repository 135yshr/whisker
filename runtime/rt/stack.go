package rt

// maxStack is the most of a goroutine's stack that calls of Whisker functions
// may fill. A stack is grown by doubling and may not pass a gigabyte, so 512 MiB
// is the last size one has, and filling it ends the process with a dump that
// nothing can catch. A call is refused a little before that, with room left for
// what runs inside it.
const maxStack = 500 << 20

// Deeper stops the program, as a defect at the line the call is made from, when
// the calls running have filled the stack. Generated code calls it on the way
// into each function that can call another, so that a recursion that goes too
// deep is an error of the program and not a crash of the Go runtime.
//
// It reads how much stack is in use, not how many calls are running: a call of
// a large function takes more than one of a small function.
func Deeper() {
	if stackUsed() > maxStack {
		tooDeep()
	}
}

//go:noinline
func tooDeep() {
	Defectf("error: recursion too deep: the calls have filled the stack")
}
